package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setTempStateDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ashore-cli-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("ASHORE_STATE_DIR", dir)
	return dir
}

func TestHelpAndFlagRejection(t *testing.T) {
	setTempStateDir(t)

	for _, cmd := range []string{"start", "stop", "restart", "status", "mount", "config", "use", "logs", "doctor", "reset"} {
		var out, errBuf bytes.Buffer
		code := run([]string{cmd, "--help"}, strings.NewReader(""), &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s --help returned %d (stdout=%q stderr=%q)", cmd, code, out.String(), errBuf.String())
		}
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"stop", "--bogus"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("stop --bogus returned %d, want 2", code)
	}
	errBuf.Reset()
	if code := run([]string{"start", "extra"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("start extra returned %d, want 2", code)
	}
	errBuf.Reset()
	if code := run([]string{"menu"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("removed menu command returned %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "no longer a standalone command") {
		t.Fatalf("unexpected menu message: %q", errBuf.String())
	}
}

func TestVersionAndRootHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("version returned %d", code)
	}
	if !strings.HasPrefix(out.String(), "ashore ") {
		t.Fatalf("version output = %q", out.String())
	}

	out.Reset()
	if code := run([]string{"--help"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("--help returned %d", code)
	}
	if strings.Contains(out.String(), "__engine") || strings.Contains(out.String(), "__menu") {
		t.Fatalf("internal commands leaked into help:\n%s", out.String())
	}
}

func TestMountAndConfigFlow(t *testing.T) {
	dir := setTempStateDir(t)
	hostDir := t.TempDir()

	var out, errBuf bytes.Buffer
	if code := run([]string{"mount", "add", hostDir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount add returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	if code := run([]string{"mount"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount ls returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), hostDir) {
		t.Fatalf("mount ls missing %s:\n%s", hostDir, out.String())
	}

	out.Reset()
	if code := run([]string{"config", "set", "memory", "4g"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config set returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	if code := run([]string{"config", "show"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config show returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "4096 MB") {
		t.Fatalf("config show = %s", out.String())
	}

	out.Reset()
	if code := run([]string{"mount", "rm", hostDir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount rm returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	if code := run([]string{"config", "path"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config path returned %d", code)
	}
	if strings.TrimSpace(out.String()) != filepath.Join(dir, "config.json") {
		t.Fatalf("config path = %q", out.String())
	}
}

func TestStatusStoppedExitsNonZero(t *testing.T) {
	setTempStateDir(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"status"}, strings.NewReader(""), &out, &errBuf)
	if code != 1 {
		t.Fatalf("stopped status returned %d, want 1", code)
	}
	if !strings.Contains(out.String(), "Status:   stopped") {
		t.Fatalf("status output = %q", out.String())
	}
}
