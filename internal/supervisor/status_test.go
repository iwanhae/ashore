package supervisor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
)

func shortStateDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ashore-sup-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestInspectStatus(t *testing.T) {
	t.Run("default stopped state", func(t *testing.T) {
		dir := shortStateDir(t)
		rep, err := InspectStatus(dir)
		if err != nil {
			t.Fatalf("InspectStatus: %v", err)
		}
		if rep.State != "stopped" {
			t.Fatalf("State = %q, want stopped", rep.State)
		}
		if rep.APIReady || rep.Healthy() {
			t.Fatalf("expected unhealthy stopped report, got %+v", rep)
		}
		if rep.EnginePID != 0 {
			t.Fatalf("EnginePID = %d, want 0", rep.EnginePID)
		}
		if rep.Socket != filepath.Join(dir, "docker.sock") {
			t.Fatalf("Socket = %q, want %q", rep.Socket, filepath.Join(dir, "docker.sock"))
		}
		if rep.MemoryMB != 0 {
			t.Fatalf("MemoryMB = %d, want 0", rep.MemoryMB)
		}
		if len(rep.Mounts) != 0 {
			t.Fatalf("Mounts = %v, want empty", rep.Mounts)
		}
		if rep.MenuState != "stopped" || !rep.MenuEnabled || rep.MenuPID != 0 {
			t.Fatalf("menu fields = (%q, %v, %d), want (stopped, true, 0)", rep.MenuState, rep.MenuEnabled, rep.MenuPID)
		}
	})

	t.Run("custom memory mounts and disabled menu", func(t *testing.T) {
		dir := shortStateDir(t)
		cfg := config.Default(dir)
		cfg.MemoryMB = 4096
		menuOff := false
		cfg.Menu = &menuOff
		cfg.Mounts = []config.Bind{
			{Host: "/tmp/shared", Guest: "/tmp/shared"},
			{Host: "/tmp/src", Guest: "/work"},
		}
		if err := config.Save(dir, cfg); err != nil {
			t.Fatal(err)
		}

		rep, err := InspectStatus(dir)
		if err != nil {
			t.Fatalf("InspectStatus: %v", err)
		}
		if rep.State != "stopped" || rep.Healthy() {
			t.Fatalf("State = %q, Healthy = %v, want stopped/false", rep.State, rep.Healthy())
		}
		if rep.MemoryMB != 4096 {
			t.Fatalf("MemoryMB = %d, want 4096", rep.MemoryMB)
		}
		if rep.MenuEnabled {
			t.Fatal("MenuEnabled = true, want false")
		}
		if rep.MenuState != "stopped" {
			t.Fatalf("MenuState = %q, want stopped", rep.MenuState)
		}
		if !reflect.DeepEqual(rep.Mounts, cfg.Mounts) {
			t.Fatalf("Mounts = %+v, want %+v", rep.Mounts, cfg.Mounts)
		}
	})

	t.Run("invalid config returns error", func(t *testing.T) {
		dir := shortStateDir(t)
		if err := os.WriteFile(config.FilePath(dir), []byte("{invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := InspectStatus(dir); err == nil {
			t.Fatal("expected error for invalid config, got nil")
		}
	})
}

func TestPrintStatus(t *testing.T) {
	t.Run("stopped default auto memory and menu stopped", func(t *testing.T) {
		rep := StatusReport{
			State:       "stopped",
			Socket:      "/tmp/ashore/docker.sock",
			Context:     dockerctx.Info{DockerAvailable: false},
			MemoryMB:    0,
			MenuState:   "stopped",
			MenuEnabled: true,
		}
		var buf bytes.Buffer
		if err := PrintStatus(&buf, rep, false); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range []string{
			"Status:   stopped\n",
			"API:      stopped (/tmp/ashore/docker.sock)\n",
			"Context:  docker CLI not found\n",
			"Memory:   auto\n",
			"Mounts:   none (run `ashore mount add <dir>`)\n",
			"Menu bar: stopped\n",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("stopped with menu disabled", func(t *testing.T) {
		rep := StatusReport{
			State:       "stopped",
			Socket:      "/tmp/ashore/docker.sock",
			Context:     dockerctx.Info{DockerAvailable: true, ActiveContext: "default"},
			MemoryMB:    0,
			MenuState:   "stopped",
			MenuEnabled: false,
		}
		var buf bytes.Buffer
		if err := PrintStatus(&buf, rep, false); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range []string{
			"Context:  default (run `ashore use` to switch to ashore)\n",
			"Menu bar: disabled\n",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("running with fixed memory mounts and docker host warning", func(t *testing.T) {
		sock := "/tmp/ashore/docker.sock"
		rep := StatusReport{
			State:     "running",
			EnginePID: 4321,
			APIReady:  true,
			Socket:    sock,
			Context: dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      config.DockerHost(sock),
				DockerHostEnv:   "unix:///tmp/other.sock",
			},
			MemoryMB: 4096,
			Mounts: []config.Bind{
				{Host: "/Users/alice/work", Guest: "/Users/alice/work"},
				{Host: "/Users/alice/data", Guest: "/data"},
			},
			MenuState:   "running",
			MenuPID:     5432,
			MenuEnabled: true,
		}
		if !rep.Healthy() {
			t.Fatal("expected Healthy() == true")
		}
		var buf bytes.Buffer
		if err := PrintStatus(&buf, rep, false); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range []string{
			"Status:   running (pid 4321)\n",
			"API:      ready (unix:///tmp/ashore/docker.sock)\n",
			"Context:  ashore (active)\n",
			"Warning:  DOCKER_HOST=unix:///tmp/other.sock overrides context (run `unset DOCKER_HOST`)\n",
			"Memory:   4096 MB\n",
			"Mounts:   /Users/alice/work\n",
			"          /Users/alice/data -> /data\n",
			"Menu bar: running (pid 5432)\n",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("starting state and context edge cases", func(t *testing.T) {
		rep := StatusReport{
			State:     "starting",
			EnginePID: 999,
			APIReady:  false,
			Socket:    "/tmp/ashore/docker.sock",
			Context: dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      "unix:///old/docker.sock",
			},
			MenuState:   "stopped",
			MenuEnabled: true,
		}
		if rep.Healthy() {
			t.Fatal("starting report should not be healthy")
		}
		var buf bytes.Buffer
		if err := PrintStatus(&buf, rep, false); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, want := range []string{
			"Status:   starting (pid 999)\n",
			"API:      not ready (/tmp/ashore/docker.sock)\n",
			"Context:  ashore (endpoint mismatch: unix:///old/docker.sock; run `ashore use`)\n",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output missing %q:\n%s", want, out)
			}
		}

		// No active context configured.
		rep.Context = dockerctx.Info{DockerAvailable: true}
		buf.Reset()
		if err := PrintStatus(&buf, rep, false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), "Context:  not configured (run `ashore use`)\n") {
			t.Fatalf("unexpected context line:\n%s", buf.String())
		}
	})

	t.Run("json output round-trips", func(t *testing.T) {
		rep := StatusReport{
			State:     "stopped",
			APIReady:  false,
			Socket:    "/tmp/ashore/docker.sock",
			Context:   dockerctx.Info{DockerAvailable: true, ActiveContext: "default"},
			MemoryMB:  2048,
			Mounts:    []config.Bind{{Host: "/tmp/a", Guest: "/work"}},
			MenuState: "stopped",
		}
		var buf bytes.Buffer
		if err := PrintStatus(&buf, rep, true); err != nil {
			t.Fatal(err)
		}
		var decoded StatusReport
		if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
			t.Fatalf("invalid JSON %q: %v", buf.String(), err)
		}
		if !reflect.DeepEqual(decoded, rep) {
			t.Fatalf("decoded JSON = %+v, want %+v", decoded, rep)
		}
	})
}
