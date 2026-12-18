package menu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ashore/internal/config"
	"ashore/internal/kubectx"
	"ashore/internal/supervisor"
)

// k8sStatus is the JSON payload cached and pushed to the macOS right-click
// menu so opening the menu never blocks on k3s readiness or kubectl.
type k8sStatus struct {
	State            string `json:"state"`
	Server           string `json:"server,omitempty"`
	KubectlAvailable bool   `json:"kubectlAvailable"`
	ContextIsAshore  bool   `json:"contextIsAshore"`
	ActiveContext    string `json:"activeContext,omitempty"`
	KubeconfigEnv    string `json:"kubeconfigEnv,omitempty"`
}

// k8sTracker inspects and manages the Kubernetes (k3s) cluster and kubectl
// context off the AppKit main thread and publishes updated status JSON to the
// menu UI.
type k8sTracker struct {
	actionMu sync.Mutex

	mu           sync.RWMutex
	status       k8sStatus
	hasStatus    bool
	refreshing   bool
	activeCancel context.CancelFunc

	startTimeout  time.Duration
	inspect       func(stateDir string) (supervisor.K8sStatus, error)
	ensureK8s     func(ctx context.Context, stateDir string) error
	stopK8s       func(stateDir string, force bool) (bool, bool, error)
	restartK8s    func(ctx context.Context, stateDir string) error
	useContext    func(stateDir string) error
	publish       func(payload string)
	poke          func()
	onActionStart func(op string)
	onError       func(op string, err error)
	logf          func(format string, args ...any)
}

func newK8sTracker(publish func(payload string)) *k8sTracker {
	return &k8sTracker{
		startTimeout: defaultStartTimeout,
		inspect:      supervisor.InspectK8sStatus,
		ensureK8s:    supervisor.EnsureK8s,
		stopK8s:      supervisor.StopK8sEngine,
		restartK8s:   supervisor.RestartK8sEngine,
		useContext:   defaultUseKubeContext,
		publish:      publish,
		logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format, args...)
		},
	}
}

func k8sStatusFromSupervisor(ks supervisor.K8sStatus) k8sStatus {
	state := ks.State
	if state == "" {
		state = "stopped"
	}
	return k8sStatus{
		State:            state,
		Server:           ks.Server,
		KubectlAvailable: ks.Context.KubectlAvailable,
		ContextIsAshore:  ks.Context.ActiveIsAshore(ks.Server),
		ActiveContext:    ks.Context.ActiveContext,
		KubeconfigEnv:    ks.Context.KubeconfigEnv,
	}
}

func (t *k8sTracker) timeout() time.Duration {
	if t.startTimeout > 0 {
		return t.startTimeout
	}
	return defaultStartTimeout
}

func (t *k8sTracker) log(format string, args ...any) {
	if t.logf != nil {
		t.logf(format, args...)
	}
}

func (t *k8sTracker) setActiveCancel(cancel context.CancelFunc) {
	t.mu.Lock()
	t.activeCancel = cancel
	t.mu.Unlock()
}

func (t *k8sTracker) cancelActive() {
	t.mu.Lock()
	cancel := t.activeCancel
	t.activeCancel = nil
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Cancel cancels any in-flight Start or Restart context without blocking.
func (t *k8sTracker) Cancel() {
	t.cancelActive()
}

// Status returns the last cached Kubernetes status and whether at least one
// inspection or update has completed.
func (t *k8sTracker) Status() (k8sStatus, bool) {
	t.mu.RLock()
	st, ok := t.status, t.hasStatus
	t.mu.RUnlock()
	return st, ok
}

func (t *k8sTracker) updateAndPublish(st k8sStatus, force bool) {
	t.mu.Lock()
	changed := !t.hasStatus || t.status != st
	t.status = st
	t.hasStatus = true
	t.mu.Unlock()

	if t.publish == nil || (!force && !changed) {
		return
	}
	buf, err := json.Marshal(st)
	if err != nil {
		return
	}
	t.publish(string(buf))
}

func (t *k8sTracker) refresh(stateDir string, force bool) k8sStatus {
	dir := stateFolderPath(stateDir)
	st := k8sStatus{State: "stopped"}
	if dir != "" {
		inspect := t.inspect
		if inspect == nil {
			inspect = supervisor.InspectK8sStatus
		}
		if ks, err := inspect(dir); err == nil {
			st = k8sStatusFromSupervisor(ks)
		}
	}
	t.updateAndPublish(st, force)
	return st
}

// Refresh inspects the Kubernetes cluster and kubectl context for stateDir,
// updates the cached status, and publishes JSON when the status is new or has
// changed.
func (t *k8sTracker) Refresh(stateDir string) k8sStatus {
	return t.refresh(stateDir, false)
}

// RefreshAsync schedules a non-overlapping background Refresh so periodic
// samplers never block waiting on k3s readiness or kubectl.
func (t *k8sTracker) RefreshAsync(stateDir string) {
	t.mu.Lock()
	if t.refreshing {
		t.mu.Unlock()
		return
	}
	t.refreshing = true
	t.mu.Unlock()

	go func() {
		defer func() {
			t.mu.Lock()
			t.refreshing = false
			t.mu.Unlock()
		}()
		t.Refresh(stateDir)
	}()
}

// Start launches the Kubernetes cluster asynchronously with a timeout and
// refreshes the cached status afterward.
func (t *k8sTracker) Start(stateDir string) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return
	}
	if t.onActionStart != nil {
		t.onActionStart("start")
	}
	go func() {
		t.actionMu.Lock()
		defer t.actionMu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), t.timeout())
		t.setActiveCancel(cancel)
		defer func() {
			t.setActiveCancel(nil)
			cancel()
		}()

		ensure := t.ensureK8s
		if ensure == nil {
			ensure = supervisor.EnsureK8s
		}
		if err := ensure(ctx, dir); err != nil && !errors.Is(err, context.Canceled) {
			t.log("ashore: start kubernetes: %v\n", err)
			if t.onError != nil {
				t.onError("start", err)
			}
		}
		t.refresh(dir, true)
		if t.poke != nil {
			t.poke()
		}
	}()
}

