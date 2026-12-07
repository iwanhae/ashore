package menu

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestShellQuote(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"abc123def456", "'abc123def456'"},
		{"with space", "'with space'"},
		{"it's;rm -rf /", `'it'\''s;rm -rf /'`},
		{"$(whoami)`id`\"x\"", "'$(whoami)`id`\"x\"'"},
		{"", "''"},
	}
	for _, tc := range tests {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEscapeAppleScript(t *testing.T) {
	in := "docker --context ashore logs -f 'a\\b\"c'\nd\re\tf"
	want := `docker --context ashore logs -f 'a\\b\"c'\nd\re\tf`
	if got := escapeAppleScript(in); got != want {
		t.Fatalf("escapeAppleScript() = %q, want %q", got, want)
	}
}

func TestContainerTerminalCommandsAndAppleScript(t *testing.T) {
	id := "0123456789abcdef"
	if got, want := containerLogsCommand(id), "docker --context ashore logs -f '0123456789abcdef'"; got != want {
		t.Fatalf("logs cmd = %q, want %q", got, want)
	}
	if got, want := containerShellCommand(id), "docker --context ashore exec -it '0123456789abcdef' sh"; got != want {
		t.Fatalf("shell cmd = %q, want %q", got, want)
	}

	trickyID := `bad'id";$(rm -rf /)`
	script := terminalAppleScript(containerLogsCommand(trickyID))
	wantCmd := `docker --context ashore logs -f 'bad'\''id";$(rm -rf /)'`
	wantScript := "tell application \"Terminal\"\nactivate\ndo script \"" + escapeAppleScript(wantCmd) + "\"\nend tell"
	if script != wantScript {
		t.Fatalf("terminalAppleScript() =\n%s\nwant:\n%s", script, wantScript)
	}
}

func TestContainerActionStopAndRestart(t *testing.T) {
	t.Run("stop succeeds and pokes", func(t *testing.T) {
		var gotSocket, gotID string
		var mu sync.Mutex
		poked := make(chan struct{}, 1)
		ctrl := &containerActionController{
			actionTimeout: 2 * time.Second,
			loadSocket: func(dir string) (string, error) {
				if dir != "/tmp/state" {
					t.Errorf("dir = %q, want /tmp/state", dir)
				}
				return "/tmp/state/docker.sock", nil
			},
			stopContainer: func(ctx context.Context, socket, id string) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("expected context deadline")
				}
				mu.Lock()
				gotSocket, gotID = socket, id
				mu.Unlock()
				return nil
			},
			poke: func() { poked <- struct{}{} },
		}

		ctrl.Stop("/tmp/state", "abc123456789")
		waitCh(t, poked, "stop poke")

		mu.Lock()
		defer mu.Unlock()
		if gotSocket != "/tmp/state/docker.sock" || gotID != "abc123456789" {
			t.Fatalf("stop args = (%q, %q)", gotSocket, gotID)
		}
	})

	t.Run("restart error logs and still pokes", func(t *testing.T) {
		poked := make(chan struct{}, 1)
		var mu sync.Mutex
		var logged string
		ctrl := &containerActionController{
			actionTimeout: 2 * time.Second,
			loadSocket:    func(dir string) (string, error) { return "/tmp/docker.sock", nil },
			restartContainer: func(ctx context.Context, socket, id string) error {
				return errors.New("daemon unavailable")
			},
			poke: func() { poked <- struct{}{} },
			logf: func(format string, args ...any) {
				mu.Lock()
				logged = fmt.Sprintf(format, args...)
				mu.Unlock()
			},
		}

		ctrl.Restart("/tmp/state", "0123456789abcdef9999")
		waitCh(t, poked, "restart poke")

		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(logged, "restart container 0123456789ab") || !strings.Contains(logged, "daemon unavailable") {
			t.Fatalf("logged = %q", logged)
		}
	})

	t.Run("config load error logs and pokes", func(t *testing.T) {
		poked := make(chan struct{}, 1)
		var mu sync.Mutex
		var logged string
		ctrl := &containerActionController{
			loadSocket: func(dir string) (string, error) {
				return "", errors.New("bad config")
			},
			stopContainer: func(ctx context.Context, socket, id string) error {
				t.Error("stopContainer should not run when config load fails")
				return nil
			},
			poke: func() { poked <- struct{}{} },
			logf: func(format string, args ...any) {
				mu.Lock()
				logged = fmt.Sprintf(format, args...)
				mu.Unlock()
			},
		}

		ctrl.Stop("/tmp/state", "abc123")
		waitCh(t, poked, "config error poke")

		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(logged, "load config") || !strings.Contains(logged, "bad config") {
			t.Fatalf("logged = %q", logged)
		}
	})

	t.Run("empty or invalid id is ignored", func(t *testing.T) {
		called := make(chan struct{}, 1)
		ctrl := &containerActionController{
			loadSocket: func(dir string) (string, error) {
				called <- struct{}{}
				return "/tmp/docker.sock", nil
			},
			stopContainer: func(ctx context.Context, socket, id string) error {
				called <- struct{}{}
				return nil
			},
			restartContainer: func(ctx context.Context, socket, id string) error {
				called <- struct{}{}
				return nil
			},
			openTerminal: func(ctx context.Context, command string) error {
				called <- struct{}{}
				return nil
			},
		}

		for _, bad := range []string{"", "   ", "abc\x00def"} {
			ctrl.Stop("/tmp/state", bad)
			ctrl.Restart("/tmp/state", bad)
			ctrl.OpenLogs(bad)
			ctrl.OpenShell(bad)
		}

		select {
		case <-called:
			t.Fatal("invalid container id should not invoke actions")
		case <-time.After(30 * time.Millisecond):
		}
	})
}

func TestContainerActionOpenLogsAndShell(t *testing.T) {
	cmds := make(chan string, 2)
	logged := make(chan string, 1)
	ctrl := &containerActionController{
		terminalTimeout: 2 * time.Second,
		openTerminal: func(ctx context.Context, command string) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("expected context deadline")
			}
			cmds <- command
			if strings.Contains(command, "exec") {
				return errors.New("osascript failed")
			}
			return nil
		},
		logf: func(format string, args ...any) {
			logged <- fmt.Sprintf(format, args...)
		},
	}

	ctrl.OpenLogs("c123")
	select {
	case got := <-cmds:
		want := "docker --context ashore logs -f 'c123'"
		if got != want {
			t.Fatalf("logs command = %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for OpenLogs")
	}

	ctrl.OpenShell("c123")
	select {
	case got := <-cmds:
		want := "docker --context ashore exec -it 'c123' sh"
		if got != want {
			t.Fatalf("shell command = %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for OpenShell")
	}
	select {
	case msg := <-logged:
		if !strings.Contains(msg, "open shell for container c123") || !strings.Contains(msg, "osascript failed") {
			t.Fatalf("logged = %q", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for OpenShell error log")
	}
}
