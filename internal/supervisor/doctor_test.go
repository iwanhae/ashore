package supervisor

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"ashore/internal/config"
)

func TestCheckConfig(t *testing.T) {
	t.Run("valid default config", func(t *testing.T) {
		dir := shortStateDir(t)
		res := checkConfig(dir)
		if res.Name != "config" || res.Status != "ok" {
			t.Fatalf("checkConfig = %+v, want ok", res)
		}
		if !strings.Contains(res.Detail, config.FilePath(dir)) || !strings.Contains(res.Detail, "/103 bytes") {
			t.Fatalf("unexpected detail: %q", res.Detail)
		}
		if res.Fix != "" {
			t.Fatalf("unexpected fix: %q", res.Fix)
		}
	})

	t.Run("invalid JSON config", func(t *testing.T) {
		dir := shortStateDir(t)
		if err := os.WriteFile(config.FilePath(dir), []byte("{bad json"), 0o600); err != nil {
			t.Fatal(err)
		}
		res := checkConfig(dir)
		if res.Name != "config" || res.Status != "fail" {
			t.Fatalf("checkConfig = %+v, want fail", res)
		}
		if !strings.Contains(res.Fix, "ashore config edit") {
			t.Fatalf("fix = %q, want ashore config edit hint", res.Fix)
		}
	})

	t.Run("invalid config value", func(t *testing.T) {
		dir := shortStateDir(t)
		if err := os.WriteFile(config.FilePath(dir), []byte(`{"memoryMB": -5}`), 0o600); err != nil {
			t.Fatal(err)
		}
		res := checkConfig(dir)
		if res.Name != "config" || res.Status != "fail" {
			t.Fatalf("checkConfig = %+v, want fail", res)
		}
		if !strings.Contains(res.Detail, "memoryMB") {
			t.Fatalf("detail = %q, want memoryMB validation error", res.Detail)
		}
	})
}

func TestCheckEngineStopped(t *testing.T) {
	dir := shortStateDir(t)
	cfg := config.Default(dir)
	res := checkEngine(dir, cfg, true)
	if res.Name != "engine" || res.Status != "warn" {
		t.Fatalf("checkEngine = %+v, want warn", res)
	}
	if res.Detail != "stopped" {
		t.Fatalf("Detail = %q, want stopped", res.Detail)
	}
	if res.Fix != "run `ashore start`" {
		t.Fatalf("Fix = %q, want %q", res.Fix, "run `ashore start`")
	}
}

func TestDoctor(t *testing.T) {
	t.Run("valid config and stopped engine", func(t *testing.T) {
		dir := shortStateDir(t)
		var buf bytes.Buffer
		_ = Doctor(dir, &buf)
		out := buf.String()
		for _, want := range []string{
			"platform",
			"entitlements",
			"[ok  ] config",
			"[warn] engine         stopped\n",
			"fix: run `ashore start`\n",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("Doctor output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("invalid config fails doctor", func(t *testing.T) {
		dir := shortStateDir(t)
		if err := os.WriteFile(config.FilePath(dir), []byte("{corrupt"), 0o600); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if ok := Doctor(dir, &buf); ok {
			t.Fatalf("Doctor returned true for invalid config:\n%s", buf.String())
		}
		out := buf.String()
		for _, want := range []string{
			"[fail] config",
			"fix: run `ashore config edit`",
			"[warn] engine         stopped\n",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("Doctor output missing %q:\n%s", want, out)
			}
		}
	})
}
