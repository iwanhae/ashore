package menu

import "sync"

// powerState coordinates macOS sleep, wake, and power-off notifications with
// the stats polling loop and lifecycle controller.
type powerState struct {
	mu            sync.Mutex
	paused        bool
	resetBaseline bool

	poke func()
	quit func(dir string)
}

// WillSleep pauses polling while the machine sleeps.
func (p *powerState) WillSleep() {
	p.mu.Lock()
	p.paused = true
	p.mu.Unlock()
}

// DidWake resumes polling, flags a baseline reset for the next observation,
// and pokes the sample loop to refresh engine health immediately.
func (p *powerState) DidWake() {
	p.mu.Lock()
	p.paused = false
	p.resetBaseline = true
	poke := p.poke
	p.mu.Unlock()

	if poke != nil {
		poke()
	}
}

// WillPowerOff pauses polling and triggers graceful engine shutdown.
func (p *powerState) WillPowerOff(dir string) {
	p.mu.Lock()
	p.paused = true
	quit := p.quit
	p.mu.Unlock()

	if quit != nil {
		quit(dir)
	}
}

// Paused reports whether polling is currently suspended.
func (p *powerState) Paused() bool {
	p.mu.Lock()
	paused := p.paused
	p.mu.Unlock()
	return paused
}

// PreparePoll reports whether the sample loop should poll now and whether the
// series baseline must be reset before the next Observe. The reset flag is
// consumed only when polling proceeds.
func (p *powerState) PreparePoll() (poll bool, resetBaseline bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused {
		return false, false
	}
	reset := p.resetBaseline
	p.resetBaseline = false
	return true, reset
}
