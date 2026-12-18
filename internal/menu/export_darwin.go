//go:build darwin

package menu

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
void AshoreMenuStop(void);
void AshoreMenuOpenPath(const char *path);
void AshoreMenuRevealPath(const char *path);
void AshoreMenuCopyString(const char *text);
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"ashore/internal/config"
	"ashore/internal/supervisor"
)

func newLifecycleController(poke func(), errs *errorTracker, ctxTracker *contextTracker) *lifecycleController {
	return &lifecycleController{
		startTimeout: 15 * time.Minute,
		ensureEngine: supervisor.EnsureEngine,
		ensureCtx: func(dir string) {
			if err := ctxTracker.UseAshore(dir); err != nil {
				fmt.Fprintf(os.Stderr, "ashore: configure docker context: %v\n", err)
			}
		},
		stopEngine: func(dir string) error {
			_, _, err := supervisor.StopEngine(dir, false)
			return err
		},
		restartEng: supervisor.RestartEngine,
		removePID: func(dir string) {
			_ = supervisor.RemovePIDIfMatch(filepath.Join(dir, config.MenuPidFile), os.Getpid())
		},
		stopMenu: func() {
			C.AshoreMenuStop()
		},
		poke: poke,
		onActionStart: func(op string) {
			if errs != nil {
				errs.ActionStart(op)
			}
			if poke != nil {
				poke()
			}
		},
		onError: func(msg string) {
			if errs != nil {
				errs.RecordMessage(msg)
			}
		},
		logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format, args...)
		},
	}
}

var containerActions = newContainerActionController(func() {
	app.poke()
})

var podActions = newPodActionController(func() {
	app.poke()
})


//export ashoreOnStart
func ashoreOnStart() {
	app.lifecycle.Start(app.stateDir())
}

//export ashoreOnStop
func ashoreOnStop() {
	app.lifecycle.Stop(app.stateDir())
}

//export ashoreOnRestart
func ashoreOnRestart() {
	app.lifecycle.Restart(app.stateDir())
}

//export ashoreOnQuit
func ashoreOnQuit() {
	app.lifecycle.Quit(app.stateDir())
}

func openPathInWorkspace(path string) {
	cstr := C.CString(path)
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuOpenPath(cstr)
}

func revealPathInWorkspace(path string) {
	cstr := C.CString(path)
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuRevealPath(cstr)
}

func copyStringToPasteboard(text string) {
	cstr := C.CString(text)
	defer C.free(unsafe.Pointer(cstr))
	C.AshoreMenuCopyString(cstr)
}

//export ashoreOnOpenEngineLog
func ashoreOnOpenEngineLog() {
	dir := app.stateDir()
	go func() {
		path, revealOnly := openEngineLogPath(dir)
		if path == "" {
			return
		}
		if revealOnly {
			revealPathInWorkspace(path)
			return
		}
		openPathInWorkspace(path)
	}()
}

//export ashoreOnOpenConfig
func ashoreOnOpenConfig() {
	dir := app.stateDir()
	go func() {
		path, err := ensureConfigFilePath(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ashore: open config: %v\n", err)
			return
		}
		openPathInWorkspace(path)
	}()
}

//export ashoreOnRevealStateFolder
func ashoreOnRevealStateFolder() {
	dir := app.stateDir()
	go func() {
		path := stateFolderPath(dir)
		if path == "" {
			return
		}
		revealPathInWorkspace(path)
	}()
}

//export ashoreOnCopyDockerHost
func ashoreOnCopyDockerHost() {
	dir := app.stateDir()
	go func() {
		val, err := dockerHostValue(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ashore: copy DOCKER_HOST: %v\n", err)
			return
		}
		copyStringToPasteboard(val)
	}()
}

//export ashoreOnWillSleep
func ashoreOnWillSleep() {
	app.power.WillSleep()
}

//export ashoreOnDidWake
func ashoreOnDidWake() {
	app.power.DidWake()
}

//export ashoreOnWillPowerOff
func ashoreOnWillPowerOff() {
	app.power.WillPowerOff(app.stateDir())
}

//export ashoreOnUseContext
func ashoreOnUseContext() {
	dir := app.stateDir()
	go func() {
		if err := app.context.UseAshore(dir); err != nil {
			fmt.Fprintf(os.Stderr, "ashore: use docker context: %v\n", err)
		}
	}()
}

//export ashoreOnK8sStart
func ashoreOnK8sStart() {
	app.k8s.Start(app.stateDir())
}

//export ashoreOnK8sStop
func ashoreOnK8sStop() {
	app.k8s.Stop(app.stateDir())
}

//export ashoreOnK8sRestart
func ashoreOnK8sRestart() {
	app.k8s.Restart(app.stateDir())
}

//export ashoreOnUseKubeContext
func ashoreOnUseKubeContext() {
	dir := app.stateDir()
	go func() {
		if err := app.k8s.UseAshore(dir); err != nil {
			fmt.Fprintf(os.Stderr, "ashore: use kube context: %v\n", err)
		}
	}()
}

//export ashoreOnOpenK8sLog
func ashoreOnOpenK8sLog() {
	dir := app.stateDir()
	go func() {
		path, revealOnly := openK8sLogPath(dir)
		if path == "" {
			return
		}
		if revealOnly {
			revealPathInWorkspace(path)
			return
		}
		openPathInWorkspace(path)
	}()
}

//export ashoreOnCopyKubeconfig
func ashoreOnCopyKubeconfig() {
	dir := app.stateDir()
	go func() {
		val, err := kubeconfigEnvValue(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ashore: copy KUBECONFIG: %v\n", err)
			return
		}
		copyStringToPasteboard(val)
	}()
}

//export ashoreOnContainerStop
func ashoreOnContainerStop(id *C.char) {
	if id == nil {
		return
	}
	containerActions.Stop(app.stateDir(), C.GoString(id))
}

//export ashoreOnContainerRestart
func ashoreOnContainerRestart(id *C.char) {
	if id == nil {
		return
	}
	containerActions.Restart(app.stateDir(), C.GoString(id))
}

//export ashoreOnContainerLogs
func ashoreOnContainerLogs(id *C.char) {
	if id == nil {
		return
	}
	containerActions.OpenLogs(C.GoString(id))
}

//export ashoreOnContainerShell
func ashoreOnContainerShell(id *C.char) {
	if id == nil {
		return
	}
	containerActions.OpenShell(C.GoString(id))
}

//export ashoreOnPodLogs
func ashoreOnPodLogs(ns, name *C.char) {
	if ns == nil || name == nil {
		return
	}
	podActions.OpenLogs(C.GoString(ns), C.GoString(name))
}

//export ashoreOnPodShell
func ashoreOnPodShell(ns, name *C.char) {
	if ns == nil || name == nil {
		return
	}
	podActions.OpenShell(C.GoString(ns), C.GoString(name))
}

//export ashoreOnPodDelete
func ashoreOnPodDelete(ns, name *C.char) {
	if ns == nil || name == nil {
		return
	}
	podActions.Delete(app.stateDir(), C.GoString(ns), C.GoString(name))
}
