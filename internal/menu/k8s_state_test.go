package menu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ashore/internal/config"
	"ashore/internal/kubectx"
	"ashore/internal/supervisor"
)

func decodeK8sJSON(t *testing.T, payload string) k8sStatus {
	t.Helper()
	var got k8sStatus
	if err := json.Unmarshal([]byte(payload), &got); err != nil {
		t.Fatalf("json.Unmarshal(%q): %v", payload, err)
	}
	return got
}

func TestK8sTrackerRefreshStates(t *testing.T) {
	dir := shortStateDir(t)
	server := config.K8sAPIServerURL(config.DefaultK8sPort)

	tests := []struct {
		name string
		ks   supervisor.K8sStatus
		want k8sStatus
	}{
		{
			name: "stopped with kubectl unavailable",
			ks: supervisor.K8sStatus{
				State:  "stopped",
				Server: server,
				Context: kubectx.Info{
					KubectlAvailable: false,
				},
			},
			want: k8sStatus{
				State:            "stopped",
				Server:           server,
				KubectlAvailable: false,
				ContextIsAshore:  false,
			},
		},
		{
			name: "starting with different context",
			ks: supervisor.K8sStatus{
				State:  "starting",
				Server: server,
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    "minikube",
					AshoreExists:     true,
					AshoreServer:     server,
				},
			},
			want: k8sStatus{
				State:            "starting",
				Server:           server,
				KubectlAvailable: true,
				ContextIsAshore:  false,
				ActiveContext:    "minikube",
			},
		},
		{
			name: "running with ashore active",
			ks: supervisor.K8sStatus{
				State:    "running",
				APIReady: true,
				Server:   server,
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    kubectx.ContextName,
					AshoreExists:     true,
					AshoreServer:     server,
				},
			},
			want: k8sStatus{
				State:            "running",
				Server:           server,
				KubectlAvailable: true,
				ContextIsAshore:  true,
				ActiveContext:    kubectx.ContextName,
			},
		},
		{
			name: "running with ashore active and KUBECONFIG override",
			ks: supervisor.K8sStatus{
				State:    "running",
				APIReady: true,
				Server:   server,
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    kubectx.ContextName,
					AshoreExists:     true,
					AshoreServer:     server,
					KubeconfigEnv:    "/tmp/custom.kubeconfig",
				},
			},
			want: k8sStatus{
				State:            "running",
				Server:           server,
				KubectlAvailable: true,
				ContextIsAshore:  true,
				ActiveContext:    kubectx.ContextName,
				KubeconfigEnv:    "/tmp/custom.kubeconfig",
			},
		},
		{
			name: "running with server mismatch on ashore context",
			ks: supervisor.K8sStatus{
				State:    "running",
				APIReady: true,
				Server:   server,
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    kubectx.ContextName,
					AshoreExists:     true,
					AshoreServer:     "https://127.0.0.1:7443",
				},
			},
			want: k8sStatus{
				State:            "running",
				Server:           server,
				KubectlAvailable: true,
				ContextIsAshore:  false,
				ActiveContext:    kubectx.ContextName,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var published []string
			tr := &k8sTracker{
				inspect: func(string) (supervisor.K8sStatus, error) { return tc.ks, nil },
				publish: func(payload string) {
					published = append(published, payload)
				},
			}

			if _, ok := tr.Status(); ok {
				t.Fatal("expected hasStatus=false before initial refresh")
			}

			got := tr.Refresh(dir)
			if got != tc.want {
				t.Fatalf("Refresh() = %+v, want %+v", got, tc.want)
			}
			cached, ok := tr.Status()
			if !ok || cached != tc.want {
				t.Fatalf("Status() = (%+v, %v), want (%+v, true)", cached, ok, tc.want)
			}
			if len(published) != 1 {
				t.Fatalf("published %d payloads, want 1", len(published))
			}
			if decoded := decodeK8sJSON(t, published[0]); decoded != tc.want {
				t.Fatalf("published JSON = %+v, want %+v", decoded, tc.want)
			}

			// Repeating Refresh with unchanged state should not re-publish.
			tr.Refresh(dir)
			if len(published) != 1 {
				t.Fatalf("unchanged Refresh published again: %d payloads", len(published))
			}
		})
	}
}

func TestK8sTrackerRefreshInspectErrorFallsBackToStopped(t *testing.T) {
	dir := shortStateDir(t)
	var published []string
	tr := &k8sTracker{
		inspect: func(string) (supervisor.K8sStatus, error) {
			return supervisor.K8sStatus{}, errors.New("boom")
		},
		publish: func(payload string) {
			published = append(published, payload)
		},
	}
	got := tr.Refresh(dir)
	if got.State != "stopped" {
		t.Fatalf("Refresh() on inspect error = %+v, want state=stopped", got)
	}
	if len(published) != 1 {
		t.Fatalf("published %d payloads, want 1", len(published))
	}
}

