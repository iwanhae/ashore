//go:build darwin

package menu

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include "panel.h"
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/supervisor"
)

var (
	menuDir       string
	menuLifecycle = newLifecycleController()
)

func newLifecycleController() *lifecycleController {
	return &lifecycleController{
		startTimeout: 15 * time.Minute,
		ensureEngine: supervisor.EnsureEngine,
		ensureCtx:    ensureDockerContext,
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
		logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format, args...)
		},
	}
}

func ensureDockerContext(dir string) {
	cfg, err := config.Load(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ashore: load config: %v\n", err)
		return
	}
	if _, err := dockerctx.Ensure(cfg.Socket); err != nil {
		fmt.Fprintf(os.Stderr, "ashore: configure docker context: %v\n", err)
	}
}

//export ashoreOnStart
func ashoreOnStart() {
	menuLifecycle.Start(menuDir)
}

//export ashoreOnStop
func ashoreOnStop() {
	menuLifecycle.Stop(menuDir)
}

//export ashoreOnRestart
func ashoreOnRestart() {
	menuLifecycle.Restart(menuDir)
}

//export ashoreOnQuit
func ashoreOnQuit() {
	menuLifecycle.Quit(menuDir)
}
