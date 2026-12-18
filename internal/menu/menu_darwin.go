//go:build darwin

package menu

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include "panel.h"
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"ashore/internal/config"
	"ashore/internal/dockersock"
	"ashore/internal/k8s"
	"ashore/internal/series"
	"ashore/internal/supervisor"
)

type menuApp struct {
	mu        sync.RWMutex
	dir       string
	lifecycle *lifecycleController
	errors    *errorTracker
	k8sErrors *errorTracker
	power     *powerState
	context   *contextTracker
	k8s       *k8sTracker
	wake      chan struct{}
}

func newMenuApp() *menuApp {
	a := &menuApp{
		errors:    &errorTracker{},
		k8sErrors: &errorTracker{unexpectedMsg: "Kubernetes exited unexpectedly"},
		wake:      make(chan struct{}, 1),
	}
	a.context = newContextTracker(publishContext)
	a.k8s = newK8sTracker(publishK8s)
	a.k8s.poke = a.poke
	a.k8s.onActionStart = func(op string) {
		a.k8sErrors.ActionStart(op)
		a.poke()
	}
	a.k8s.onError = func(op string, err error) {
		a.k8sErrors.RecordError(op, err)
	}
	a.lifecycle = newLifecycleController(a.poke, a.errors, a.context)
	a.power = &powerState{
		poke: a.poke,
		quit: a.lifecycle.Quit,
	}
	return a
}

func (a *menuApp) stateDir() string {
	a.mu.RLock()
	dir := a.dir
	a.mu.RUnlock()
	return dir
}

func (a *menuApp) setStateDir(dir string) {
	a.mu.Lock()
	a.dir = dir
	a.mu.Unlock()
}

func (a *menuApp) poke() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

var app = newMenuApp()

func init() {
	// AppKit creates windows and the status item on the process main thread.
	// Locking during init keeps this goroutine there before the scheduler moves it.
	runtime.LockOSThread()
}

// Run draws the menu bar until the process is asked to quit.
func Run(ctx context.Context, stateDir string) error {
	if pid, ok := supervisor.MenuPID(stateDir); ok && pid != os.Getpid() {
		return fmt.Errorf("menu already running (pid %d)", pid)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	app.setStateDir(stateDir)
	pidPath := filepath.Join(stateDir, config.MenuPidFile)
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600); err != nil {
		return err
	}
	defer supervisor.RemovePIDIfMatch(pidPath, os.Getpid())

	C.AshoreMenuInit()
	go func() {
		<-ctx.Done()
		app.lifecycle.Cancel()
		app.k8s.Cancel()
		_ = supervisor.RemovePIDIfMatch(pidPath, os.Getpid())
		C.AshoreMenuStop()
	}()
	go sampleLoop(ctx, stateDir)
	C.AshoreMenuRun()
	return nil
}

func sampleLoop(ctx context.Context, stateDir string) {
	var st series.State
	var client *series.Client
	var socket string
	var last series.Model

	var k8sSt series.K8sState
	var k8sClient *series.K8sClient
	var k8sKey string
	var k8sLast series.K8sModel

	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		if poll, reset := app.power.PreparePoll(); poll {
			if reset {
				st.ResetBaseline()
				k8sSt.ResetBaseline()
			}
			app.context.RefreshAsync(stateDir)
			app.k8s.RefreshAsync(stateDir)
			model := takeSample(stateDir, &st, &client, &socket, &last)
			publish(app.errors.Observe(model))
			k8sModel := takeK8sSample(stateDir, &k8sSt, &k8sClient, &k8sKey, &k8sLast)
			if msg := app.k8sErrors.ObserveState(k8sModel.State); msg != "" {
				k8sModel.Error = msg
			}
			publishK8sPanel(k8sModel)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-app.wake:
		}
	}
}

func takeSample(stateDir string, st *series.State, client **series.Client, socket *string, last *series.Model) series.Model {
	cfg, err := config.Load(stateDir)
	if err != nil {
		*last = st.Stop()
		return *last
	}
	_, eng := supervisor.EnginePID(stateDir)
	up := dockersock.Ping(cfg.Socket)
	if !eng && !up {
		*last = st.Stop()
		return *last
	}
	if !up {
		*last = st.Starting()
		return *last
	}
	if *client == nil || *socket != cfg.Socket {
		*client = series.NewClient(cfg.Socket)
		*socket = cfg.Socket
	}
	// Bound the entire poll (container listing plus parallel stats fetches).
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	samples, err := (*client).Poll(ctx)
	if err != nil {
		if last.State == "running" {
			return *last
		}
		*last = st.Starting()
		return *last
	}
	*last = st.Observe(time.Now(), samples)
	return *last
}

func takeK8sSample(stateDir string, st *series.K8sState, client **series.K8sClient, key *string, last *series.K8sModel) series.K8sModel {
	cfg, err := config.Load(stateDir)
	if err != nil {
		*last = st.Stop(config.DefaultK8sPort)
		*client = nil
		*key = ""
		return *last
	}
	port := cfg.K8s.Port
	if port <= 0 {
		port = config.DefaultK8sPort
	}
	kcPath := config.K8sKubeconfigPath(stateDir)
	_, runningPID := supervisor.K8sPID(stateDir)
	ready := k8s.Ready(kcPath, port)
	if !runningPID && !ready {
		*last = st.Stop(port)
		*client = nil
		*key = ""
		return *last
	}
	if !ready {
		*last = st.Starting(port)
		return *last
	}
	info, statErr := os.Stat(kcPath)
	curKey := fmt.Sprintf("%s:%d", kcPath, port)
	if statErr == nil {
		curKey = fmt.Sprintf("%s:%d:%d", kcPath, port, info.ModTime().UnixNano())
	}
	if *client == nil || *key != curKey {
		c, err := series.NewK8sClient(kcPath, port)
		if err != nil {
			if last.State == "running" {
				return *last
			}
			*last = st.Starting(port)
			return *last
		}
		*client = c
		*key = curKey
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := (*client).Poll(ctx)
	if err != nil {
		if last.State == "running" {
			return *last
		}
		*last = st.Starting(port)
		return *last
	}
	snap.Port = port
	model := st.Observe(snap)
	model.NetEnabled = k8s.InspectNet().Enabled
	*last = model
	return *last
}

func publish(model series.Model) {
	buf, err := json.Marshal(model)
	if err != nil {
		return
	}
	cstr := C.CString(string(buf))
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuApply(cstr)
}

func publishContext(payload string) {
	cstr := C.CString(payload)
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuApplyContext(cstr)
}

func publishK8s(payload string) {
	cstr := C.CString(payload)
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuApplyK8s(cstr)
}

func publishK8sPanel(model series.K8sModel) {
	buf, err := json.Marshal(model)
	if err != nil {
		return
	}
	cstr := C.CString(string(buf))
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuApplyK8sPanel(cstr)
}
