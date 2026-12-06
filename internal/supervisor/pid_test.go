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
