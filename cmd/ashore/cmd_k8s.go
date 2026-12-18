package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"ashore/internal/config"
	"ashore/internal/kubectx"
	"ashore/internal/supervisor"
)

func init() {
	registerCommand(command{
		name:    "k8s",
		group:   groupLifecycle,
		order:   50,
		summary: "manage the built-in k3s Kubernetes cluster (start, stop, status, load, ...)",
		run:     runK8s,
	})
}

func runK8s(ctx context.Context, stateDir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		k8sUsage(stderr)
		return 2, nil
	}
	sub := args[0]
	subArgs := args[1:]
	switch sub {
	case "-h", "--help", "help":
		k8sUsage(stdout)
		return 0, nil
	case "start":
		return runK8sStart(ctx, stateDir, subArgs, stdout, stderr)
	case "stop":
		return runK8sStop(stateDir, subArgs, stdout, stderr)
	case "restart":
		return runK8sRestart(ctx, stateDir, subArgs, stdout, stderr)
	case "status":
		return runK8sStatus(stateDir, subArgs, stdout, stderr)
	case "logs":
		return runK8sLogs(ctx, stateDir, subArgs, stdout, stderr)
	case "load":
		return runK8sLoad(ctx, stateDir, subArgs, stdout, stderr)
	case "use":
		return runK8sUse(stateDir, subArgs, stdout, stderr)
	case "kubeconfig":
		return runK8sKubeconfig(stateDir, subArgs, stdout, stderr)
	case "reset":
		return runK8sReset(stateDir, subArgs, stdin, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "ashore k8s: unknown subcommand %q\n\n", sub)
		k8sUsage(stderr)
		return 2, nil
	}
}

func runK8sStart(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.K8sStartOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("k8s start", flag.ContinueOnError)
	fs.BoolVar(&opts.NoKubeconfig, "no-kubeconfig", false, "do not merge or switch the kubectl context")
	fs.BoolVar(&opts.Verbose, "verbose", false, "stream Kubernetes startup logs")
	fs.BoolVar(&opts.Verbose, "v", false, "stream Kubernetes startup logs")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s start [--no-kubeconfig] [-v|--verbose]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.StartK8s(ctx, stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runK8sStop(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.K8sStopOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("k8s stop", flag.ContinueOnError)
	fs.BoolVar(&opts.Force, "force", false, "force-kill Kubernetes immediately")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s stop [--force]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.StopK8s(stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runK8sRestart(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.K8sStartOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("k8s restart", flag.ContinueOnError)
	fs.BoolVar(&opts.NoKubeconfig, "no-kubeconfig", false, "do not merge or switch the kubectl context")
	fs.BoolVar(&opts.Verbose, "verbose", false, "stream Kubernetes startup logs")
	fs.BoolVar(&opts.Verbose, "v", false, "stream Kubernetes startup logs")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s restart [--no-kubeconfig] [-v|--verbose]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.RestartK8s(ctx, stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runK8sStatus(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	var asJSON bool
	fs := flag.NewFlagSet("k8s status", flag.ContinueOnError)
	fs.BoolVar(&asJSON, "json", false, "print status as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s status [--json]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	rep, err := supervisor.InspectK8sStatus(stateDir)
	if err != nil {
		return 1, err
	}
	if err := supervisor.PrintK8sStatus(stdout, rep, asJSON); err != nil {
		return 1, err
	}
	if !rep.Healthy() {
		return 1, nil
	}
	return 0, nil
}

func runK8sLogs(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.LogOptions{Tail: 100, K8s: true}
	fs := flag.NewFlagSet("k8s logs", flag.ContinueOnError)
	fs.BoolVar(&opts.Follow, "f", false, "follow log output")
	fs.BoolVar(&opts.Follow, "follow", false, "follow log output")
	fs.IntVar(&opts.Tail, "n", 100, "number of recent lines to show")
	fs.IntVar(&opts.Tail, "tail", 100, "number of recent lines to show")
	fs.BoolVar(&opts.All, "all", false, "show the entire log file")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s logs [-f|--follow] [-n|--tail N] [--all]")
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

func runK8sLoad(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("k8s load", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s load <image> [<image>...]")
		fmt.Fprintln(stderr, "Stream one or more images from Ashore's Docker engine into k3s.")
	}
	if code, ok := parseFlags(fs, args, -1, stderr); !ok {
		return code, nil
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return 2, nil
	}
	for _, img := range fs.Args() {
		fmt.Fprintf(stdout, "Loading %s into Kubernetes...\n", img)
		if err := supervisor.LoadK8sImage(ctx, stateDir, img, stdout, stderr); err != nil {
			return 1, err
		}
		fmt.Fprintf(stdout, "Loaded %s\n", img)
	}
	return 0, nil
}

func runK8sUse(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("k8s use", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s use")
		fmt.Fprintln(stderr, "Merge/update the \"ashore\" kubectl context and make it active.")
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	cfg, err := config.Load(stateDir)
	if err != nil {
		return 1, err
	}
	kcPath := config.K8sKubeconfigPath(stateDir)
	serverURL := config.K8sAPIServerURL(cfg.K8s.Port)
	var info kubectx.Info
	if _, statErr := os.Stat(kcPath); statErr == nil {
		info, err = kubectx.Ensure(kcPath, serverURL)
	} else {
		info, err = kubectx.Use(serverURL)
	}
	if err != nil {
		return 1, fmt.Errorf("ashore k8s: %w", err)
	}
	fmt.Fprintf(stdout, "Switched kubectl context to %q (%s)\n", kubectx.ContextName, serverURL)
	if info.KubeconfigEnv != "" {
		fmt.Fprintf(stderr, "note: KUBECONFIG=%s is set in your shell\n", info.KubeconfigEnv)
	}
	return 0, nil
}

func runK8sKubeconfig(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("k8s kubeconfig", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s kubeconfig")
		fmt.Fprintln(stderr, "Print the path to the k3s kubeconfig file.")
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	fmt.Fprintln(stdout, config.K8sKubeconfigPath(stateDir))
	return 0, nil
}

func runK8sReset(stateDir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	var opts supervisor.K8sResetOptions
	fs := flag.NewFlagSet("k8s reset", flag.ContinueOnError)
	fs.BoolVar(&opts.Yes, "y", false, "skip confirmation prompt")
	fs.BoolVar(&opts.Yes, "yes", false, "skip confirmation prompt")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore k8s reset [-y|--yes]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.ResetK8s(stateDir, opts, stdin, stdout, stderr); err != nil {
		return 1, err
	}
	return 0, nil
}

func k8sUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  ashore k8s start [--no-kubeconfig] [-v]    start k3s and configure the "ashore" kubectl context
  ashore k8s stop [--force]                  stop k3s
  ashore k8s restart [--no-kubeconfig] [-v]  restart k3s
  ashore k8s status [--json]                 show Kubernetes status
  ashore k8s logs [-f] [-n 100] [--all]      show Kubernetes logs
  ashore k8s load <image> [<image>...]       load Docker image(s) from Ashore into k3s
  ashore k8s use                             switch the active kubectl context to "ashore"
  ashore k8s kubeconfig                      print the k3s kubeconfig path
  ashore k8s reset [-y]                      stop k3s and wipe only Kubernetes cluster state
`)
}
