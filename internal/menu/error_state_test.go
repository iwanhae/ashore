package menu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"ashore/internal/series"
)

func TestErrorTrackerLifecycleErrorAndCancelIgnored(t *testing.T) {
	var tr errorTracker

	tr.RecordError("start", context.Canceled)
	tr.RecordError("start", fmt.Errorf("aborted: %w", context.Canceled))
	if got := tr.Current(); got != "" {
		t.Fatalf("canceled error recorded: %q", got)
	}

	tr.RecordError("start", errors.New("ashore: hypervisor unavailable\nsecond line"))
	want := "Start failed: hypervisor unavailable"
	if got := tr.Current(); got != want {
		t.Fatalf("Current() = %q, want %q", got, want)
	}

	m := tr.Observe(series.Model{State: "stopped"})
	if m.Error != want {
		t.Fatalf("stopped model.Error = %q, want %q", m.Error, want)
	}

	tr.RecordError("restart", context.DeadlineExceeded)
	if got := tr.Current(); got != "Restart engine timed out" {
		t.Fatalf("timeout Current() = %q, want %q", got, "Restart engine timed out")
	}

	// Clearing (acknowledging) drops the active error.
	tr.Clear()
	if got := tr.Current(); got != "" {
		t.Fatalf("after Clear() = %q, want empty", got)
	}
	if m := tr.Observe(series.Model{State: "stopped"}); m.Error != "" {
		t.Fatalf("stopped after Clear() has Error = %q", m.Error)
	}
}

func TestErrorTrackerUnexpectedCrashDetection(t *testing.T) {
	var tr errorTracker

	if m := tr.Observe(series.Model{State: "stopped"}); m.Error != "" {
		t.Fatalf("initial stopped error = %q", m.Error)
	}
	if m := tr.Observe(series.Model{State: "running"}); m.Error != "" {
		t.Fatalf("running error = %q", m.Error)
	}

	// Unexpected running -> stopped transition records crash error.
	m := tr.Observe(series.Model{State: "stopped"})
	if m.Error != unexpectedExitError {
		t.Fatalf("crash model.Error = %q, want %q", m.Error, unexpectedExitError)
	}

	// Subsequent stopped polls keep surfacing the error until cleared/restarted.
	m = tr.Observe(series.Model{State: "stopped"})
	if m.Error != unexpectedExitError {
		t.Fatalf("persisted crash model.Error = %q, want %q", m.Error, unexpectedExitError)
	}
}

func TestErrorTrackerUnexpectedCrashThroughTeardown(t *testing.T) {
	var tr errorTracker

	tr.Observe(series.Model{State: "running"})
	// Engine process still exiting while dockerd socket is gone reports "starting".
	if m := tr.Observe(series.Model{State: "starting"}); m.Error != "" {
		t.Fatalf("teardown starting error = %q", m.Error)
	}
	m := tr.Observe(series.Model{State: "stopped"})
	if m.Error != unexpectedExitError {
		t.Fatalf("teardown crash model.Error = %q, want %q", m.Error, unexpectedExitError)
	}
}

func TestErrorTrackerIntentionalStopQuitRestartNotFlaggedAsCrash(t *testing.T) {
	for _, op := range []string{"stop", "quit", "restart"} {
		t.Run(op, func(t *testing.T) {
			var tr errorTracker
			tr.Observe(series.Model{State: "running"})

			tr.ActionStart(op)
			// Intermediate polls while shutdown is still draining must not clear intentionalStop.
			if m := tr.Observe(series.Model{State: "running"}); m.Error != "" {
				t.Fatalf("mid-%s running error = %q", op, m.Error)
			}
			if m := tr.Observe(series.Model{State: "starting"}); m.Error != "" {
				t.Fatalf("mid-%s starting error = %q", op, m.Error)
			}
			if m := tr.Observe(series.Model{State: "stopped"}); m.Error != "" {
				t.Fatalf("intentional %s flagged as error: %q", op, m.Error)
			}

			// After recovering to running, a later unexpected stop IS flagged.
			tr.Observe(series.Model{State: "running"})
			m := tr.Observe(series.Model{State: "stopped"})
			if m.Error != unexpectedExitError {
				t.Fatalf("subsequent crash after %s = %q, want %q", op, m.Error, unexpectedExitError)
			}
		})
	}
}

