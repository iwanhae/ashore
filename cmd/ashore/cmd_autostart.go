package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"ashore/internal/autostart"
)

var (
	autostartPlistPath  = autostart.DefaultPlistPath
	autostartExecutable = autostart.ExecutablePath
	autostartStatus     = autostart.Status
	autostartEnable     = autostart.Enable
	autostartDisable    = autostart.Disable
)

func init() {
	registerCommand(command{
		name:    "autostart",
		group:   groupConfiguration,
		order:   40,
		summary: "start Ashore automatically at macOS login (status, enable, disable)",
		run:     runAutostart,
	})
}

func runAutostart(_ context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	sub := "status"
	subArgs := args
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			autostartUsage(stdout)
			return 0, nil
		case "status", "enable", "disable":
			sub = args[0]
			subArgs = args[1:]
		default:
			fmt.Fprintf(stderr, "ashore autostart: unknown subcommand %q\n\n", args[0])
			autostartUsage(stderr)
			return 2, nil
		}
	}

	switch sub {
	case "status":
		fs := flag.NewFlagSet("autostart status", flag.ContinueOnError)
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore autostart [status]")
		}
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		plistPath, err := autostartPlistPath()
		if err != nil {
			return 1, err
		}
		exe, _ := autostartExecutable()
		info, err := autostartStatus(plistPath, exe)
		if err != nil {
			return 1, err
		}
		if !info.Enabled {
			fmt.Fprintln(stdout, "Autostart: disabled")
			fmt.Fprintf(stdout, "Plist:     %s (not installed)\n", info.PlistPath)
			return 0, nil
		}
		fmt.Fprintln(stdout, "Autostart: enabled")
		fmt.Fprintf(stdout, "Plist:     %s\n", info.PlistPath)
		fmt.Fprintf(stdout, "Binary:    %s\n", info.BinaryPath)
		if !info.BinaryExists {
			fmt.Fprintf(stdout, "Warning:   binary %s does not exist (run `ashore autostart enable` to update)\n", info.BinaryPath)
		} else if exe != "" && !info.BinaryMatches {
			fmt.Fprintf(stdout, "Warning:   binary differs from current executable %s (run `ashore autostart enable` to update)\n", exe)
		}
		return 0, nil

	case "enable":
		fs := flag.NewFlagSet("autostart enable", flag.ContinueOnError)
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore autostart enable")
		}
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		exe, err := autostartExecutable()
		if err != nil {
			return 1, err
		}
		if err := autostartEnable(stateDir, exe); err != nil {
			return 1, err
		}
		plistPath, _ := autostartPlistPath()
		fmt.Fprintln(stdout, "Enabled autostart at login.")
		if plistPath != "" {
			fmt.Fprintf(stdout, "Plist:  %s\n", plistPath)
		}
		fmt.Fprintf(stdout, "Binary: %s\n", exe)
		return 0, nil

	case "disable":
		fs := flag.NewFlagSet("autostart disable", flag.ContinueOnError)
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore autostart disable")
		}
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		plistPath, err := autostartPlistPath()
		if err != nil {
			return 1, err
		}
		info, statusErr := autostartStatus(plistPath, "")
		if err := autostartDisable(); err != nil {
			return 1, err
		}
		if statusErr == nil && !info.Enabled {
			fmt.Fprintln(stdout, "Autostart is already disabled.")
			return 0, nil
		}
		fmt.Fprintf(stdout, "Disabled autostart at login (removed %s).\n", plistPath)
		return 0, nil
	}
	return 0, nil
}

func autostartUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  ashore autostart [status]   show whether login autostart is enabled
  ashore autostart enable     install and load the macOS LaunchAgent
  ashore autostart disable    unload and remove the macOS LaunchAgent
`)
}
