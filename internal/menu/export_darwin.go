//go:build darwin

package menu

/*
#cgo LDFLAGS: -framework Cocoa
#include "panel.h"
*/
import "C"

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"ashore/internal/config"
	"ashore/internal/supervisor"
)

var menuDir string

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
		if err := supervisor.Stop(dir); err != nil {
			fmt.Fprintf(os.Stderr, "ashore: stop engine: %v\n", err)
		}
		poke()
	}()
}

//export ashoreOnQuit
func ashoreOnQuit() {
	if menuDir != "" {
		_ = os.Remove(filepath.Join(menuDir, config.MenuPidFile))
	}
	C.AshoreMenuStop()
}
