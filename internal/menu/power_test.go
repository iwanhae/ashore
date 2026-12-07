package menu

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ashore/internal/config"
	"ashore/internal/series"
	"ashore/internal/supervisor"
)

func TestPowerStateSleepPauseAndWakeResume(t *testing.T) {
	var pokes atomic.Int32
	ps := &powerState{
		poke: func() { pokes.Add(1) },
	}

	// Initially active without baseline reset.
	if ps.Paused() {
		t.Fatal("expected initial state not paused")
	}
	if poll, reset := ps.PreparePoll(); !poll || reset {
		t.Fatalf("initial PreparePoll = (%v, %v), want (true, false)", poll, reset)
	}

	// Sleep pauses polling (and repeated WillSleep is idempotent).
	ps.WillSleep()
	ps.WillSleep()
	if !ps.Paused() {
		t.Fatal("expected paused after WillSleep")
	}
	if poll, reset := ps.PreparePoll(); poll || reset {
		t.Fatalf("paused PreparePoll = (%v, %v), want (false, false)", poll, reset)
	}
	if got := pokes.Load(); got != 0 {
		t.Fatalf("WillSleep should not poke, got %d", got)
	}

	// Wake resumes polling, flags a one-shot baseline reset, and pokes the loop.
	ps.DidWake()
	if ps.Paused() {
		t.Fatal("expected resumed after DidWake")
	}
	if got := pokes.Load(); got != 1 {
		t.Fatalf("DidWake pokes = %d, want 1", got)
	}
	if poll, reset := ps.PreparePoll(); !poll || !reset {
		t.Fatalf("first post-wake PreparePoll = (%v, %v), want (true, true)", poll, reset)
	}
	if poll, reset := ps.PreparePoll(); !poll || reset {
		t.Fatalf("second post-wake PreparePoll = (%v, %v), want (true, false)", poll, reset)
	}
}

func TestPowerStateResetFlagSurvivesSleepBeforePoll(t *testing.T) {
	ps := &powerState{}

	ps.WillSleep()
	ps.DidWake()
	// Machine goes back to sleep before sampleLoop runs PreparePoll.
	ps.WillSleep()

	if poll, reset := ps.PreparePoll(); poll || reset {
		t.Fatalf("paused PreparePoll = (%v, %v), want (false, false)", poll, reset)
	}

	// After next wake, baseline reset must still trigger.
	ps.DidWake()
	if poll, reset := ps.PreparePoll(); !poll || !reset {
		t.Fatalf("PreparePoll after second wake = (%v, %v), want (true, true)", poll, reset)
	}
}

func TestPowerStateWillPowerOffTriggersGracefulQuit(t *testing.T) {
	dir := t.TempDir()
	pidPath := filepath.Join(dir, config.MenuPidFile)
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}

	stopCalled := make(chan string, 1)
	menuStopped := make(chan struct{})
	lc := &lifecycleController{
		stopEngine: func(d string) error {
			stopCalled <- d
			return nil
		},
		removePID: func(d string) {
			_ = supervisor.RemovePIDIfMatch(filepath.Join(d, config.MenuPidFile), os.Getpid())
		},
		stopMenu: func() {
			close(menuStopped)
		},
	}

	ps := &powerState{
		quit: lc.Quit,
	}

	ps.WillPowerOff(dir)
	if !ps.Paused() {
		t.Fatal("expected paused after WillPowerOff")
	}
	if poll, reset := ps.PreparePoll(); poll || reset {
		t.Fatalf("PreparePoll after WillPowerOff = (%v, %v), want (false, false)", poll, reset)
	}

	select {
	case gotDir := <-stopCalled:
		if gotDir != dir {
			t.Fatalf("stopEngine dir = %q, want %q", gotDir, dir)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stopEngine on WillPowerOff")
	}
	waitCh(t, menuStopped, "stopMenu on WillPowerOff")

	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatalf("menu.pid should be removed on WillPowerOff, err=%v", err)
	}
}

func TestPowerStateSampleLoopIntegration(t *testing.T) {
	poked := make(chan struct{}, 1)
	ps := &powerState{
		poke: func() {
			select {
			case poked <- struct{}{}:
			default:
			}
		},
	}

	var st series.State
	t0 := time.Unix(0, 0)
	step := func(now time.Time, sm series.Sample) (series.Model, bool) {
		poll, reset := ps.PreparePoll()
		if !poll {
			return series.Model{}, false
		}
		if reset {
			st.ResetBaseline()
		}
		return st.Observe(now, []series.Sample{sm}), true
	}

	// Pre-sleep polls.
	if _, polled := step(t0, series.Sample{
		ID: "c1", Name: "db",
		CPUTotal: 100, SysTotal: 1000, Online: 1,
		Mem: 10 << 20, MemOK: true,
		Rx: 1000, Tx: 500, NetOK: true,
	}); !polled {
		t.Fatal("expected initial poll")
	}
	pre, polled := step(t0.Add(3*time.Second), series.Sample{
		ID: "c1", Name: "db",
		CPUTotal: 100 + 2e8, SysTotal: 1000 + 1e9, Online: 1,
		Mem: 12 << 20, MemOK: true,
		Rx: 1000 + 3000, Tx: 500 + 1500, NetOK: true,
	})
	if !polled || pre.Total.CPU != "20%" {
		t.Fatalf("pre = %+v polled=%v", pre.Total, polled)
	}

	// Sleep suppresses polling.
	ps.WillSleep()
	if _, polled := step(t0.Add(6*time.Second), series.Sample{ID: "c1", Name: "db"}); polled {
		t.Fatal("expected poll skipped while sleeping")
	}

	// Wake pokes and resets baseline before the next Observe.
	ps.DidWake()
	waitCh(t, poked, "wake poke")

	tWake := t0.Add(2 * time.Hour)
	wake1, polled := step(tWake, series.Sample{
		ID: "c1", Name: "db",
		CPUTotal: 100 + 2e8 + 5e11, SysTotal: 1000 + 1e9 + 1e12, Online: 1,
		Mem: 14 << 20, MemOK: true,
		Rx: 1000 + 3000 + 5e9, Tx: 500 + 1500 + 2e9, NetOK: true,
	})
	if !polled || wake1.Total.CPU != "—" || wake1.Total.Mem != "14 MB" {
		t.Fatalf("wake1 = %+v polled=%v", wake1.Total, polled)
	}

	wake2, polled := step(tWake.Add(3*time.Second), series.Sample{
		ID: "c1", Name: "db",
		CPUTotal: 100 + 2e8 + 5e11 + 1e8, SysTotal: 1000 + 1e9 + 1e12 + 1e9, Online: 1,
		Mem: 15 << 20, MemOK: true,
		Rx: 1000 + 3000 + 5e9 + 600, Tx: 500 + 1500 + 2e9 + 300, NetOK: true,
	})
	if !polled || wake2.Total.CPU != "10%" || wake2.Total.Rx != "200 B/s" || wake2.Total.Tx != "100 B/s" {
		t.Fatalf("wake2 = %+v polled=%v", wake2.Total, polled)
	}
}

func TestPowerStateConcurrentAccess(t *testing.T) {
	var pokes atomic.Int64
	ps := &powerState{
		poke: func() { pokes.Add(1) },
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				ps.WillSleep()
				ps.DidWake()
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = ps.Paused()
				_, _ = ps.PreparePoll()
			}
		}()
	}
	wg.Wait()

	if pokes.Load() != 800 {
		t.Fatalf("pokes = %d, want 800", pokes.Load())
	}
}
