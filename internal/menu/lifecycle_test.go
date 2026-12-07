package menu

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"ashore/internal/config"
	"ashore/internal/supervisor"
)

func waitCh(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func TestLifecycleStartEnsuresDockerContext(t *testing.T) {
	started := make(chan struct{}, 1)
	ensuredCtx := make(chan struct{}, 1)
	poked := make(chan struct{}, 1)

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			started <- struct{}{}
			return nil
		},
		ensureCtx: func(dir string) {
			ensuredCtx <- struct{}{}
		},
		poke: func() {
			poked <- struct{}{}
		},
	}

	lc.Start("/tmp/state")
	waitCh(t, started, "ensureEngine")
	waitCh(t, ensuredCtx, "ensureCtx")
	waitCh(t, poked, "poke")
}

func TestLifecycleDropsDuplicateStart(t *testing.T) {
	inStart := make(chan struct{})
	releaseStart := make(chan struct{})
	done := make(chan struct{})
	var calls atomic.Int32

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			if calls.Add(1) == 1 {
				close(inStart)
				<-releaseStart
			}
			return nil
		},
		poke: func() {
			close(done)
		},
	}

	lc.Start("/tmp/state")
	waitCh(t, inStart, "first start entry")

	// Second Start while first is still active must be dropped.
	lc.Start("/tmp/state")

	close(releaseStart)
	waitCh(t, done, "first start completion")

	if got := calls.Load(); got != 1 {
		t.Fatalf("ensureEngine calls = %d, want 1", got)
	}
}

func TestLifecycleStopCancelsInFlightStartAndSerializes(t *testing.T) {
	startEntered := make(chan struct{})
	startCanceled := make(chan struct{})
	allowStartExit := make(chan struct{})
	stopEntered := make(chan struct{})
	stopDone := make(chan struct{})

	var (
		active    atomic.Int32
		overlap   atomic.Bool
		ctxCalled atomic.Bool
	)

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			defer active.Add(-1)
			close(startEntered)
			<-ctx.Done()
			close(startCanceled)
			<-allowStartExit
			return ctx.Err()
		},
		ensureCtx: func(dir string) {
			ctxCalled.Store(true)
		},
		stopEngine: func(dir string) error {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			defer active.Add(-1)
			close(stopEntered)
			return nil
		},
		poke: func() {
			select {
			case <-stopEntered:
				select {
				case <-stopDone:
				default:
					close(stopDone)
				}
			default:
			}
		},
	}

	lc.Start("/tmp/state")
	waitCh(t, startEntered, "start entered")

	lc.Stop("/tmp/state")
	waitCh(t, startCanceled, "start context canceled by stop")

	// Stop must not enter stopEngine while Start still holds opMu.
	select {
	case <-stopEntered:
		t.Fatal("stopEngine ran concurrently with in-flight start")
	case <-time.After(40 * time.Millisecond):
	}

	close(allowStartExit)
	waitCh(t, stopEntered, "stop entered")
	waitCh(t, stopDone, "stop completed")

	if overlap.Load() {
		t.Fatal("start and stop overlapped")
	}
	if ctxCalled.Load() {
		t.Fatal("ensureCtx should not run after canceled start")
	}
}

func TestLifecycleRestartCancelsInFlightStartAndSerializes(t *testing.T) {
	startEntered := make(chan struct{})
	startCanceled := make(chan struct{})
	restartDone := make(chan struct{})
	ensuredCtx := make(chan struct{}, 1)

	var (
		active  atomic.Int32
		overlap atomic.Bool
	)

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			defer active.Add(-1)
			close(startEntered)
			<-ctx.Done()
			close(startCanceled)
			return ctx.Err()
		},
		restartEng: func(ctx context.Context, dir string) error {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			defer active.Add(-1)
			return nil
		},
		ensureCtx: func(dir string) {
			ensuredCtx <- struct{}{}
		},
		poke: func() {
			select {
			case <-startCanceled:
				select {
				case <-restartDone:
				default:
					if len(ensuredCtx) > 0 {
						close(restartDone)
					}
				}
			default:
			}
		},
	}

	lc.Start("/tmp/state")
	waitCh(t, startEntered, "start entered")

	lc.Restart("/tmp/state")
	waitCh(t, startCanceled, "start canceled by restart")
	waitCh(t, ensuredCtx, "ensureCtx after restart")

	if overlap.Load() {
		t.Fatal("start and restart overlapped")
	}
}

