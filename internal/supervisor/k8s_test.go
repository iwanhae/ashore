package supervisor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ashore/internal/config"
)

func TestInspectK8sStatusStopped(t *testing.T) {
	dir := t.TempDir()
	rep, err := InspectK8sStatus(dir)
	if err != nil {
		t.Fatalf("InspectK8sStatus: %v", err)
	}
	if rep.State != "stopped" || rep.APIReady || rep.Healthy() {
		t.Fatalf("unexpected stopped K8sStatus: %+v", rep)
	}
	if rep.Port != config.DefaultK8sPort {
		t.Errorf("Port = %d, want %d", rep.Port, config.DefaultK8sPort)
	}
	if rep.Server != "https://127.0.0.1:6443" {
		t.Errorf("Server = %q, want https://127.0.0.1:6443", rep.Server)
	}

	var buf bytes.Buffer
	if err := PrintK8sStatus(&buf, rep, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Status:     stopped") {
		t.Errorf("human output missing stopped status:\n%s", buf.String())
	}

	buf.Reset()
	if err := PrintK8sStatus(&buf, rep, true); err != nil {
		t.Fatal(err)
	}
	var decoded K8sStatus
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("json decode failed: %v", err)
	}
	if decoded.State != "stopped" || decoded.Port != 6443 {
		t.Errorf("decoded = %+v", decoded)
	}
}

func TestResetK8sLeavesDockerIntact(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	if err := os.MkdirAll(cfg.VolumeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dockerVol := filepath.Join(cfg.VolumeDir, cfg.Volume+".ext4")
	k8sVol := filepath.Join(cfg.VolumeDir, cfg.K8s.Volume+".ext4")
	if err := os.WriteFile(dockerVol, []byte("docker-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k8sVol, []byte("k8s-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config.K8sDir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.K8sKubeconfigPath(dir), []byte("kubeconfig"), 0o600); err != nil {
		t.Fatal(err)
	}

	origRemove := kubectxRemove
	removedCtx := false
	kubectxRemove = func() error {
		removedCtx = true
		return nil
	}
	defer func() { kubectxRemove = origRemove }()

	var out, errOut bytes.Buffer
	if err := ResetK8s(dir, K8sResetOptions{Yes: true}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("ResetK8s: %v", err)
	}
	if !removedCtx {
		t.Errorf("expected kubectx.Remove to be called")
	}
	if _, err := os.Stat(k8sVol); !os.IsNotExist(err) {
		t.Errorf("expected k8s volume to be removed, stat err = %v", err)
	}
	if _, err := os.Stat(config.K8sDir(dir)); !os.IsNotExist(err) {
		t.Errorf("expected k8s dir to be removed, stat err = %v", err)
	}
	if _, err := os.Stat(dockerVol); err != nil {
		t.Errorf("docker volume should remain intact, stat err = %v", err)
	}
}

func TestLogsK8sReadsK8sLogFile(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, config.K8sLogFile)
	if err := os.WriteFile(logPath, []byte("line1\nk3s is up and running\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Logs(t.Context(), dir, LogOptions{K8s: true, Tail: 10}, &out); err != nil {
		t.Fatalf("Logs(--k8s): %v", err)
	}
	if !strings.Contains(out.String(), "k3s is up and running") {
		t.Errorf("unexpected log output: %q", out.String())
	}
}

func TestCheckK8sDisabledIsOK(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	res := checkK8s(dir, cfg, true)
	if len(res) == 0 {
		t.Fatal("expected at least one check result")
	}
	// When disabled and stopped (and no ashore context exists), status should not be fail.
	for _, c := range res {
		if c.Status == "fail" {
			t.Errorf("unexpected fail status when k8s is disabled: %+v", c)
		}
	}
}
