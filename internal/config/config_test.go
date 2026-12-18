package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ashore-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	dir := shortDir(t)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Image != DefaultImage || cfg.Volume != DefaultVolume || !cfg.AutoPublish {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.Socket != filepath.Join(dir, "docker.sock") {
		t.Fatalf("socket = %s", cfg.Socket)
	}
	if cfg.VolumeDir != filepath.Join(dir, "volumes") || cfg.CacheDir != filepath.Join(dir, "cache") {
		t.Fatalf("dirs = %s %s", cfg.VolumeDir, cfg.CacheDir)
	}
}

func TestLoadKeepsAutoPublishFalseAndFillsBlanks(t *testing.T) {
	dir := shortDir(t)
	raw := []byte("{\n  \"autoPublish\": false,\n  \"volume\": \"engine\"\n}\n")
	if err := os.WriteFile(filepath.Join(dir, FileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoPublish {
		t.Fatal("autoPublish was turned back on")
	}
	if cfg.Volume != "engine" || cfg.Image != DefaultImage {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadExpandsHomeMount(t *testing.T) {
	dir := shortDir(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"mounts":[{"host":"~/src"}]}`)
	if err := os.WriteFile(filepath.Join(dir, FileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "src")
	if len(cfg.Mounts) != 1 || cfg.Mounts[0].Host != want || cfg.Mounts[0].Guest != want {
		t.Fatalf("mounts = %+v, want host and guest %s", cfg.Mounts, want)
	}
}

func TestLoadRejectsBadVolumeName(t *testing.T) {
	dir := shortDir(t)
	raw := []byte(`{"volume":"../x"}`)
	if err := os.WriteFile(filepath.Join(dir, FileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("expected an error for volume name ../x")
	}
}

func TestDockerHost(t *testing.T) {
	got := DockerHost("/Users/me/.ashore/docker.sock")
	if got != "unix:///Users/me/.ashore/docker.sock" {
		t.Fatal(got)
	}
}

func TestSaveIfMissingWritesOnce(t *testing.T) {
	dir := shortDir(t)
	cfg := Default(dir)
	if err := SaveIfMissing(dir, cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Image = "other"
	if err := SaveIfMissing(dir, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Image != DefaultImage {
		t.Fatalf("image = %s, file was overwritten", got.Image)
	}
	st, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", st.Mode().Perm())
	}
	text, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), DefaultImage) {
		t.Fatalf("file = %s", text)
	}
}

func TestParseMemoryMB(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"auto", 0},
		{"0", 0},
		{"2048", 2048},
		{"512m", 512},
		{"512MB", 512},
		{"4g", 4096},
		{"4GB", 4096},
		{"1.5g", 1536},
	}
	for _, tc := range cases {
		got, err := ParseMemoryMB(tc.in)
		if err != nil {
			t.Fatalf("ParseMemoryMB(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseMemoryMB(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"-1", "abc", "4tb"} {
		if _, err := ParseMemoryMB(bad); err == nil {
			t.Fatalf("ParseMemoryMB(%q) succeeded, want error", bad)
		}
	}
}

func TestMountHelpers(t *testing.T) {
	dir := shortDir(t)
	cfg := Default(dir)

	b, err := ParseBind("/tmp/src:/work")
	if err != nil {
		t.Fatal(err)
	}
	if b.Host != "/tmp/src" || b.Guest != "/work" {
		t.Fatalf("bind = %+v", b)
	}
	if !AddMount(&cfg, b) {
		t.Fatal("first AddMount returned false")
	}
	if AddMount(&cfg, b) {
		t.Fatal("duplicate AddMount returned true")
	}
	updated, err := ParseBind("/tmp/src:/code")
	if err != nil {
		t.Fatal(err)
	}
	if !AddMount(&cfg, updated) || len(cfg.Mounts) != 1 || cfg.Mounts[0].Guest != "/code" {
		t.Fatalf("mounts after update = %+v", cfg.Mounts)
	}
	removed, ok := RemoveMount(&cfg, "/code")
	if !ok || removed.Host != "/tmp/src" || len(cfg.Mounts) != 0 {
		t.Fatalf("remove = %+v %v mounts=%+v", removed, ok, cfg.Mounts)
	}
}

func TestSetKeyAndSave(t *testing.T) {
	dir := shortDir(t)
	cfg := Default(dir)
	if !cfg.MenuEnabled() {
		t.Fatal("menu should default to enabled")
	}
	if err := SetKey(dir, &cfg, "memory", "4g"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(dir, &cfg, "menu", "false"); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MemoryMB != 4096 || loaded.MenuEnabled() {
		t.Fatalf("loaded = %+v", loaded)
	}
	if err := SetKey(dir, &cfg, "unknown", "1"); err == nil {
		t.Fatal("expected error for unknown key")
	}
}

func TestSaveAtomic(t *testing.T) {
	dir := shortDir(t)
	cfg := Default(dir)
	cfg.MemoryMB = 2048

	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	// Overwrite with updated config to exercise atomic replace.
	cfg.MemoryMB = 4096
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(FilePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", st.Mode().Perm())
	}

	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MemoryMB != 4096 {
		t.Fatalf("MemoryMB = %d, want 4096", loaded.MemoryMB)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".config-") || strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file in stateDir: %s", e.Name())
		}
	}
}

func TestRejectDuplicateGuestMount(t *testing.T) {
	t.Run("Load rejects duplicate guest paths", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			raw  string
		}{
			{
				name: "identical explicit guest",
				raw:  `{"mounts":[{"host":"/tmp/a","guest":"/work"},{"host":"/tmp/b","guest":"/work"}]}`,
			},
			{
				name: "uncleaned duplicate guest",
				raw:  `{"mounts":[{"host":"/tmp/a","guest":"/work/"},{"host":"/tmp/b","guest":"/work"}]}`,
			},
			{
				name: "implicit guest conflicts with explicit guest",
				raw:  `{"mounts":[{"host":"/work"},{"host":"/tmp/b","guest":"/work"}]}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := shortDir(t)
				if err := os.WriteFile(FilePath(dir), []byte(tc.raw), 0o600); err != nil {
					t.Fatal(err)
				}
				_, err := Load(dir)
				if err == nil {
					t.Fatalf("Load succeeded for %s, want duplicate guest error", tc.name)
				}
				if !strings.Contains(err.Error(), "duplicate guest mount path") {
					t.Fatalf("unexpected error: %v", err)
				}
			})
		}
	})

	t.Run("AddMount and Save reject duplicate guest without corrupting config", func(t *testing.T) {
		dir := shortDir(t)
		cfg := Default(dir)
		b1, err := ParseBind("/tmp/a:/work")
		if err != nil {
			t.Fatal(err)
		}
		if !AddMount(&cfg, b1) {
			t.Fatal("expected first AddMount to return true")
		}
		if err := Save(dir, cfg); err != nil {
			t.Fatal(err)
		}

		b2, err := ParseBind("/tmp/b:/work")
		if err != nil {
			t.Fatal(err)
		}
		if !AddMount(&cfg, b2) {
			t.Fatal("expected second AddMount with different host to return true")
		}
		err = Save(dir, cfg)
		if err == nil {
			t.Fatal("Save succeeded with duplicate guest mount path, want error")
		}
		if !strings.Contains(err.Error(), "duplicate guest mount path") {
			t.Fatalf("unexpected error: %v", err)
		}

		// Existing config.json on disk must remain valid and unchanged.
		loaded, err := Load(dir)
		if err != nil {
			t.Fatalf("Load after rejected Save failed: %v", err)
		}
		if len(loaded.Mounts) != 1 || loaded.Mounts[0] != b1 {
			t.Fatalf("mounts on disk = %+v, want [%+v]", loaded.Mounts, b1)
		}
	})
}

