package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"runtime/debug"

	"ashore/internal/supervisor"
	"ashore/internal/upgrade"
)

var (
	upgradeRun     = upgrade.Run
	upgradeRunning = func(stateDir string) bool {
		if _, ok := supervisor.EnginePID(stateDir); ok {
			return true
		}
		_, ok := supervisor.MenuPID(stateDir)
		return ok
	}
	upgradeRestart = supervisor.Restart
)

func init() {
	registerCommand(command{
		name:    "upgrade",
		group:   groupDiagnostics,
		order:   35,
		summary: "download and install a newer Ashore release (--check, --version, --restart)",
		run:     runUpgrade,
	})
}

func runUpgrade(ctx context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	var (
		checkOnly     bool
		targetVersion string
		restart       bool
	)
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.BoolVar(&checkOnly, "check", false, "check for a newer release without downloading or replacing anything")
	fs.StringVar(&targetVersion, "version", "", "install a specific release tag (e.g. v0.2.0)")
	fs.BoolVar(&restart, "restart", false, "restart Ashore after upgrading if it is currently running")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore upgrade [--check] [--version <vX.Y.Z>] [--restart]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}

	res, err := upgradeRun(ctx, upgrade.Options{
		CurrentVersion: currentUpgradeVersion(),
		TargetVersion:  targetVersion,
		CheckOnly:      checkOnly,
		Stdout:         stdout,
	})
	if err != nil {
		return 1, err
	}

	if checkOnly {
		if res.UpdateAvailable {
			fmt.Fprintf(stdout, "Update available: %s -> %s\n", res.CurrentVersion, res.TargetVersion)
			if res.ReleaseURL != "" {
				fmt.Fprintf(stdout, "Release: %s\n", res.ReleaseURL)
			}
			if targetVersion != "" {
				fmt.Fprintf(stdout, "Run `ashore upgrade --version %s` to install.\n", res.TargetVersion)
			} else {
				fmt.Fprintln(stdout, "Run `ashore upgrade` to install.")
			}
		} else if targetVersion != "" {
			fmt.Fprintf(stdout, "Ashore is already at %s.\n", res.TargetVersion)
		} else {
			fmt.Fprintf(stdout, "Ashore is up to date (%s).\n", res.CurrentVersion)
		}
		return 0, nil
	}

	if !res.Upgraded {
		if targetVersion != "" {
			fmt.Fprintf(stdout, "Ashore is already at %s.\n", res.TargetVersion)
		} else {
			fmt.Fprintf(stdout, "Ashore is already up to date (%s).\n", res.CurrentVersion)
		}
		return 0, nil
	}

	fmt.Fprintf(stdout, "Upgraded ashore %s -> %s (%s)\n", res.CurrentVersion, res.TargetVersion, res.TargetPath)
	if upgradeRunning(stateDir) {
		if restart {
			fmt.Fprintln(stdout, "Restarting Ashore...")
			if err := upgradeRestart(ctx, stateDir, supervisor.StartOptions{Stdout: stdout, Stderr: stderr}); err != nil {
				return 1, err
			}
		} else {
			fmt.Fprintln(stdout, "Ashore is running. Run `ashore restart` to use the new version.")
		}
	}
	return 0, nil
}

func currentUpgradeVersion() string {
	v := version
	if v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && len(s.Value) >= 7 {
					return "dev+" + s.Value[:7]
				}
			}
		}
	}
	return v
}