func TestLifecycleQuitCancelsWaitsStopsAndRemovesOwnPID(t *testing.T) {
	dir := t.TempDir()
	pidPath := filepath.Join(dir, config.MenuPidFile)
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}

	startEntered := make(chan struct{})
	startCanceled := make(chan struct{})
	allowStartExit := make(chan struct{})
	stopCalled := make(chan struct{})
	menuStopped := make(chan struct{})

	var (
		active    atomic.Int32
		overlap   atomic.Bool
		stopCount atomic.Int32
	)

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			defer active.Add(-1)
			close(startEntered)
			<-ctx.Done()
			close(startCanceled)
			<-allowStartExit
			return ctx.Err()
		},
		stopEngine: func(dir string) error {
			if active.Add(1) > 1 {
				overlap.Store(true)
			}
			defer active.Add(-1)
			stopCount.Add(1)
			close(stopCalled)
			return nil
		},
		removePID: func(dir string) {
			_ = supervisor.RemovePIDIfMatch(filepath.Join(dir, config.MenuPidFile), os.Getpid())
		},
		stopMenu: func() {
			close(menuStopped)
		},
	}

	lc.Start(dir)
	waitCh(t, startEntered, "start entered")

	lc.Quit(dir)
	// Subsequent actions after Quit must be ignored.
	lc.Quit(dir)
	lc.Start(dir)
	lc.Stop(dir)
	lc.Restart(dir)

	waitCh(t, startCanceled, "start canceled by quit")

	select {
	case <-stopCalled:
		t.Fatal("quit called stopEngine while start was still active")
	case <-time.After(40 * time.Millisecond):
	}

	close(allowStartExit)
	waitCh(t, stopCalled, "stopEngine called by quit")
	waitCh(t, menuStopped, "stopMenu called by quit")

	if overlap.Load() {
		t.Fatal("quit overlapped with in-flight start")
	}
	if got := stopCount.Load(); got != 1 {
		t.Fatalf("stopEngine calls = %d, want 1", got)
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatalf("menu.pid should be removed when matching os.Getpid(), err=%v", err)
	}
}

func TestLifecycleQuitPreservesOtherMenuPID(t *testing.T) {
	dir := t.TempDir()
	pidPath := filepath.Join(dir, config.MenuPidFile)
	otherPID := os.Getpid() + 100000
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\n", otherPID)), 0o600); err != nil {
		t.Fatal(err)
	}

	menuStopped := make(chan struct{})
	lc := &lifecycleController{
		stopEngine: func(dir string) error { return nil },
		removePID: func(dir string) {
			_ = supervisor.RemovePIDIfMatch(filepath.Join(dir, config.MenuPidFile), os.Getpid())
		},
		stopMenu: func() {
			close(menuStopped)
		},
	}

	lc.Quit(dir)
	waitCh(t, menuStopped, "stopMenu")

	if _, err := os.Stat(pidPath); err != nil {
		t.Fatalf("menu.pid belonging to another pid should be preserved: %v", err)
	}
}

func TestLifecycleSupersededStopSkippedByNewerStart(t *testing.T) {
	firstStartEntered := make(chan struct{})
	releaseFirstStart := make(chan struct{})
	secondStartDone := make(chan struct{})

	var (
		startCalls atomic.Int32
		stopCalls  atomic.Int32
	)

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			n := startCalls.Add(1)
			if n == 1 {
				close(firstStartEntered)
				<-ctx.Done()
				<-releaseFirstStart
				return ctx.Err()
			}
			return nil
		},
		stopEngine: func(dir string) error {
			stopCalls.Add(1)
			return nil
		},
		ensureCtx: func(dir string) {
			close(secondStartDone)
		},
	}

	lc.Start("/tmp/state")
	waitCh(t, firstStartEntered, "first start entered")

	// Queue Stop then immediately supersede it with Start before first Start exits.
	lc.Stop("/tmp/state")
	lc.Start("/tmp/state")

	close(releaseFirstStart)
	waitCh(t, secondStartDone, "second start completed")

	// Give any superseded goroutine a moment to settle if it were to run erroneously.
	time.Sleep(30 * time.Millisecond)

	if got := stopCalls.Load(); got != 0 {
		t.Fatalf("superseded stop should not run, got %d calls", got)
	}
	if got := startCalls.Load(); got != 2 {
		t.Fatalf("ensureEngine calls = %d, want 2", got)
	}
}