func TestK8sTrackerRefreshAsyncCoalesces(t *testing.T) {
	dir := shortStateDir(t)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan string, 2)

	var (
		mu    sync.Mutex
		calls int
	)

	tr := &k8sTracker{
		inspect: func(string) (supervisor.K8sStatus, error) {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n == 1 {
				close(started)
				<-release
			}
			return supervisor.K8sStatus{
				State:  "running",
				Server: config.K8sAPIServerURL(config.DefaultK8sPort),
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    "default",
				},
			}, nil
		},
		publish: func(payload string) {
			done <- payload
		},
	}

	tr.RefreshAsync(dir)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first RefreshAsync to start")
	}

	// Second call while the first is in flight must be coalesced.
	tr.RefreshAsync(dir)
	close(release)

	select {
	case payload := <-done:
		got := decodeK8sJSON(t, payload)
		if got.State != "running" || !got.KubectlAvailable || got.ActiveContext != "default" {
			t.Fatalf("RefreshAsync published %+v, want running/default", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RefreshAsync to publish")
	}

	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("inspect called %d times, want 1 (coalesced)", gotCalls)
	}
}

func TestK8sTrackerStartStopRestartPublish(t *testing.T) {
	dir := shortStateDir(t)
	server := config.K8sAPIServerURL(config.DefaultK8sPort)

	var (
		mu       sync.Mutex
		state    = "stopped"
		restarts int
	)
	published := make(chan k8sStatus, 8)

	tr := &k8sTracker{
		startTimeout: 5 * time.Second,
		inspect: func(string) (supervisor.K8sStatus, error) {
			mu.Lock()
			s := state
			mu.Unlock()
			return supervisor.K8sStatus{
				State:  s,
				Server: server,
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    kubectx.ContextName,
					AshoreExists:     true,
					AshoreServer:     server,
				},
			}, nil
		},
		ensureK8s: func(ctx context.Context, gotDir string) error {
			if gotDir != dir {
				t.Errorf("ensureK8s dir = %q, want %q", gotDir, dir)
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Error("ensureK8s context has no deadline")
			}
			mu.Lock()
			state = "running"
			mu.Unlock()
			return nil
		},
		stopK8s: func(gotDir string, force bool) (bool, bool, error) {
			if gotDir != dir || force {
				t.Errorf("stopK8s(%q, %v), want (%q, false)", gotDir, force, dir)
			}
			mu.Lock()
			state = "stopped"
			mu.Unlock()
			return true, false, nil
		},
		restartK8s: func(ctx context.Context, gotDir string) error {
			if gotDir != dir {
				t.Errorf("restartK8s dir = %q, want %q", gotDir, dir)
			}
			mu.Lock()
			restarts++
			state = "running"
			mu.Unlock()
			return nil
		},
		publish: func(payload string) {
			published <- decodeK8sJSON(t, payload)
		},
	}

	waitStatus := func(wantState string) {
		t.Helper()
		select {
		case got := <-published:
			if got.State != wantState {
				t.Fatalf("published state = %q, want %q", got.State, wantState)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for published state %q", wantState)
		}
	}

	tr.Start(dir)
	waitStatus("running")

	tr.Restart(dir)
	waitStatus("running")
	mu.Lock()
	gotRestarts := restarts
	mu.Unlock()
	if gotRestarts != 1 {
		t.Fatalf("restarts = %d, want 1", gotRestarts)
	}

	tr.Stop(dir)
	waitStatus("stopped")
}

func TestK8sTrackerActionErrorsLogAndPublish(t *testing.T) {
	dir := shortStateDir(t)
	var (
		mu   sync.Mutex
		logs []string
	)
	published := make(chan k8sStatus, 4)

	tr := &k8sTracker{
		inspect: func(string) (supervisor.K8sStatus, error) {
			return supervisor.K8sStatus{State: "stopped"}, nil
		},
		ensureK8s: func(context.Context, string) error {
			return errors.New("start failed")
		},
		stopK8s: func(string, bool) (bool, bool, error) {
			return false, false, errors.New("stop failed")
		},
		restartK8s: func(context.Context, string) error {
			return errors.New("restart failed")
		},
		publish: func(payload string) {
			published <- decodeK8sJSON(t, payload)
		},
		logf: func(format string, args ...any) {
			mu.Lock()
			logs = append(logs, fmt.Sprintf(format, args...))
			mu.Unlock()
		},
	}

	tr.Start(dir)
	<-published
	tr.Stop(dir)
	<-published
	tr.Restart(dir)
	<-published

	mu.Lock()
	joined := strings.Join(logs, "")
	mu.Unlock()
	for _, want := range []string{"start failed", "stop failed", "restart failed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("logs %q missing %q", joined, want)
		}
	}
}