func TestErrorTrackerAutoClearsOnActionAndRecovery(t *testing.T) {
	t.Run("clears on new start action", func(t *testing.T) {
		var tr errorTracker
		tr.RecordError("start", errors.New("boot failed"))
		tr.ActionStart("start")
		if got := tr.Current(); got != "" {
			t.Fatalf("after ActionStart(start) = %q, want empty", got)
		}
	})

	t.Run("clears on new restart action", func(t *testing.T) {
		var tr errorTracker
		tr.RecordError("start", errors.New("boot failed"))
		tr.ActionStart("restart")
		if got := tr.Current(); got != "" {
			t.Fatalf("after ActionStart(restart) = %q, want empty", got)
		}
	})

	t.Run("clears on external recovery to starting", func(t *testing.T) {
		var tr errorTracker
		tr.Observe(series.Model{State: "stopped"})
		tr.RecordError("start", errors.New("boot failed"))
		m := tr.Observe(series.Model{State: "starting"})
		if m.Error != "" || tr.Current() != "" {
			t.Fatalf("expected error cleared on starting, got model=%q current=%q", m.Error, tr.Current())
		}
	})

	t.Run("clears on external recovery to running", func(t *testing.T) {
		var tr errorTracker
		tr.Observe(series.Model{State: "stopped"})
		tr.RecordError("start", errors.New("boot failed"))
		m := tr.Observe(series.Model{State: "running"})
		if m.Error != "" || tr.Current() != "" {
			t.Fatalf("expected error cleared on running, got model=%q current=%q", m.Error, tr.Current())
		}
	})
}

func TestErrorTrackerLifecycleIntegration(t *testing.T) {
	var tr errorTracker
	poked := make(chan struct{}, 8)
	startErr := errors.New("engine exited before dockerd was ready")

	lc := &lifecycleController{
		ensureEngine: func(ctx context.Context, dir string) error {
			return startErr
		},
		restartEng: func(ctx context.Context, dir string) error {
			return errors.New("disk image locked")
		},
		poke: func() {
			poked <- struct{}{}
		},
		onActionStart: func(op string) {
			tr.ActionStart(op)
		},
		onError: func(msg string) {
			tr.RecordMessage(msg)
		},
	}

	lc.Start("/tmp/state")
	waitCh(t, poked, "failed start poke")

	wantStart := "Start failed: engine exited before dockerd was ready"
	if got := tr.Current(); got != wantStart {
		t.Fatalf("after failed Start: Current() = %q, want %q", got, wantStart)
	}

	lc.Restart("/tmp/state")
	waitCh(t, poked, "failed restart poke")

	wantRestart := "Restart failed: disk image locked"
	if got := tr.Current(); got != wantRestart {
		t.Fatalf("after failed Restart: Current() = %q, want %q", got, wantRestart)
	}

	// Verify a canceled Start does not record an error.
	entered := make(chan struct{})
	canceled := make(chan struct{})
	stopDone := make(chan struct{})
	lc.ensureEngine = func(ctx context.Context, dir string) error {
		close(entered)
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	}
	lc.stopEngine = func(dir string) error {
		close(stopDone)
		return nil
	}

	lc.Start("/tmp/state")
	waitCh(t, entered, "start entered")
	lc.Stop("/tmp/state")
	waitCh(t, canceled, "start canceled")
	waitCh(t, stopDone, "stop completed")

	if got := tr.Current(); got != "" {
		t.Fatalf("canceled start left error %q, want empty", got)
	}
}

func TestErrorTrackerTruncationAndConcurrency(t *testing.T) {
	var tr errorTracker
	long := strings.Repeat("x", maxErrorRunes+50)
	tr.RecordError("start", errors.New(long))
	if got := len([]rune(tr.Current())); got > maxErrorRunes {
		t.Fatalf("rune length = %d, want <= %d", got, maxErrorRunes)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				tr.ActionStart("start")
				tr.RecordError("start", errors.New("boom"))
				_ = tr.Observe(series.Model{State: "stopped"})
				_ = tr.Observe(series.Model{State: "running"})
				tr.ActionStart("stop")
				_ = tr.Observe(series.Model{State: "stopped"})
				_ = tr.Current()
				tr.Clear()
			}
		}(i)
	}
	wg.Wait()
}

func TestSeriesModelErrorJSONOmitEmpty(t *testing.T) {
	noErr, err := json.Marshal(series.Model{State: "stopped"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(noErr), `"error"`) {
		t.Fatalf("empty error should be omitted from JSON: %s", noErr)
	}

	withErr, err := json.Marshal(series.Model{State: "stopped", Error: "Start failed: boom"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(withErr), `"error":"Start failed: boom"`) {
		t.Fatalf("error missing from JSON: %s", withErr)
	}
}
