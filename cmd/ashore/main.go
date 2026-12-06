package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"ashore/internal/config"
	"ashore/internal/engine"
	"ashore/internal/menu"
	"ashore/internal/supervisor"
)

func main() {
	// menu's init pins this goroutine to the AppKit thread. Other commands
	// release it so the engine is not stuck on that thread.
	if runtime.GOOS == "darwin" && (len(os.Args) < 2 || os.Args[1] != "menu") {
		runtime.UnlockOSThread()
	}
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	stateDir, err := config.StateDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	switch args[0] {
	case "start":
		err = supervisor.Start(ctx, stateDir)
	case "stop":
		err = supervisor.Stop(stateDir)
	case "status":
		err = supervisor.Status(stateDir)
	case "logs":
		follow := false
		fs := flag.NewFlagSet("logs", flag.ContinueOnError)
		fs.SetOutput(stderr)
		fs.BoolVar(&follow, "f", false, "follow the log")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		err = supervisor.Logs(ctx, stateDir, follow)
	case "menu":
		if len(args) >= 2 && args[1] == "-preview" {
			if len(args) < 3 {
				err = fmt.Errorf("ashore: menu -preview needs a directory")
				break
			}
			err = menu.Preview(args[2])
			break
		}
		err = menu.Run(ctx, stateDir)
	case "engine":
		cfg, loadErr := config.Load(stateDir)
		if loadErr != nil {
			err = loadErr
			break
		}
		err = engine.Run(ctx, cfg)
	case "help", "-h", "--help":
		usage(stderr)
		return 0
	default:
		fmt.Fprintf(stderr, "ashore: unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `Ashore runs Docker Engine on this Mac without a Linux virtual machine.

Usage:
  ashore start       start dockerd and the menu bar
  ashore stop        stop dockerd
  ashore status      show whether the engine and the menu are up
  ashore menu        show the menu bar without starting dockerd
  ashore logs [-f]   show the engine log

State is kept in ~/.ashore. Point the Docker CLI at the socket printed by start.
`)
}