func TestK8sConfigDefaultsAndSetKey(t *testing.T) {
	dir := shortDir(t)
	cfg := Default(dir)
	if cfg.K8s.Enabled {
		t.Fatal("K8s.Enabled should default to false")
	}
	if cfg.K8s.Image != DefaultK8sImage || cfg.K8s.Volume != DefaultK8sVolume || cfg.K8s.Port != DefaultK8sPort {
		t.Fatalf("unexpected K8s defaults: %+v", cfg.K8s)
	}
	if !cfg.K8s.AutoPublishEnabled() {
		t.Fatal("K8s.AutoPublishEnabled should default to true")
	}

	if err := SetKey(dir, &cfg, "k8s", "true"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(dir, &cfg, "k8s.port", "7443"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(dir, &cfg, "k8s.memory", "6g"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(dir, &cfg, "k8s.auto-publish", "false"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(dir, &cfg, "k8s.image", "rancher/k3s:v1.37.4-k3s1"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(dir, &cfg, "k8s.volume", "my-k3s"); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.K8s.Enabled || loaded.K8s.Port != 7443 || loaded.K8s.MemoryMB != 6144 || loaded.K8s.AutoPublishEnabled() || loaded.K8s.Volume != "my-k3s" {
		t.Fatalf("loaded.K8s = %+v", loaded.K8s)
	}

	if err := SetKey(dir, &cfg, "k8s.port", "70000"); err == nil {
		t.Fatal("expected error for out-of-range k8s.port")
	}
	if err := SetKey(dir, &cfg, "k8s.volume", cfg.Volume); err == nil {
		t.Fatal("expected error when k8s.volume collides with docker volume")
	}
}
