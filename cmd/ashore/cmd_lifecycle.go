package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"ashore/internal/supervisor"
)

func init() {
	registerCommand(command{
		name:    "start",
		group:   groupLifecycle,
		order:   10,
		summary: "start Ashore, select the Docker context, and show the menu bar",
		run:     runStart,
	})
	registerCommand(command{
		name:    "stop",
		group:   groupLifecycle,
		order:   20,
		summary: "stop Ashore and close the menu bar",
		run:     runStop,
	})
	registerCommand(command{
		name:    "restart",
		group:   groupLifecycle,
		order:   30,
		summary: "restart Ashore",
		run:     runRestart,
	})
	registerCommand(command{
		name:    "status",
		group:   groupLifecycle,
		order:   40,
		summary: "show engine, API, Docker context, and mount status",
		run:     runStatus,
	})
}

func runStart(ctx context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.StartOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.BoolVar(&opts.NoMenu, "no-menu", false, "do not launch the menu bar status item")
	fs.BoolVar(&opts.NoContext, "no-context", false, "do not create or switch the Docker CLI context")
	fs.BoolVar(&opts.WithK8s, "k8s", false, "also start the built-in Kubernetes (k3s) cluster")
	fs.BoolVar(&opts.Verbose, "verbose", false, "stream engine startup logs")
	fs.BoolVar(&opts.Verbose, "v", false, "stream engine startup logs")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore start [--no-menu] [--no-context] [--k8s] [-v|--verbose]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Start(ctx, stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runStop(_ context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.StopOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	fs.BoolVar(&opts.Force, "force", false, "force-kill the engine immediately")
	fs.BoolVar(&opts.KeepMenu, "keep-menu", false, "leave the menu bar icon running")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore stop [--force] [--keep-menu]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Stop(stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runRestart(ctx context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.StartOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("restart", flag.ContinueOnError)
	fs.BoolVar(&opts.NoMenu, "no-menu", false, "do not launch the menu bar status item")
	fs.BoolVar(&opts.NoContext, "no-context", false, "do not create or switch the Docker CLI context")
	fs.BoolVar(&opts.WithK8s, "k8s", false, "also start the built-in Kubernetes (k3s) cluster")
	fs.BoolVar(&opts.Verbose, "verbose", false, "stream engine startup logs")
	fs.BoolVar(&opts.Verbose, "v", false, "stream engine startup logs")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore restart [--no-menu] [--no-context] [--k8s] [-v|--verbose]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Restart(ctx, stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runStatus(_ context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	var asJSON bool
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.BoolVar(&asJSON, "json", false, "print status as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore status [--json]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	rep, err := supervisor.InspectStatus(stateDir)
	if err != nil {
		return 1, err
	}
	if err := supervisor.PrintStatus(stdout, rep, asJSON); err != nil {
		return 1, err
	}
	if !rep.Healthy() {
		return 1, nil
	}
	return 0, nil
}
