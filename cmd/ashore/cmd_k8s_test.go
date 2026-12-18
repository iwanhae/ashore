package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"ashore/internal/config"
)

func TestK8sHelpAndSubcommands(t *testing.T) {
	t.Setenv("ASHORE_STATE_DIR", t.TempDir())

	var out, errOut bytes.Buffer
	code := run([]string{"k8s", "--help"}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("k8s --help code = %d, stderr = %s", code, errOut.String())
	}
	for _, want := range []string{"k8s start", "k8s stop", "k8s status", "k8s load", "k8s use", "k8s kubeconfig", "k8s reset"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("k8s --help missing %q:\n%s", want, out.String())
		}
	}
}

func TestK8sKubeconfigPrintsPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ASHORE_STATE_DIR", dir)

	var out, errOut bytes.Buffer
	code := run([]string{"k8s", "kubeconfig"}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("k8s kubeconfig code = %d, stderr = %s", code, errOut.String())
	}
	want := filepath.Join(dir, config.K8sDirName, config.K8sKubeconfigFile)
	if got := strings.TrimSpace(out.String()); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestK8sStatusWhenStopped(t *testing.T) {
	t.Setenv("ASHORE_STATE_DIR", t.TempDir())

	var out, errOut bytes.Buffer
	code := run([]string{"k8s", "status"}, strings.NewReader(""), &out, &errOut)
	if code != 1 {
		t.Fatalf("k8s status stopped code = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "Status:     stopped") {
		t.Errorf("unexpected output:\n%s", out.String())
	}
}

func TestK8sLoadRequiresImageArg(t *testing.T) {
	t.Setenv("ASHORE_STATE_DIR", t.TempDir())

	var out, errOut bytes.Buffer
	code := run([]string{"k8s", "load"}, strings.NewReader(""), &out, &errOut)
	if code != 2 {
		t.Fatalf("k8s load without args code = %d, want 2", code)
	}
}
