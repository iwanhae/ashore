package menu

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPodCommands(t *testing.T) {
	if got := podLogsCommand("default", "api-1"); got != "kubectl --context ashore -n 'default' logs -f 'api-1'" {
		t.Fatalf("podLogsCommand = %q", got)
	}
	if got := podShellCommand("kube-system", "coredns-abc"); got != "kubectl --context ashore -n 'kube-system' exec -it 'coredns-abc' -- /bin/sh" {
		t.Fatalf("podShellCommand = %q", got)
	}
}

func TestPodActionControllerDelete(t *testing.T) {
	var mu sync.Mutex
	var gotDir, gotNS, gotName string
	poked := make(chan struct{}, 1)

	ctrl := &podActionController{
		actionTimeout: 2 * time.Second,
		deletePod: func(ctx context.Context, stateDir, namespace, name string) error {
			mu.Lock()
			gotDir, gotNS, gotName = stateDir, namespace, name
			mu.Unlock()
			return nil
		},
		poke: func() {
			select {
			case poked <- struct{}{}:
			default:
			}
		},
	}

	ctrl.Delete("/tmp/state", "default", "web-1")
	select {
	case <-poked:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for poke")
	}

	mu.Lock()
	defer mu.Unlock()
	if gotDir != "/tmp/state" || gotNS != "default" || gotName != "web-1" {
		t.Fatalf("got (%q, %q, %q)", gotDir, gotNS, gotName)
	}
}

func TestPodActionControllerDeleteLogsError(t *testing.T) {
	logged := make(chan string, 1)
	ctrl := &podActionController{
		actionTimeout: 2 * time.Second,
		deletePod: func(ctx context.Context, stateDir, namespace, name string) error {
			return errors.New("forbidden")
		},
		logf: func(format string, args ...any) {
			logged <- format
		},
	}
	ctrl.Delete("/tmp/state", "default", "web-1")
	select {
	case msg := <-logged:
		if !strings.Contains(msg, "delete pod") {
			t.Fatalf("unexpected log format %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for log")
	}
}

func TestPodActionControllerTerminalCommands(t *testing.T) {
	cmds := make(chan string, 2)
	ctrl := &podActionController{
		terminalTimeout: 2 * time.Second,
		openTerminal: func(ctx context.Context, command string) error {
			cmds <- command
			return nil
		},
	}

	ctrl.OpenLogs("prod", "api-1")
	ctrl.OpenShell("prod", "api-1")

	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case cmd := <-cmds:
			seen[cmd] = true
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for terminal command")
		}
	}
	if !seen[podLogsCommand("prod", "api-1")] {
		t.Fatalf("missing logs command in %v", seen)
	}
	if !seen[podShellCommand("prod", "api-1")] {
		t.Fatalf("missing shell command in %v", seen)
	}
}

func TestPodActionControllerIgnoresInvalidTarget(t *testing.T) {
	called := false
	ctrl := &podActionController{
		deletePod: func(ctx context.Context, stateDir, namespace, name string) error {
			called = true
			return nil
		},
		openTerminal: func(ctx context.Context, command string) error {
			called = true
			return nil
		},
	}
	ctrl.Delete("/tmp", "", "pod")
	ctrl.Delete("/tmp", "ns", " ")
	ctrl.OpenLogs("", "pod")
	ctrl.OpenShell("ns", "bad\x00name")
	time.Sleep(20 * time.Millisecond)
	if called {
		t.Fatal("expected invalid targets to be ignored")
	}
}
