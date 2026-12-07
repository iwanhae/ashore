package supervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ashore/internal/autostart"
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

	// Menu log selection and large multi-chunk streaming.
	menuLogPath := filepath.Join(dir, config.MenuLogFile)
	var large strings.Builder
	for i := 1; i <= 4000; i++ {
		fmt.Fprintf(&large, "menu-line-%04d: %s\n", i, strings.Repeat("x", 30))
	}
	largeStr := large.String()
	if int64(len(largeStr)) < 4*tailChunkSize {
		t.Fatalf("expected multi-chunk test file, got %d bytes", len(largeStr))
	}
	if err := os.WriteFile(menuLogPath, []byte(largeStr), 0o600); err != nil {
		t.Fatal(err)
	}

	buf.Reset()
	if err := Logs(context.Background(), dir, LogOptions{Menu: true, All: true}, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != largeStr {
		t.Fatalf("menu all mismatch: got %d bytes, want %d bytes", buf.Len(), len(largeStr))
	}

	buf.Reset()
	if err := Logs(context.Background(), dir, LogOptions{Menu: true, Tail: 3}, &buf); err != nil {
		t.Fatal(err)
	}
	wantTail := string(lastNLines([]byte(largeStr), 3))
	if buf.String() != wantTail {
		t.Fatalf("menu tail 3 = %q, want %q", buf.String(), wantTail)
	}
}

func TestLogsFollowDoesNotDuplicateOrDrop(t *testing.T) {
	for _, opts := range []LogOptions{
		{Follow: true, Tail: 2},
		{Follow: true, All: true},
	} {
		dir := t.TempDir()
		logPath := filepath.Join(dir, config.LogFile)
		initial := "line1\nline2\nline3\n"
		if err := os.WriteFile(logPath, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		var buf bytes.Buffer
		done := make(chan error, 1)
		go func() {
			done <- Logs(ctx, dir, opts, &buf)
		}()

		// Give Logs a brief moment to read initial snapshot, then append.
		time.Sleep(50 * time.Millisecond)
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		_, _ = f.WriteString("line4\n")
		_ = f.Close()

		time.Sleep(300 * time.Millisecond)
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("Logs(%+v) error: %v", opts, err)
		}

		want := "line2\nline3\nline4\n"
		if opts.All {
			want = "line1\nline2\nline3\nline4\n"
		}
		if buf.String() != want {
			t.Fatalf("Logs(%+v) = %q, want %q", opts, buf.String(), want)
		}
	}
}

