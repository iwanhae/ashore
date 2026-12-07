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

func TestMatchesCommand(t *testing.T) {
	tests := []struct {
		name   string
		cmd    string
		subcmd string
		want   bool
	}{
		{
			name:   "normal engine path",
			cmd:    "/usr/local/bin/ashore __engine\n",
			subcmd: EngineCommand,
			want:   true,
		},
		{
			name:   "normal menu path",
			cmd:    "/usr/local/bin/ashore __menu\n",
			subcmd: MenuCommand,
			want:   true,
		},
		{
			name:   "binary path with spaces",
			cmd:    "/Users/me/My Apps/ashore __engine\n",
			subcmd: EngineCommand,
			want:   true,
		},
		{
			name:   "renamed binary",
			cmd:    "/tmp/ashore-dev __engine",
			subcmd: EngineCommand,
			want:   true,
		},
		{
			name:   "false positive editor path",
			cmd:    "vim /Users/wan/git/ashore/internal/engine/engine.go\n",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "legacy engine marker rejected",
			cmd:    "/usr/local/bin/ashore engine\n",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "legacy menu marker rejected",
			cmd:    "/usr/local/bin/ashore menu\n",
			subcmd: MenuCommand,
			want:   false,
		},
		{
			name:   "wrong subcommand start",
			cmd:    "/usr/local/bin/ashore start\n",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "menu does not match engine",
			cmd:    "/usr/local/bin/ashore __menu\n",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "bare subcommand",
			cmd:    "__engine",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "bare subcommand with whitespace",
			cmd:    "   __engine   \n",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "no whitespace before subcommand",
			cmd:    "/usr/local/bin/ashore__engine",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "trailing extra arguments",
			cmd:    "/usr/local/bin/ashore __engine --verbose",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "empty command",
			cmd:    "",
			subcmd: EngineCommand,
			want:   false,
		},
		{
			name:   "empty subcommand",
			cmd:    "/usr/local/bin/ashore __engine",
			subcmd: "",
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesCommand(tc.cmd, tc.subcmd); got != tc.want {
				t.Fatalf("matchesCommand(%q, %q) = %v, want %v", tc.cmd, tc.subcmd, got, tc.want)
			}
		})
	}
}
