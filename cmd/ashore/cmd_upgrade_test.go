package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"ashore/internal/supervisor"
	"ashore/internal/upgrade"
)

func TestUpgradeHelpAndFlags(t *testing.T) {
	setTempStateDir(t)

	var out, errBuf bytes.Buffer
	if code := run([]string{"upgrade", "--help"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("upgrade --help returned %d (stdout=%q stderr=%q)", code, out.String(), errBuf.String())
	}
	for _, flagName := range []string{"--check", "--version", "--restart"} {
		if !strings.Contains(errBuf.String(), flagName) {
			t.Fatalf("upgrade --help missing %s:\n%s", flagName, errBuf.String())
		}
	}

	// Verify upgrade appears in top-level help under Diagnostics before version.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--help"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("--help returned %d", code)
	}
	helpOut := out.String()
	diagIdx := strings.Index(helpOut, "Diagnostics:")
	upgIdx := strings.Index(helpOut, "  ashore upgrade ")
	verIdx := strings.Index(helpOut, "  ashore version ")
	if diagIdx < 0 || upgIdx < 0 || verIdx < 0 || !(diagIdx < upgIdx && upgIdx < verIdx) {
		t.Fatalf("expected upgrade under Diagnostics before version:\n%s", helpOut)
	}

	// Unknown flag and unexpected positional argument exit with code 2.
	for _, args := range [][]string{
		{"upgrade", "--bogus"},
		{"upgrade", "extra"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(args, strings.NewReader(""), &out, &errBuf); code != 2 {
			t.Fatalf("%v returned %d, want 2 (stderr=%q)", args, code, errBuf.String())
		}
	}
}

func TestUpgradeCommandFlows(t *testing.T) {
	setTempStateDir(t)

	origRun := upgradeRun
	origRunning := upgradeRunning
	origRestart := upgradeRestart
	t.Cleanup(func() {
		upgradeRun = origRun
		upgradeRunning = origRunning
		upgradeRestart = origRestart
	})

	t.Run("check update available", func(t *testing.T) {
		var gotOpts upgrade.Options
		upgradeRun = func(_ context.Context, opts upgrade.Options) (upgrade.Result, error) {
			gotOpts = opts
			return upgrade.Result{
				CurrentVersion:  "v0.1.0",
				TargetVersion:   "v0.2.0",
				ReleaseURL:      "https://github.com/iwanhae/ashore/releases/tag/v0.2.0",
				UpdateAvailable: true,
			}, nil
		}

		var out, errBuf bytes.Buffer
		if code := run([]string{"upgrade", "--check"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("returned %d, stderr=%q", code, errBuf.String())
		}
		if !gotOpts.CheckOnly {
			t.Fatal("CheckOnly was false, want true")
		}
		if !strings.Contains(out.String(), "Update available: v0.1.0 -> v0.2.0") {
			t.Fatalf("unexpected stdout: %q", out.String())
		}
	})

	t.Run("check already up to date", func(t *testing.T) {
		upgradeRun = func(_ context.Context, _ upgrade.Options) (upgrade.Result, error) {
			return upgrade.Result{
				CurrentVersion:  "v0.2.0",
				TargetVersion:   "v0.2.0",
				UpdateAvailable: false,
			}, nil
		}

		var out, errBuf bytes.Buffer
		if code := run([]string{"upgrade", "--check"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("returned %d, stderr=%q", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "up to date (v0.2.0)") {
			t.Fatalf("unexpected stdout: %q", out.String())
		}
	})

	t.Run("upgrade with version and running note", func(t *testing.T) {
		var gotOpts upgrade.Options
		upgradeRun = func(_ context.Context, opts upgrade.Options) (upgrade.Result, error) {
			gotOpts = opts
			return upgrade.Result{
				CurrentVersion:  "v0.1.0",
				TargetVersion:   "v0.2.0",
				TargetPath:      "/usr/local/bin/ashore",
				UpdateAvailable: true,
				Upgraded:        true,
			}, nil
		}
		upgradeRunning = func(string) bool { return true }
		restarted := false
		upgradeRestart = func(context.Context, string, supervisor.StartOptions) error {
			restarted = true
			return nil
		}

		var out, errBuf bytes.Buffer
		if code := run([]string{"upgrade", "--version", "v0.2.0"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("returned %d, stderr=%q", code, errBuf.String())
		}
		if gotOpts.TargetVersion != "v0.2.0" {
			t.Fatalf("TargetVersion = %q, want v0.2.0", gotOpts.TargetVersion)
		}
		if restarted {
			t.Fatal("should not restart without --restart")
		}
		if !strings.Contains(out.String(), "Upgraded ashore v0.1.0 -> v0.2.0") || !strings.Contains(out.String(), "ashore restart") {
			t.Fatalf("unexpected stdout: %q", out.String())
		}
	})

	t.Run("upgrade with --restart triggers restart when running", func(t *testing.T) {
		upgradeRun = func(_ context.Context, _ upgrade.Options) (upgrade.Result, error) {
			return upgrade.Result{
				CurrentVersion:  "v0.1.0",
				TargetVersion:   "v0.2.0",
				TargetPath:      "/usr/local/bin/ashore",
				UpdateAvailable: true,
				Upgraded:        true,
			}, nil
		}
		upgradeRunning = func(string) bool { return true }
		restarted := false
		upgradeRestart = func(context.Context, string, supervisor.StartOptions) error {
			restarted = true
			return nil
		}

		var out, errBuf bytes.Buffer
		if code := run([]string{"upgrade", "--restart"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("returned %d, stderr=%q", code, errBuf.String())
		}
		if !restarted {
			t.Fatal("expected restart to be called when --restart is passed and Ashore is running")
		}
	})

	t.Run("upgrade error exits 1", func(t *testing.T) {
		upgradeRun = func(_ context.Context, _ upgrade.Options) (upgrade.Result, error) {
			return upgrade.Result{}, errors.New("boom")
		}
		var out, errBuf bytes.Buffer
		if code := run([]string{"upgrade"}, strings.NewReader(""), &out, &errBuf); code != 1 {
			t.Fatalf("returned %d, want 1", code)
		}
		if !strings.Contains(errBuf.String(), "boom") {
			t.Fatalf("stderr = %q, want boom", errBuf.String())
		}
	})
}
