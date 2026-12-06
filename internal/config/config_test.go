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
