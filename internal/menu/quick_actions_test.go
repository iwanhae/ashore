package menu

import (
	"os"
	"path/filepath"
	"testing"

	"ashore/internal/config"
)

func shortStateDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ashore-menu-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestOpenEngineLogPath(t *testing.T) {
	t.Run("existing engine log returns file path", func(t *testing.T) {
		dir := shortStateDir(t)
		logPath := filepath.Join(dir, config.LogFile)
		if err := os.WriteFile(logPath, []byte("engine started\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		gotPath, revealOnly := openEngineLogPath(dir)
		if gotPath != logPath || revealOnly {
			t.Fatalf("openEngineLogPath(%q) = (%q, %v), want (%q, false)", dir, gotPath, revealOnly, logPath)
		}
	})

	t.Run("missing engine log falls back to revealing stateDir", func(t *testing.T) {
		dir := shortStateDir(t)

		gotPath, revealOnly := openEngineLogPath(dir)
		if gotPath != dir || !revealOnly {
			t.Fatalf("openEngineLogPath(%q) = (%q, %v), want (%q, true)", dir, gotPath, revealOnly, dir)
		}
	})

	t.Run("missing stateDir returns empty", func(t *testing.T) {
		dir := filepath.Join(shortStateDir(t), "does-not-exist")

		gotPath, revealOnly := openEngineLogPath(dir)
		if gotPath != "" || revealOnly {
			t.Fatalf("openEngineLogPath(%q) = (%q, %v), want (\"\", false)", dir, gotPath, revealOnly)
		}
	})

	t.Run("blank stateDir returns empty", func(t *testing.T) {
		gotPath, revealOnly := openEngineLogPath("   ")
		if gotPath != "" || revealOnly {
			t.Fatalf("openEngineLogPath(blank) = (%q, %v), want (\"\", false)", gotPath, revealOnly)
		}
	})
}

func TestEnsureConfigFilePath(t *testing.T) {
	t.Run("creates default config.json on fresh stateDir", func(t *testing.T) {
		dir := filepath.Join(shortStateDir(t), "fresh")

		gotPath, err := ensureConfigFilePath(dir)
		if err != nil {
			t.Fatalf("ensureConfigFilePath(%q) error = %v", dir, err)
		}
		wantPath := config.FilePath(dir)
		if gotPath != wantPath {
			t.Fatalf("ensureConfigFilePath(%q) = %q, want %q", dir, gotPath, wantPath)
		}
		if _, err := os.Stat(wantPath); err != nil {
			t.Fatalf("expected config.json to be created at %q: %v", wantPath, err)
		}
		cfg, err := config.Load(dir)
		if err != nil {
			t.Fatalf("config.Load(%q) error = %v", dir, err)
		}
		if cfg.Socket != filepath.Join(dir, "docker.sock") {
			t.Fatalf("default socket = %q, want %q", cfg.Socket, filepath.Join(dir, "docker.sock"))
		}
	})

	t.Run("preserves existing config.json", func(t *testing.T) {
		dir := shortStateDir(t)
		custom := []byte("{\n  \"image\": \"docker:custom\",\n  \"autoPublish\": false\n}\n")
		cfgPath := config.FilePath(dir)
		if err := os.WriteFile(cfgPath, custom, 0o600); err != nil {
			t.Fatal(err)
		}

		gotPath, err := ensureConfigFilePath(dir)
		if err != nil {
			t.Fatalf("ensureConfigFilePath(%q) error = %v", dir, err)
		}
		if gotPath != cfgPath {
			t.Fatalf("ensureConfigFilePath(%q) = %q, want %q", dir, gotPath, cfgPath)
		}
		gotBytes, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotBytes) != string(custom) {
			t.Fatalf("existing config.json was overwritten:\ngot:  %q\nwant: %q", string(gotBytes), string(custom))
		}
	})

	t.Run("blank stateDir returns error", func(t *testing.T) {
		if _, err := ensureConfigFilePath(""); err == nil {
			t.Fatal("expected error for empty stateDir")
		}
	})
}

func TestStateFolderPath(t *testing.T) {
	if got := stateFolderPath(""); got != "" {
		t.Fatalf("stateFolderPath(\"\") = %q, want \"\"", got)
	}
	if got := stateFolderPath("  "); got != "" {
		t.Fatalf("stateFolderPath(spaces) = %q, want \"\"", got)
	}
	if got := stateFolderPath("/tmp/custom-ashore/"); got != "/tmp/custom-ashore" {
		t.Fatalf("stateFolderPath = %q, want /tmp/custom-ashore", got)
	}
}

func TestDockerHostValue(t *testing.T) {
	t.Run("default socket without config.json", func(t *testing.T) {
		dir := shortStateDir(t)

		got, err := dockerHostValue(dir)
		if err != nil {
			t.Fatalf("dockerHostValue(%q) error = %v", dir, err)
		}
		want := "unix://" + filepath.Join(dir, "docker.sock")
		if got != want {
			t.Fatalf("dockerHostValue(%q) = %q, want %q", dir, got, want)
		}
	})

	t.Run("custom socket from config.json", func(t *testing.T) {
		dir := shortStateDir(t)
		customSock := filepath.Join(dir, "custom.sock")
		raw := []byte(`{"socket": "` + customSock + `"}`)
		if err := os.WriteFile(config.FilePath(dir), raw, 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := dockerHostValue(dir)
		if err != nil {
			t.Fatalf("dockerHostValue(%q) error = %v", dir, err)
		}
		want := "unix://" + customSock
		if got != want {
			t.Fatalf("dockerHostValue(%q) = %q, want %q", dir, got, want)
		}
	})

	t.Run("relative socket resolved under custom ASHORE_STATE_DIR", func(t *testing.T) {
		dir := shortStateDir(t)
		raw := []byte(`{"socket": "run/d.sock"}`)
		if err := os.WriteFile(config.FilePath(dir), raw, 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := dockerHostValue(dir)
		if err != nil {
			t.Fatalf("dockerHostValue(%q) error = %v", dir, err)
		}
		want := "unix://" + filepath.Join(dir, "run", "d.sock")
		if got != want {
			t.Fatalf("dockerHostValue(%q) = %q, want %q", dir, got, want)
		}
	})

	t.Run("invalid config.json returns error", func(t *testing.T) {
		dir := shortStateDir(t)
		if err := os.WriteFile(config.FilePath(dir), []byte("{invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := dockerHostValue(dir); err == nil {
			t.Fatal("expected error for malformed config.json")
		}
	})

	t.Run("blank stateDir returns error", func(t *testing.T) {
		if _, err := dockerHostValue(""); err == nil {
			t.Fatal("expected error for empty stateDir")
		}
	})
}
