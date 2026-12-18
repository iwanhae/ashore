package menu

import (
	"context"
	"errors"
	"strings"
	"sync"
	"unicode/utf8"

	"ashore/internal/series"
)

const (
	unexpectedExitError = "Engine exited unexpectedly"
	maxErrorRunes       = 160
)

// errorTracker keeps the latest engine lifecycle failure or unexpected exit
// surfaced in the menu bar panel. It is safe for concurrent use.
type errorTracker struct {
	mu              sync.Mutex
	unexpectedMsg   string
	errMsg          string
	lastState       string
	sawRunning      bool
	intentionalStop bool
}

// ActionStart records that the user started a menu lifecycle action ("start",
// "stop", "restart", or "quit"). It clears any prior error and marks expected
// stop transitions so intentional stops are not flagged as crashes.
func (t *errorTracker) ActionStart(op string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.errMsg = ""
	switch op {
	case "stop", "quit", "restart":
		t.intentionalStop = true
	case "start":
		t.intentionalStop = false
	}
}

// RecordError stores a concise lifecycle error unless err is nil or canceled.
func (t *errorTracker) RecordError(op string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	t.RecordMessage(conciseError(op, err))
}

// RecordMessage stores a concise non-empty error message directly.
func (t *errorTracker) RecordMessage(msg string) {
	msg = sanitizeError(msg)
	if msg == "" {
		return
	}
	t.mu.Lock()
	t.errMsg = msg
	t.intentionalStop = false
	t.mu.Unlock()
}

// Clear dismisses any active error (e.g. when acknowledged).
func (t *errorTracker) Clear() {
	t.mu.Lock()
	t.errMsg = ""
	t.mu.Unlock()
}

// Current returns the active error message, or empty if none.
func (t *errorTracker) Current() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.errMsg
}

// ObserveState tracks state transitions to detect unexpected exits and
// automatic recovery, returning the active error message (if any).
func (t *errorTracker) ObserveState(state string) string {
	t.mu.Lock()
	defer t.mu.Unlock()

	prev := t.lastState
	t.lastState = state

	switch state {
	case "running":
		t.sawRunning = true
		if prev != "running" {
			t.intentionalStop = false
			t.errMsg = ""
		}
	case "starting":
		if prev == "stopped" {
			t.intentionalStop = false
			t.errMsg = ""
		}
	case "stopped":
		if t.sawRunning && !t.intentionalStop && t.errMsg == "" {
			if t.unexpectedMsg != "" {
				t.errMsg = t.unexpectedMsg
			} else {
				t.errMsg = unexpectedExitError
			}
		}
		t.sawRunning = false
		t.intentionalStop = false
	}

	return t.errMsg
}

// Observe tracks state transitions to detect unexpected exits and automatic
// recovery, and attaches any active error to the returned model.
func (t *errorTracker) Observe(model series.Model) series.Model {
	if msg := t.ObserveState(model.State); msg != "" {
		model.Error = msg
	}
	return model
}

func conciseError(op string, err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) && err.Error() == context.DeadlineExceeded.Error() {
		switch op {
		case "start":
			return "Start engine timed out"
		case "restart":
			return "Restart engine timed out"
		case "stop":
			return "Stop engine timed out"
		default:
			return "Engine operation timed out"
		}
	}
	msg := sanitizeError(err.Error())
	msg = strings.TrimPrefix(msg, "ashore: ")
	if msg == "" {
		return ""
	}
	var prefix string
	switch op {
	case "start":
		prefix = "Start failed: "
	case "stop":
		prefix = "Stop failed: "
	case "restart":
		prefix = "Restart failed: "
	}
	return truncateRunes(prefix+msg, maxErrorRunes)
}

func sanitizeError(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			return truncateRunes(line, maxErrorRunes)
		}
	}
	return ""
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:max-1]), " ") + "…"
}
