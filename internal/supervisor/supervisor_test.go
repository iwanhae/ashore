package supervisor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ashore/internal/config"
)

func TestTailFileAndLogs(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, config.LogFile)
	content := "line1\nline2\nline3\nline4\nline5\n"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := Logs(context.Background(), dir, LogOptions{Tail: 2}, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "line4\nline5\n" {
		t.Fatalf("tail 2 = %q", buf.String())
	}

	buf.Reset()
	if err := Logs(context.Background(), dir, LogOptions{All: true}, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != content {
		t.Fatalf("all = %q", buf.String())
	}
}

func TestReadFromOffsetSkipsPreviousSessions(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "engine.log")
	if err := os.WriteFile(p, []byte("old-1\nold-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	off := fileSize(p)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("new-1\nnew-2\n")
	_ = f.Close()

	got := string(readFromOffset(p, off))
	if got != "new-1\nnew-2\n" {
		t.Fatalf("readFromOffset = %q", got)
	}
}

func TestResetRemovesVolumesAndRespectsCancel(t *testing.T) {
	dir := t.TempDir()
	volDir := filepath.Join(dir, "volumes")
	cacheDir := filepath.Join(dir, "cache")
	if err := os.MkdirAll(volDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(volDir, "docker.img"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "layer"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Cancel keeps everything intact.
	var out bytes.Buffer
	if err := Reset(dir, ResetOptions{}, strings.NewReader("n\n"), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(volDir); err != nil {
		t.Fatalf("volumes removed on cancel: %v", err)
	}

	// Confirmed default reset removes volumes only, keeping cache.
	out.Reset()
	if err := Reset(dir, ResetOptions{Yes: true}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(volDir); !os.IsNotExist(err) {
		t.Fatalf("volumes should be removed, err=%v", err)
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Fatalf("cache should be preserved without --cache: %v", err)
	}

	// Reset with --cache removes cache too.
	if err := Reset(dir, ResetOptions{Cache: true, Yes: true}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("cache should be removed with --cache, err=%v", err)
	}
}