func TestRotateLog(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "engine.log")
	backup := p + ".1"

	// Missing file is a no-op.
	if err := rotateLog(p, 100); err != nil {
		t.Fatalf("rotateLog missing file: %v", err)
	}

	// Below threshold: not rotated.
	small := bytes.Repeat([]byte("a"), 99)
	if err := os.WriteFile(p, small, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rotateLog(p, 100); err != nil {
		t.Fatalf("rotateLog below threshold: %v", err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup should not exist below threshold, err=%v", err)
	}
	if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, small) {
		t.Fatalf("original modified below threshold: err=%v len=%d", err, len(got))
	}

	// At exact threshold: rotated to .1.
	exact := bytes.Repeat([]byte("b"), 100)
	if err := os.WriteFile(p, exact, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rotateLog(p, 100); err != nil {
		t.Fatalf("rotateLog at threshold: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("original should be moved at threshold, err=%v", err)
	}
	if got, err := os.ReadFile(backup); err != nil || !bytes.Equal(got, exact) {
		t.Fatalf("backup at threshold mismatch: err=%v len=%d", err, len(got))
	}

	// Above threshold: rotates and overwrites previous .1 backup.
	larger := bytes.Repeat([]byte("c"), 150)
	if err := os.WriteFile(p, larger, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rotateLog(p, 100); err != nil {
		t.Fatalf("rotateLog above threshold: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("original should be moved above threshold, err=%v", err)
	}
	if got, err := os.ReadFile(backup); err != nil || !bytes.Equal(got, larger) {
		t.Fatalf("backup not replaced: err=%v len=%d", err, len(got))
	}
}

func TestTailFileEdgeCases(t *testing.T) {
	dir := t.TempDir()

	cases := []struct {
		name    string
		content string
		ns      []int
	}{
		{name: "empty", content: "", ns: []int{0, 1, 5}},
		{name: "single_no_nl", content: "hello", ns: []int{0, 1, 2}},
		{name: "single_with_nl", content: "hello\n", ns: []int{0, 1, 2}},
		{name: "only_nl", content: "\n", ns: []int{1, 2}},
		{name: "two_nls", content: "\n\n", ns: []int{1, 2, 3}},
		{name: "three_nls", content: "\n\n\n", ns: []int{1, 2, 3, 4}},
		{name: "leading_nl", content: "\na\n", ns: []int{1, 2, 3}},
		{name: "trailing_nl", content: "a\nb\nc\nd\n", ns: []int{0, 1, 2, 3, 4, 5}},
		{name: "no_trailing_nl", content: "a\nb\nc\nd", ns: []int{0, 1, 2, 3, 4, 5}},
		{name: "blank_lines_middle", content: "a\n\n\nb\n", ns: []int{1, 2, 3, 4, 5}},
	}

	chunkSizes := []int64{1, 2, 3, 5, 7, 16, tailChunkSize}

	for _, tc := range cases {
		p := filepath.Join(dir, tc.name+".log")
		raw := []byte(tc.content)
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, n := range tc.ns {
			want := lastNLines(raw, n)
			for _, cs := range chunkSizes {
				got, endOff, err := tailFileChunked(p, n, cs)
				if err != nil {
					t.Fatalf("%s n=%d chunk=%d: %v", tc.name, n, cs, err)
				}
				if endOff != int64(len(raw)) {
					t.Fatalf("%s n=%d chunk=%d: endOff=%d, want %d", tc.name, n, cs, endOff, len(raw))
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("%s n=%d chunk=%d: got %q, want %q", tc.name, n, cs, got, want)
				}
			}
		}
	}
}

func TestTailFileMultiChunkAndLongLines(t *testing.T) {
	dir := t.TempDir()

	// Large multi-chunk file (> 5 chunks of 32 KiB) with small tail.
	var sb strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&sb, "entry-%05d %s\n", i, strings.Repeat("z", 30))
	}
	large := []byte(sb.String())
	if int64(len(large)) < 5*tailChunkSize {
		t.Fatalf("expected > 5 chunks, got %d bytes", len(large))
	}
	largePath := filepath.Join(dir, "large.log")
	if err := os.WriteFile(largePath, large, 0o600); err != nil {
		t.Fatal(err)
	}

	got, endOff, err := tailFile(largePath, 5)
	if err != nil {
		t.Fatal(err)
	}
	if endOff != int64(len(large)) {
		t.Fatalf("large endOff = %d, want %d", endOff, len(large))
	}
	want := lastNLines(large, 5)
	if !bytes.Equal(got, want) {
		t.Fatalf("large tail mismatch:\ngot:  %q\nwant: %q", got, want)
	}

	// Verify endOff aligns cleanly with subsequent appended bytes.
	f, err := os.OpenFile(largePath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("appended-after-tail\n")
	_ = f.Close()
	if extra := string(readFromOffset(largePath, endOff)); extra != "appended-after-tail\n" {
		t.Fatalf("readFromOffset(endOff) = %q, want %q", extra, "appended-after-tail\n")
	}

	// Single very long line spanning > 3 chunks (100 KiB), preceded by a short line.
	longLine := strings.Repeat("L", 100*1024)
	longContent := []byte("prefix-1\nprefix-2\n" + longLine + "\n")
	longPath := filepath.Join(dir, "longline.log")
	if err := os.WriteFile(longPath, longContent, 0o600); err != nil {
		t.Fatal(err)
	}

	got1, end1, err := tailFile(longPath, 1)
	if err != nil {
		t.Fatal(err)
	}
	if end1 != int64(len(longContent)) {
		t.Fatalf("longline endOff = %d, want %d", end1, len(longContent))
	}
	if !bytes.Equal(got1, []byte(longLine+"\n")) {
		t.Fatalf("longline tail 1 len = %d, want %d", len(got1), len(longLine)+1)
	}

	got2, end2, err := tailFile(longPath, 2)
	if err != nil {
		t.Fatal(err)
	}
	if end2 != int64(len(longContent)) {
		t.Fatalf("longline tail 2 endOff = %d, want %d", end2, len(longContent))
	}
	if !bytes.Equal(got2, []byte("prefix-2\n"+longLine+"\n")) {
		t.Fatalf("longline tail 2 mismatch: len=%d", len(got2))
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

func TestReadFromOffsetResetsAfterRotation(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "engine.log")
	if err := os.WriteFile(p, []byte("fresh-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Simulate a startOff captured before rotation, larger than the new file.
	got := string(readFromOffset(p, 1024))
	if got != "fresh-session\n" {
		t.Fatalf("readFromOffset with stale offset = %q, want %q", got, "fresh-session\n")
	}
	// Exact file size offset returns empty.
	if got := string(readFromOffset(p, fileSize(p))); got != "" {
		t.Fatalf("readFromOffset at EOF = %q, want empty", got)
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
	var out, errBuf bytes.Buffer
	if err := Reset(dir, ResetOptions{}, strings.NewReader("n\n"), &out, &errBuf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(volDir); err != nil {
		t.Fatalf("volumes removed on cancel: %v", err)
	}
	if !strings.Contains(out.String(), "Canceled.") {
		t.Fatalf("cancel output = %q, want Canceled.", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr on cancel: %q", errBuf.String())
	}

	// Confirmed default reset removes volumes only, keeping cache.
	out.Reset()
	errBuf.Reset()
	if err := Reset(dir, ResetOptions{Yes: true}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(volDir); !os.IsNotExist(err) {
		t.Fatalf("volumes should be removed, err=%v", err)
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Fatalf("cache should be preserved without --cache: %v", err)
	}
	if !strings.Contains(out.String(), "Ashore is not running\n") {
		t.Fatalf("reset output missing stop message: %q", out.String())
	}
	if !strings.Contains(out.String(), "Reset complete.\n") {
		t.Fatalf("reset output missing completion message: %q", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr on default reset: %q", errBuf.String())
	}

	// Reset with --cache removes cache too.
	out.Reset()
	errBuf.Reset()
	if err := Reset(dir, ResetOptions{Cache: true, Yes: true}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("cache should be removed with --cache, err=%v", err)
	}
	if !strings.Contains(out.String(), "Ashore is not running\n") {
		t.Fatalf("cache reset output missing stop message: %q", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr on cache reset: %q", errBuf.String())
	}
}

func TestResetAllRemovesAutostart(t *testing.T) {
	stubResetHooks := func(t *testing.T, plistPath string, disableErr error) *bool {
		t.Helper()
		origDocker := dockerctxRemove
		origPlist := autostartPlistPath
		origStatus := autostartStatus
		origDisable := autostartDisable
		t.Cleanup(func() {
			dockerctxRemove = origDocker
			autostartPlistPath = origPlist
			autostartStatus = origStatus
			autostartDisable = origDisable
		})

		called := false
		dockerctxRemove = func() error { return nil }
		autostartPlistPath = func() (string, error) { return plistPath, nil }
		autostartStatus = autostart.Status
		autostartDisable = func() error {
			called = true
			if disableErr != nil {
				return disableErr
			}
			return os.Remove(plistPath)
		}
		return &called
	}

	t.Run("removes installed LaunchAgent and lists it in prompt", func(t *testing.T) {
		stateDir := filepath.Join(t.TempDir(), "state")
		if err := os.MkdirAll(stateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(t.TempDir(), autostart.PlistFileName)
		raw, err := autostart.RenderPlist("/usr/local/bin/ashore", stateDir, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plistPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}

		called := stubResetHooks(t, plistPath, nil)
		var out, errBuf bytes.Buffer
		if err := Reset(stateDir, ResetOptions{All: true}, strings.NewReader("y\n"), &out, &errBuf); err != nil {
			t.Fatalf("Reset(--all) returned error: %v", err)
		}
		if !*called {
			t.Fatal("expected autostartDisable to be called")
		}
		if !strings.Contains(out.String(), "LaunchAgent:") || !strings.Contains(out.String(), plistPath) {
			t.Fatalf("expected LaunchAgent in confirmation prompt, got:\n%s", out.String())
		}
		if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
			t.Fatalf("plist should be removed, err=%v", err)
		}
		if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
			t.Fatalf("stateDir should be removed, err=%v", err)
		}
		if errBuf.Len() != 0 {
			t.Fatalf("unexpected stderr: %q", errBuf.String())
		}
	})

	t.Run("warns to stderr when LaunchAgent removal fails", func(t *testing.T) {
		stateDir := filepath.Join(t.TempDir(), "state")
		if err := os.MkdirAll(stateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(t.TempDir(), autostart.PlistFileName)
		raw, err := autostart.RenderPlist("/usr/local/bin/ashore", stateDir, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plistPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}

		called := stubResetHooks(t, plistPath, errors.New("bootout failed"))
		var out, errBuf bytes.Buffer
		if err := Reset(stateDir, ResetOptions{All: true, Yes: true}, strings.NewReader(""), &out, &errBuf); err != nil {
			t.Fatalf("Reset(--all) should succeed on best-effort autostart warning, got: %v", err)
		}
		if !*called {
			t.Fatal("expected autostartDisable to be called")
		}
		if !strings.Contains(errBuf.String(), "warning: could not remove LaunchAgent") {
			t.Fatalf("expected warning on stderr, got: %q", errBuf.String())
		}
		if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
			t.Fatalf("stateDir should still be removed, err=%v", err)
		}
	})

	t.Run("skips autostartDisable when not installed", func(t *testing.T) {
		stateDir := filepath.Join(t.TempDir(), "state")
		if err := os.MkdirAll(stateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(t.TempDir(), "missing.plist")
		called := stubResetHooks(t, plistPath, nil)
		var out, errBuf bytes.Buffer
		if err := Reset(stateDir, ResetOptions{All: true, Yes: true}, strings.NewReader(""), &out, &errBuf); err != nil {
			t.Fatalf("Reset(--all) returned error: %v", err)
		}
		if *called {
			t.Fatal("did not expect autostartDisable to be called when plist is absent")
		}
		if errBuf.Len() != 0 {
			t.Fatalf("unexpected stderr: %q", errBuf.String())
		}
	})
}

func TestStopNotRunningWritesToInjectedStdout(t *testing.T) {
	t.Run("existing empty state dir", func(t *testing.T) {
		dir := t.TempDir()
		var out, errBuf bytes.Buffer
		if err := Stop(dir, StopOptions{Stdout: &out, Stderr: &errBuf}); err != nil {
			t.Fatalf("Stop returned error: %v", err)
		}
		if out.String() != "Ashore is not running\n" {
			t.Fatalf("Stop stdout = %q, want %q", out.String(), "Ashore is not running\n")
		}
		if errBuf.Len() != 0 {
			t.Fatalf("Stop stderr = %q, want empty", errBuf.String())
		}
	})

	t.Run("missing state dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "does-not-exist")
		var out, errBuf bytes.Buffer
		if err := Stop(dir, StopOptions{Stdout: &out, Stderr: &errBuf}); err != nil {
			t.Fatalf("Stop returned error: %v", err)
		}
		if out.String() != "Ashore is not running\n" {
			t.Fatalf("Stop stdout = %q, want %q", out.String(), "Ashore is not running\n")
		}
		if errBuf.Len() != 0 {
			t.Fatalf("Stop stderr = %q, want empty", errBuf.String())
		}
	})
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func waitForOutput(t *testing.T, buf *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if buf.String() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for output %q; got %q", want, buf.String())
}

func TestFollowFileFrom(t *testing.T) {
	t.Run("streams appended bytes", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "engine.log")
		if err := os.WriteFile(p, []byte("old-line\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		startOff := fileSize(p)

		ctx, cancel := context.WithCancel(context.Background())
		var buf syncBuffer
		done := make(chan struct{})
		go func() {
			defer close(done)
			followFileFrom(ctx, p, startOff, &buf)
		}()

		appendLine := func(s string) {
			t.Helper()
			f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString(s); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}

		appendLine("first\n")
		waitForOutput(t, &buf, "first\n")

		appendLine("second\n")
		waitForOutput(t, &buf, "first\nsecond\n")

		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("followFileFrom did not exit after context cancel")
		}
		if buf.String() != "first\nsecond\n" {
			t.Fatalf("got %q, want %q", buf.String(), "first\nsecond\n")
		}
	})

	t.Run("resets offset on truncate and rotation", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "engine.log")
		initial := strings.Repeat("old-log-entry\n", 10)
		if err := os.WriteFile(p, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}
		startOff := fileSize(p)

		ctx, cancel := context.WithCancel(context.Background())
		var buf syncBuffer
		done := make(chan struct{})
		go func() {
			defer close(done)
			followFileFrom(ctx, p, startOff, &buf)
		}()

		// Truncate in place to a smaller file.
		if err := os.WriteFile(p, []byte("after-truncate\n"), 0o600); err != nil {
			cancel()
			t.Fatal(err)
		}
		waitForOutput(t, &buf, "after-truncate\n")

		// Rotate by renaming away and writing a new smaller file.
		if err := os.Rename(p, p+".1"); err != nil {
			cancel()
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("rot\n"), 0o600); err != nil {
			cancel()
			t.Fatal(err)
		}
		waitForOutput(t, &buf, "after-truncate\nrot\n")

		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("followFileFrom did not exit after context cancel")
		}
	})

	t.Run("exits cleanly on context cancel when file missing", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "missing.log")
		ctx, cancel := context.WithCancel(context.Background())
		var buf syncBuffer
		done := make(chan struct{})
		go func() {
			defer close(done)
			followFileFrom(ctx, p, 0, &buf)
		}()

		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("followFileFrom did not exit after context cancel")
		}
		if buf.String() != "" {
			t.Fatalf("got %q, want empty", buf.String())
		}
	})
}
