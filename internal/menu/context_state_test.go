package menu

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
)

func decodeContextJSON(t *testing.T, payload string) contextStatus {
	t.Helper()
	var got contextStatus
	if err := json.Unmarshal([]byte(payload), &got); err != nil {
		t.Fatalf("json.Unmarshal(%q): %v", payload, err)
	}
	return got
}

func TestContextTrackerRefreshStates(t *testing.T) {
	dir := shortStateDir(t)
	defaultSock := filepath.Join(dir, "docker.sock")
	wantHost := config.DockerHost(defaultSock)

	tests := []struct {
		name string
		info dockerctx.Info
		want contextStatus
	}{
		{
			name: "docker CLI unavailable",
			info: dockerctx.Info{
				DockerAvailable: false,
			},
			want: contextStatus{
				Available: false,
				Active:    "",
				IsAshore:  false,
			},
		},
		{
			name: "ashore active and matching socket",
			info: dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      wantHost,
			},
			want: contextStatus{
				Available: true,
				Active:    dockerctx.ContextName,
				IsAshore:  true,
			},
		},
		{
			name: "ashore active with DOCKER_HOST override",
			info: dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      wantHost,
				DockerHostEnv:   "unix:///var/run/docker.sock",
			},
			want: contextStatus{
				Available:    true,
				Active:       dockerctx.ContextName,
				IsAshore:     true,
				HostOverride: "unix:///var/run/docker.sock",
			},
		},
		{
			name: "different context active",
			info: dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   "default",
				AshoreExists:    true,
				AshoreHost:      wantHost,
			},
			want: contextStatus{
				Available: true,
				Active:    "default",
				IsAshore:  false,
			},
		},
		{
			name: "endpoint mismatch on ashore context",
			info: dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      "unix:///tmp/other/docker.sock",
			},
			want: contextStatus{
				Available: true,
				Active:    dockerctx.ContextName,
				IsAshore:  false,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var published []string
			tr := &contextTracker{
				loadConfig: config.Load,
				inspect:    func() dockerctx.Info { return tc.info },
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
			if decoded := decodeContextJSON(t, published[0]); decoded != tc.want {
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

func TestContextTrackerCustomSocketConfig(t *testing.T) {
	dir := shortStateDir(t)
	customSock := filepath.Join(dir, "custom.sock")
	if err := os.WriteFile(config.FilePath(dir), []byte(`{"socket":"`+customSock+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	tr := &contextTracker{
		loadConfig: config.Load,
		inspect: func() dockerctx.Info {
			return dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      config.DockerHost(customSock),
			}
		},
	}

	got := tr.Refresh(dir)
	if !got.IsAshore {
		t.Fatalf("Refresh() with custom socket = %+v, want IsAshore=true", got)
	}
}

func TestContextTrackerUseAshoreUpdatesStateAndPublishes(t *testing.T) {
	dir := shortStateDir(t)
	wantSock := filepath.Join(dir, "docker.sock")
	wantHost := config.DockerHost(wantSock)

	var (
		mu         sync.Mutex
		published  []string
		gotSocket  string
		activeInfo = dockerctx.Info{
			DockerAvailable: true,
			ActiveContext:   "default",
			AshoreExists:    false,
		}
	)

	tr := &contextTracker{
		loadConfig: config.Load,
		inspect: func() dockerctx.Info {
			mu.Lock()
			defer mu.Unlock()
			return activeInfo
		},
		ensure: func(socket string) (dockerctx.Info, error) {
			mu.Lock()
			defer mu.Unlock()
			gotSocket = socket
			activeInfo = dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   dockerctx.ContextName,
				AshoreExists:    true,
				AshoreHost:      config.DockerHost(socket),
			}
			return activeInfo, nil
		},
		publish: func(payload string) {
			mu.Lock()
			published = append(published, payload)
			mu.Unlock()
		},
	}

	initial := tr.Refresh(dir)
	if initial.IsAshore || initial.Active != "default" {
		t.Fatalf("initial Refresh() = %+v, want active=default isAshore=false", initial)
	}

	if err := tr.UseAshore(dir); err != nil {
		t.Fatalf("UseAshore() error = %v", err)
	}
	if gotSocket != wantSock {
		t.Fatalf("ensure called with socket %q, want %q", gotSocket, wantSock)
	}

	want := contextStatus{
		Available: true,
		Active:    dockerctx.ContextName,
		IsAshore:  true,
	}
	cached, ok := tr.Status()
	if !ok || cached != want {
		t.Fatalf("Status() after UseAshore = (%+v, %v), want (%+v, true)", cached, ok, want)
	}
	if len(published) != 2 {
		t.Fatalf("published %d payloads, want 2 (initial + UseAshore)", len(published))
	}
	if decoded := decodeContextJSON(t, published[1]); decoded != want {
		t.Fatalf("published UseAshore JSON = %+v, want %+v", decoded, want)
	}
	if activeInfo.AshoreHost != wantHost {
		t.Fatalf("ashore host = %q, want %q", activeInfo.AshoreHost, wantHost)
	}
}

func TestContextTrackerUseAshoreErrors(t *testing.T) {
	t.Run("empty state dir", func(t *testing.T) {
		tr := &contextTracker{}
		if err := tr.UseAshore("   "); err == nil {
			t.Fatal("expected error for blank stateDir")
		}
	})

	t.Run("malformed config", func(t *testing.T) {
		dir := shortStateDir(t)
		if err := os.WriteFile(config.FilePath(dir), []byte("{bad"), 0o600); err != nil {
			t.Fatal(err)
		}
		tr := &contextTracker{loadConfig: config.Load}
		if err := tr.UseAshore(dir); err == nil {
			t.Fatal("expected error for malformed config.json")
		}
	})

	t.Run("ensure failure updates cached status and publishes", func(t *testing.T) {
		dir := shortStateDir(t)
		var published []string
		tr := &contextTracker{
			loadConfig: config.Load,
			ensure: func(string) (dockerctx.Info, error) {
				return dockerctx.Info{DockerAvailable: false}, dockerctx.ErrNoDocker
			},
			publish: func(payload string) {
				published = append(published, payload)
			},
		}

		err := tr.UseAshore(dir)
		if !errors.Is(err, dockerctx.ErrNoDocker) {
			t.Fatalf("UseAshore() err = %v, want ErrNoDocker", err)
		}
		cached, ok := tr.Status()
		if !ok || cached.Available || cached.IsAshore {
			t.Fatalf("Status() = (%+v, %v), want Available=false IsAshore=false", cached, ok)
		}
		if len(published) != 1 {
			t.Fatalf("published %d payloads, want 1", len(published))
		}
		if decoded := decodeContextJSON(t, published[0]); decoded.Available {
			t.Fatalf("published payload = %+v, want Available=false", decoded)
		}
	})
}

func TestContextTrackerRefreshAsyncCoalesces(t *testing.T) {
	dir := shortStateDir(t)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan string, 2)

	var (
		mu    sync.Mutex
		calls int
	)

	tr := &contextTracker{
		loadConfig: config.Load,
		inspect: func() dockerctx.Info {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n == 1 {
				close(started)
				<-release
			}
			return dockerctx.Info{
				DockerAvailable: true,
				ActiveContext:   "default",
			}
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
		got := decodeContextJSON(t, payload)
		if !got.Available || got.Active != "default" || got.IsAshore {
			t.Fatalf("RefreshAsync published %+v, want available=true active=default isAshore=false", got)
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
