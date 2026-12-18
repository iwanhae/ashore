package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"

	"ashore/internal/supervisor"
)

func init() {
	registerCommand(command{
		name:    "logs",
		group:   groupDiagnostics,
		order:   10,
		summary: "show recent logs (-f to follow, --k8s for Kubernetes, --menu for menu bar)",
		run:     runLogs,
	})
	registerCommand(command{
		name:    "doctor",
		group:   groupDiagnostics,
		order:   20,
		summary: "verify prerequisites, signing, Docker context, and health",
		run:     runDoctor,
	})
	registerCommand(command{
		name:    "reset",
		group:   groupDiagnostics,
		order:   30,
		summary: "stop Ashore and delete stored volumes (--cache, --all)",
		run:     runReset,
	})
	registerCommand(command{
		name:    "version",
		group:   groupDiagnostics,
		order:   40,
		summary: "print version information",
		run:     runVersion,
	})
}

func runLogs(ctx context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.LogOptions{Tail: 100}
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	fs.BoolVar(&opts.Follow, "f", false, "follow log output")
	fs.BoolVar(&opts.Follow, "follow", false, "follow log output")
	fs.IntVar(&opts.Tail, "n", 100, "number of recent lines to show")
	fs.IntVar(&opts.Tail, "tail", 100, "number of recent lines to show")
	fs.BoolVar(&opts.All, "all", false, "show the entire log file")
	fs.BoolVar(&opts.Menu, "menu", false, "show the menu bar log instead of the engine log")
	fs.BoolVar(&opts.K8s, "k8s", false, "show the Kubernetes log instead of the engine log")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore logs [-f|--follow] [-n|--tail N] [--all] [--menu] [--k8s]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Logs(ctx, stateDir, opts, stdout); err != nil {
		return 1, err
	}
	return 0, nil
}

func runDoctor(_ context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore doctor")
		fmt.Fprintln(stderr, "Check macOS requirements, signing, config, Docker CLI, and engine health.")
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if !supervisor.Doctor(stateDir, stdout) {
		return 1, nil
	}
	return 0, nil
}

func runReset(_ context.Context, stateDir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	var opts supervisor.ResetOptions
	fs := flag.NewFlagSet("reset", flag.ContinueOnError)
	fs.BoolVar(&opts.Cache, "cache", false, "also remove cached engine OCI image layers")
	fs.BoolVar(&opts.All, "all", false, "remove the entire state directory and the \"ashore\" Docker context")
	fs.BoolVar(&opts.Yes, "y", false, "skip confirmation prompt")
	fs.BoolVar(&opts.Yes, "yes", false, "skip confirmation prompt")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore reset [--cache] [--all] [-y|--yes]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Reset(stateDir, opts, stdin, stdout, stderr); err != nil {
		return 1, err
	}
	return 0, nil
}

func runVersion(_ context.Context, _ string, _ []string, _ io.Reader, stdout, _ io.Writer) (int, error) {
	fmt.Fprintln(stdout, versionString())
	return 0, nil
}

func versionString() string {
	v := version
	if v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && len(s.Value) >= 7 {
					v = "dev+" + s.Value[:7]
					break
				}
			}
		}
	}
	return fmt.Sprintf("ashore %s (%s/%s)", v, runtime.GOOS, runtime.GOARCH)
}
