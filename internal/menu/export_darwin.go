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

func newLifecycleController(poke func(), errs *errorTracker) *lifecycleController {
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
