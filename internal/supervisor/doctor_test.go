package supervisor

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ashore/internal/autostart"
	"ashore/internal/config"
	"ashore/internal/k8s"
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

func TestCheckK8sNet(t *testing.T) {
	orig := k8sNetInspect
	t.Cleanup(func() { k8sNetInspect = orig })

	k8sNetInspect = func() k8s.NetStatus { return k8s.NetStatus{} }
	res := checkK8sNet()
	if res.Status != "fail" || !strings.Contains(res.Fix, "ashore k8s net enable") {
		t.Fatalf("disabled: got %+v", res)
	}

	k8sNetInspect = func() k8s.NetStatus { return k8s.NetStatus{ResolverOK: true} }
	res = checkK8sNet()
	if res.Status != "fail" || !strings.Contains(res.Detail, "incomplete") {
		t.Fatalf("incomplete: got %+v", res)
	}

	k8sNetInspect = func() k8s.NetStatus { return k8s.NetStatus{Enabled: true, ResolverOK: true, LoopbackOK: true, PFOK: true} }
	res = checkK8sNet()
	if res.Status != "ok" {
		t.Fatalf("enabled: got %+v", res)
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

func TestCheckAutostartAt(t *testing.T) {
	tmp := t.TempDir()
	plistPath := filepath.Join(tmp, autostart.PlistFileName)
	binA := filepath.Join(tmp, "ashore-a")
	binB := filepath.Join(tmp, "ashore-b")
	for _, p := range []string{binA, binB} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("not installed is omitted", func(t *testing.T) {
		if res, ok := checkAutostartAt(plistPath, binA); ok {
			t.Fatalf("checkAutostartAt(missing) = (%+v, true), want omitted", res)
		}
	})

	t.Run("enabled and matching is ok", func(t *testing.T) {
		raw, err := autostart.RenderPlist(binA, tmp, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plistPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		res, ok := checkAutostartAt(plistPath, binA)
		if !ok || res.Name != "autostart" || res.Status != "ok" || res.Fix != "" {
			t.Fatalf("checkAutostartAt(matching) = (%+v, %v), want ok", res, ok)
		}
	})

	t.Run("enabled with mismatched binary warns", func(t *testing.T) {
		res, ok := checkAutostartAt(plistPath, binB)
		if !ok || res.Name != "autostart" || res.Status != "warn" {
			t.Fatalf("checkAutostartAt(mismatched) = (%+v, %v), want warn", res, ok)
		}
		if res.Fix != "run `ashore autostart enable`" {
			t.Fatalf("Fix = %q, want %q", res.Fix, "run `ashore autostart enable`")
		}
	})

	t.Run("enabled with missing binary warns", func(t *testing.T) {
		missingBin := filepath.Join(tmp, "missing-ashore")
		raw, err := autostart.RenderPlist(missingBin, tmp, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plistPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		res, ok := checkAutostartAt(plistPath, binA)
		if !ok || res.Name != "autostart" || res.Status != "warn" {
			t.Fatalf("checkAutostartAt(missing bin) = (%+v, %v), want warn", res, ok)
		}
		if res.Fix != "run `ashore autostart enable`" {
			t.Fatalf("Fix = %q, want %q", res.Fix, "run `ashore autostart enable`")
		}
	})

	t.Run("malformed plist warns", func(t *testing.T) {
		if err := os.WriteFile(plistPath, []byte("<bad"), 0o644); err != nil {
			t.Fatal(err)
		}
		res, ok := checkAutostartAt(plistPath, binA)
		if !ok || res.Name != "autostart" || res.Status != "warn" {
			t.Fatalf("checkAutostartAt(malformed) = (%+v, %v), want warn", res, ok)
		}
		if res.Fix != "run `ashore autostart enable`" {
			t.Fatalf("Fix = %q, want %q", res.Fix, "run `ashore autostart enable`")
		}
	})
}