func TestK8sTrackerUseAshoreUpdatesStateAndPublishes(t *testing.T) {
	dir := shortStateDir(t)
	server := config.K8sAPIServerURL(config.DefaultK8sPort)

	var (
		mu        sync.Mutex
		activeCtx = "default"
		published []string
		gotDir    string
	)

	tr := &k8sTracker{
		inspect: func(string) (supervisor.K8sStatus, error) {
			mu.Lock()
			ctxName := activeCtx
			mu.Unlock()
			return supervisor.K8sStatus{
				State:  "running",
				Server: server,
				Context: kubectx.Info{
					KubectlAvailable: true,
					ActiveContext:    ctxName,
					AshoreExists:     true,
					AshoreServer:     server,
				},
			}, nil
		},
		useContext: func(d string) error {
			mu.Lock()
			gotDir = d
			activeCtx = kubectx.ContextName
			mu.Unlock()
			return nil
		},
		publish: func(payload string) {
			mu.Lock()
			published = append(published, payload)
			mu.Unlock()
		},
	}

	initial := tr.Refresh(dir)
	if initial.ContextIsAshore || initial.ActiveContext != "default" {
		t.Fatalf("initial Refresh() = %+v, want active=default contextIsAshore=false", initial)
	}

	if err := tr.UseAshore(dir); err != nil {
		t.Fatalf("UseAshore() error = %v", err)
	}
	if gotDir != dir {
		t.Fatalf("useContext called with dir %q, want %q", gotDir, dir)
	}
	cached, ok := tr.Status()
	if !ok || !cached.ContextIsAshore || cached.ActiveContext != kubectx.ContextName {
		t.Fatalf("Status() after UseAshore = (%+v, %v), want ContextIsAshore=true", cached, ok)
	}
	if len(published) != 2 {
		t.Fatalf("published %d payloads, want 2", len(published))
	}
	if decoded := decodeK8sJSON(t, published[1]); !decoded.ContextIsAshore {
		t.Fatalf("published UseAshore JSON = %+v, want ContextIsAshore=true", decoded)
	}
}

func TestK8sTrackerUseAshoreErrors(t *testing.T) {
	t.Run("empty state dir", func(t *testing.T) {
		tr := &k8sTracker{}
		if err := tr.UseAshore("   "); err == nil {
			t.Fatal("expected error for blank stateDir")
		}
	})

	t.Run("useContext error still refreshes and publishes", func(t *testing.T) {
		dir := shortStateDir(t)
		var published []string
		tr := &k8sTracker{
			inspect: func(string) (supervisor.K8sStatus, error) {
				return supervisor.K8sStatus{State: "stopped"}, nil
			},
			useContext: func(string) error {
				return kubectx.ErrNoKubectl
			},
			publish: func(payload string) {
				published = append(published, payload)
			},
		}
		err := tr.UseAshore(dir)
		if !errors.Is(err, kubectx.ErrNoKubectl) {
			t.Fatalf("UseAshore() err = %v, want ErrNoKubectl", err)
		}
		if len(published) != 1 {
			t.Fatalf("published %d payloads, want 1", len(published))
		}
	})
}

func TestK8sQuickActionHelpers(t *testing.T) {
	dir := shortStateDir(t)

	// Missing k8s.log falls back to revealing stateDir.
	path, revealOnly := openK8sLogPath(dir)
	if path != dir || !revealOnly {
		t.Fatalf("openK8sLogPath(no log) = (%q, %v), want (%q, true)", path, revealOnly, dir)
	}

	logPath := filepath.Join(dir, config.K8sLogFile)
	if err := os.WriteFile(logPath, []byte("k3s log\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, revealOnly = openK8sLogPath(dir)
	if path != logPath || revealOnly {
		t.Fatalf("openK8sLogPath(with log) = (%q, %v), want (%q, false)", path, revealOnly, logPath)
	}

	val, err := kubeconfigEnvValue(dir)
	if err != nil {
		t.Fatalf("kubeconfigEnvValue() error = %v", err)
	}
	want := "KUBECONFIG=" + config.K8sKubeconfigPath(dir)
	if val != want {
		t.Fatalf("kubeconfigEnvValue() = %q, want %q", val, want)
	}

	if _, err := kubeconfigEnvValue("  "); err == nil {
		t.Fatal("expected error for blank stateDir")
	}
}
