package supervisor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPIDRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := writePID(dir, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	got, err := readPID(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != os.Getpid() {
		t.Fatalf("pid = %d, want %d", got, os.Getpid())
	}
	st, err := os.Stat(filepath.Join(dir, "engine.pid"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", st.Mode().Perm())
	}
}

func TestAlive(t *testing.T) {
	if !alive(os.Getpid()) {
		t.Fatal("this process should be alive")
	}
	if alive(1 << 30) {
		t.Fatal("pid 2^30 should not be alive")
	}
}

func TestEnginePIDDropsStaleFile(t *testing.T) {
	dir := t.TempDir()
	if err := writePID(dir, 1<<30); err != nil {
		t.Fatal(err)
	}
	if _, ok := enginePID(dir); ok {
		t.Fatal("stale pid was treated as a running engine")
	}
	if _, err := os.Stat(filepath.Join(dir, "engine.pid")); !os.IsNotExist(err) {
		t.Fatalf("stale pid file still present: %v", err)
	}
}

func TestCurrentProcessIsNotTheEngine(t *testing.T) {
	if isEngine(os.Getpid()) {
		t.Fatal("the test process matched ashore engine")
	}
}

func TestRemovePIDIfMatch(t *testing.T) {
	dir := t.TempDir()
	path := pidPath(dir)

	// Missing file is a no-op.
	if err := removePIDIfMatch(path, 12345); err != nil {
		t.Fatalf("missing file returned error: %v", err)
	}

	// Differing PID leaves file intact.
	if err := writePID(dir, 22222); err != nil {
		t.Fatal(err)
	}
	if err := removePIDIfMatch(path, 11111); err != nil {
		t.Fatalf("mismatched pid returned error: %v", err)
	}
	got, err := readPID(dir)
	if err != nil {
		t.Fatalf("pid file should still exist after mismatch: %v", err)
	}
	if got != 22222 {
		t.Fatalf("pid = %d, want 22222", got)
	}

	// Matching PID removes file.
	if err := removePIDIfMatch(path, 22222); err != nil {
		t.Fatalf("matching pid returned error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pid file still present after matching removal: %v", err)
	}

	// Non-numeric file content is left intact.
	if err := os.WriteFile(path, []byte("not-a-pid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removePIDIfMatch(path, 22222); err != nil {
		t.Fatalf("invalid content returned error: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("invalid pid file should be left intact: %v", err)
	}
}