// Stop cancels any in-flight start/restart, stops the Kubernetes cluster
// asynchronously, and refreshes the cached status afterward.
func (t *k8sTracker) Stop(stateDir string) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return
	}
	t.cancelActive()
	if t.onActionStart != nil {
		t.onActionStart("stop")
	}
	go func() {
		t.actionMu.Lock()
		defer t.actionMu.Unlock()

		stop := t.stopK8s
		if stop == nil {
			stop = supervisor.StopK8sEngine
		}
		if _, _, err := stop(dir, false); err != nil && !errors.Is(err, context.Canceled) {
			t.log("ashore: stop kubernetes: %v\n", err)
			if t.onError != nil {
				t.onError("stop", err)
			}
		}
		t.refresh(dir, true)
		if t.poke != nil {
			t.poke()
		}
	}()
}

// Restart cancels any in-flight start/restart, restarts the Kubernetes cluster
// asynchronously with a timeout, and refreshes the cached status afterward.
func (t *k8sTracker) Restart(stateDir string) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return
	}
	t.cancelActive()
	if t.onActionStart != nil {
		t.onActionStart("restart")
	}
	go func() {
		t.actionMu.Lock()
		defer t.actionMu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), t.timeout())
		t.setActiveCancel(cancel)
		defer func() {
			t.setActiveCancel(nil)
			cancel()
		}()

		restart := t.restartK8s
		if restart == nil {
			restart = supervisor.RestartK8sEngine
		}
		if err := restart(ctx, dir); err != nil && !errors.Is(err, context.Canceled) {
			t.log("ashore: restart kubernetes: %v\n", err)
			if t.onError != nil {
				t.onError("restart", err)
			}
		}
		t.refresh(dir, true)
		if t.poke != nil {
			t.poke()
		}
	}()
}

// UseAshore ensures or selects the "ashore" kubectl context for stateDir,
// refreshes cached status, and publishes the updated JSON payload.
func (t *k8sTracker) UseAshore(stateDir string) error {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return fmt.Errorf("ashore: state directory is empty")
	}
	use := t.useContext
	if use == nil {
		use = defaultUseKubeContext
	}
	err := use(dir)
	t.refresh(dir, true)
	return err
}

func defaultUseKubeContext(stateDir string) error {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return err
	}
	kcPath := config.K8sKubeconfigPath(stateDir)
	serverURL := config.K8sAPIServerURL(cfg.K8s.Port)
	if info, statErr := os.Stat(kcPath); statErr == nil && !info.IsDir() {
		_, err = kubectx.Ensure(kcPath, serverURL)
		return err
	}
	_, err = kubectx.Use(serverURL)
	return err
}

// openK8sLogPath returns the path to k8s.log when it exists as a file
// (revealOnly=false). When k8s.log is absent, it falls back to stateDir
// (revealOnly=true) if stateDir exists as a directory, or returns ("", false).
func openK8sLogPath(stateDir string) (path string, revealOnly bool) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return "", false
	}
	logPath := filepath.Join(dir, config.K8sLogFile)
	if info, err := os.Stat(logPath); err == nil && !info.IsDir() {
		return logPath, false
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir, true
	}
	return "", false
}

// kubeconfigEnvValue formats KUBECONFIG=<path> for stateDir's k3s kubeconfig.
func kubeconfigEnvValue(stateDir string) (string, error) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return "", fmt.Errorf("ashore: state directory is empty")
	}
	return "KUBECONFIG=" + config.K8sKubeconfigPath(dir), nil
}
