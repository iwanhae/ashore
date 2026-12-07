//go:build darwin

package menu

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include "panel.h"
*/
import "C"

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ashore/internal/config"
	"ashore/internal/supervisor"
)

var (
	menuDir  string
	quitOnce sync.Once
)

//export ashoreOnStart
func ashoreOnStart() {
	dir := menuDir
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := supervisor.EnsureEngine(ctx, dir); err != nil {
			fmt.Fprintf(os.Stderr, "ashore: start engine: %v\n", err)
		}
		poke()
	}()
}

//export ashoreOnStop
func ashoreOnStop() {
	dir := menuDir
	go func() {
		if _, _, err := supervisor.StopEngine(dir, false); err != nil {
			fmt.Fprintf(os.Stderr, "ashore: stop engine: %v\n", err)
		}
		poke()
	}()
}

//export ashoreOnRestart
func ashoreOnRestart() {
	dir := menuDir
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := supervisor.RestartEngine(ctx, dir); err != nil {
			fmt.Fprintf(os.Stderr, "ashore: restart engine: %v\n", err)
		}
		poke()
	}()
}

//export ashoreOnQuit
func ashoreOnQuit() {
	quitOnce.Do(func() {
		dir := menuDir
		go func() {
			if dir != "" {
				if _, _, err := supervisor.StopEngine(dir, false); err != nil {
					fmt.Fprintf(os.Stderr, "ashore: stop engine: %v\n", err)
				}
				_ = os.Remove(filepath.Join(dir, config.MenuPidFile))
			}
			C.AshoreMenuStop()
		}()
	})
}
