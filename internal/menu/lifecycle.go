package menu

import (
	"context"
	"errors"
	"sync"
	"time"
)

const defaultStartTimeout = 15 * time.Minute

// lifecycleController serializes menu bar engine actions so Start, Stop,
// Restart, and Quit never overlap and a newer Stop/Restart/Quit cancels any
// in-flight Start or Restart context.
type lifecycleController struct {
	opMu sync.Mutex

	stateMu      sync.Mutex
	quitting     bool
	activeOp     string
	activeGen    uint64
	activeCancel context.CancelFunc

	startTimeout  time.Duration
	ensureEngine  func(ctx context.Context, dir string) error
	ensureCtx     func(dir string)
	stopEngine    func(dir string) error
	restartEng    func(ctx context.Context, dir string) error
	removePID     func(dir string)
	stopMenu      func()
	poke          func()
	onActionStart func(op string)
	onError       func(string)
	logf          func(format string, args ...any)
}

func (c *lifecycleController) timeout() time.Duration {
	if c.startTimeout > 0 {
		return c.startTimeout
	}
	return defaultStartTimeout
}

func (c *lifecycleController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

func (c *lifecycleController) notify() {
	if c.poke != nil {
		c.poke()
	}
}

func (c *lifecycleController) actionStarted(op string) {
	if c.onActionStart != nil {
		c.onActionStart(op)
	}
}

func (c *lifecycleController) reportError(op string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	if c.onError != nil {
		if msg := conciseError(op, err); msg != "" {
			c.onError(msg)
		}
	}
}

func (c *lifecycleController) shouldSkip(gen uint64) bool {
	c.stateMu.Lock()
	skip := c.quitting || c.activeGen != gen
	c.stateMu.Unlock()
	return skip
}

func (c *lifecycleController) clearOp(gen uint64) {
	c.stateMu.Lock()
	if c.activeGen == gen {
		c.activeOp = ""
		c.activeCancel = nil
	}
	c.stateMu.Unlock()
}

// Cancel cancels any in-flight start or restart context without blocking.
func (c *lifecycleController) Cancel() {
	c.stateMu.Lock()
	if c.activeCancel != nil {
		c.activeCancel()
		c.activeCancel = nil
	}
	c.stateMu.Unlock()
}

// Start launches the engine asynchronously, dropping duplicate starts while one
// is already active and serializing against other lifecycle operations.
func (c *lifecycleController) Start(dir string) {
	c.stateMu.Lock()
	if c.quitting || c.activeOp == "start" {
		c.stateMu.Unlock()
		return
	}
	if c.activeCancel != nil {
		c.activeCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout())
	c.activeGen++
	gen := c.activeGen
	c.activeOp = "start"
	c.activeCancel = cancel
	c.stateMu.Unlock()
	c.actionStarted("start")

	go func() {
		defer cancel()
		c.opMu.Lock()
		defer c.opMu.Unlock()
		defer c.clearOp(gen)

		if ctx.Err() != nil || c.shouldSkip(gen) {
			return
		}
		if c.ensureEngine != nil {
			if err := c.ensureEngine(ctx, dir); err != nil {
				if !errors.Is(err, context.Canceled) {
					c.log("ashore: start engine: %v\n", err)
					if !c.shouldSkip(gen) {
						c.reportError("start", err)
					}
				}
			} else if ctx.Err() == nil && !c.shouldSkip(gen) && c.ensureCtx != nil {
				c.ensureCtx(dir)
			}
		}
		c.notify()
	}()
}

// Stop cancels any in-flight start or restart, then stops the engine once the
// lifecycle lock is free.
func (c *lifecycleController) Stop(dir string) {
	c.stateMu.Lock()
	if c.quitting || c.activeOp == "stop" {
		c.stateMu.Unlock()
		return
	}
	if c.activeCancel != nil {
		c.activeCancel()
	}
	c.activeGen++
	gen := c.activeGen
	c.activeOp = "stop"
	c.activeCancel = nil
	c.stateMu.Unlock()
	c.actionStarted("stop")

	go func() {
		c.opMu.Lock()
		defer c.opMu.Unlock()
		defer c.clearOp(gen)

		if c.shouldSkip(gen) {
			return
		}
		if c.stopEngine != nil {
			if err := c.stopEngine(dir); err != nil {
				if !errors.Is(err, context.Canceled) {
					c.log("ashore: stop engine: %v\n", err)
					if !c.shouldSkip(gen) {
						c.reportError("stop", err)
					}
				}
			}
		}
		c.notify()
	}()
}

// Restart cancels any in-flight start, then restarts the engine once the
// lifecycle lock is free.
func (c *lifecycleController) Restart(dir string) {
	c.stateMu.Lock()
	if c.quitting || c.activeOp == "restart" {
		c.stateMu.Unlock()
		return
	}
	if c.activeCancel != nil {
		c.activeCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout())
	c.activeGen++
	gen := c.activeGen
	c.activeOp = "restart"
	c.activeCancel = cancel
	c.stateMu.Unlock()
	c.actionStarted("restart")

	go func() {
		defer cancel()
		c.opMu.Lock()
		defer c.opMu.Unlock()
		defer c.clearOp(gen)

		if ctx.Err() != nil || c.shouldSkip(gen) {
			return
		}
		if c.restartEng != nil {
			if err := c.restartEng(ctx, dir); err != nil {
				if !errors.Is(err, context.Canceled) {
					c.log("ashore: restart engine: %v\n", err)
					if !c.shouldSkip(gen) {
						c.reportError("restart", err)
					}
				}
			} else if ctx.Err() == nil && !c.shouldSkip(gen) && c.ensureCtx != nil {
				c.ensureCtx(dir)
			}
		}
		c.notify()
	}()
}

// Quit cancels any in-flight start or restart, waits for active engine work to
// finish, stops the engine, removes menu.pid, and stops the menu bar loop.
func (c *lifecycleController) Quit(dir string) {
	c.stateMu.Lock()
	if c.quitting {
		c.stateMu.Unlock()
		return
	}
	c.quitting = true
	if c.activeCancel != nil {
		c.activeCancel()
	}
	c.activeGen++
	gen := c.activeGen
	c.activeOp = "quit"
	c.activeCancel = nil
	c.stateMu.Unlock()
	c.actionStarted("quit")

	go func() {
		c.opMu.Lock()
		defer c.opMu.Unlock()
		defer c.clearOp(gen)

		if dir != "" {
			if c.stopEngine != nil {
				if err := c.stopEngine(dir); err != nil {
					c.log("ashore: stop engine: %v\n", err)
				}
			}
			if c.removePID != nil {
				c.removePID(dir)
			}
		}
		if c.stopMenu != nil {
			c.stopMenu()
		}
	}()
}
