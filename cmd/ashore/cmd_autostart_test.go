package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ashore/internal/autostart"
)

func stubAutostartForTest(t *testing.T, plistPath, exePath string, runner autostart.Runner) {
	t.Helper()
	origPlist := autostartPlistPath
	origExe := autostartExecutable
	origStatus := autostartStatus
	origEnable := autostartEnable
	origDisable := autostartDisable
	t.Cleanup(func() {
		autostartPlistPath = origPlist
		autostartExecutable = origExe
		autostartStatus = origStatus
		autostartEnable = origEnable
		autostartDisable = origDisable
	})

	mgr := &autostart.Manager{
		PlistPath: plistPath,
		GetUID:    func() int { return 501 },
		EnvPath:   func() string { return "/usr/bin:/bin" },
		Run:       runner,
	}
	autostartPlistPath = func() (string, error) { return plistPath, nil }
	autostartExecutable = func() (string, error) { return exePath, nil }
	autostartStatus = autostart.Status
	autostartEnable = mgr.Enable
	autostartDisable = mgr.Disable
}

func TestAutostartHelpAndRejection(t *testing.T) {
	setTempStateDir(t)

	for _, args := range [][]string{
		{"autostart", "--help"},
		{"autostart", "-h"},
		{"autostart", "help"},
		{"autostart", "status", "--help"},
		{"autostart", "enable", "--help"},
		{"autostart", "disable", "--help"},
	} {
		var out, errBuf bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("%v returned %d, want 0 (stdout=%q stderr=%q)", args, code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String()+errBuf.String(), "Usage:") {
			t.Fatalf("%v missing usage output", args)
		}
	}

	for _, args := range [][]string{
		{"autostart", "bogus"},
		{"autostart", "status", "extra"},
		{"autostart", "enable", "--unknown"},
		{"autostart", "disable", "extra"},
	} {
		var out, errBuf bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errBuf); code != 2 {
			t.Fatalf("%v returned %d, want 2 (stderr=%q)", args, code, errBuf.String())
		}
	}
}

func TestAutostartCommandRegisteredInConfigurationGroup(t *testing.T) {
	cmds := registeredCommands()
	var found *command
	for i := range cmds {
		if cmds[i].name == "autostart" {
			found = &cmds[i]
			break
		}
	}
	if found == nil {
		t.Fatal("autostart command not registered")
	}
	if found.group != groupConfiguration || found.order != 40 {
		t.Fatalf("autostart registered with group=%q order=%d, want group=%q order=40",
			found.group, found.order, groupConfiguration)
	}
}

func TestAutostartStatusEnableDisableFlow(t *testing.T) {
	setTempStateDir(t)
	tmp := t.TempDir()
	plistPath := filepath.Join(tmp, "LaunchAgents", autostart.PlistFileName)
	binA := filepath.Join(tmp, "ashore-a")
	binB := filepath.Join(tmp, "ashore-b")
	for _, p := range []string{binA, binB} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var calls [][]string
	stubAutostartForTest(t, plistPath, binA, func(name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	})

	// Initial status (default subcommand): disabled.
	var out, errBuf bytes.Buffer
	if code := run([]string{"autostart"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("autostart returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Autostart: disabled") {
		t.Fatalf("unexpected initial status: %q", out.String())
	}

	// Disable when already disabled on darwin.
	if runtime.GOOS == "darwin" {
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"autostart", "disable"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("autostart disable (already disabled) returned %d: %s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "already disabled") {
			t.Fatalf("unexpected disable output: %q", out.String())
		}

		// Enable.
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"autostart", "enable"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("autostart enable returned %d: %s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "Enabled autostart at login.") || !strings.Contains(out.String(), binA) {
			t.Fatalf("unexpected enable output: %q", out.String())
		}
		if len(calls) != 1 || !slices.Equal(calls[0], []string{"launchctl", "bootstrap", "gui/501", plistPath}) {
			t.Fatalf("unexpected launchctl calls on enable: %v", calls)
		}

		// Status: enabled and matching.
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"autostart", "status"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("autostart status returned %d: %s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "Autostart: enabled") || strings.Contains(out.String(), "Warning:") {
			t.Fatalf("unexpected enabled status output: %q", out.String())
		}

		// Status with different current executable warns about mismatch.
		autostartExecutable = func() (string, error) { return binB, nil }
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"autostart", "status"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("autostart status (mismatch) returned %d: %s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "Warning:") || !strings.Contains(out.String(), "differs from current executable") {
			t.Fatalf("expected mismatch warning in output: %q", out.String())
		}

		// Disable removes plist.
		calls = nil
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"autostart", "disable"}, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("autostart disable returned %d: %s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "Disabled autostart at login") {
			t.Fatalf("unexpected disable output: %q", out.String())
		}
		if len(calls) != 1 || !slices.Equal(calls[0], []string{"launchctl", "bootout", "gui/501", plistPath}) {
			t.Fatalf("unexpected launchctl calls on disable: %v", calls)
		}
		if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
			t.Fatalf("plist should be removed, err=%v", err)
		}
	} else {
		// On non-darwin, enable/disable return a clear macOS-only error.
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"autostart", "enable"}, strings.NewReader(""), &out, &errBuf); code != 1 {
			t.Fatalf("autostart enable on %s returned %d, want 1", runtime.GOOS, code)
		}
		if !strings.Contains(errBuf.String(), "only supported on macOS") {
			t.Fatalf("unexpected error on %s: %q", runtime.GOOS, errBuf.String())
		}
	}
}
