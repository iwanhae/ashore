package menu

import (
	"encoding/json"
	"fmt"
	"sync"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
)

// contextStatus is the JSON payload cached and pushed to the macOS right-click
// menu so opening the menu never blocks on the Docker CLI.
type contextStatus struct {
	Available    bool   `json:"available"`
	Active       string `json:"active,omitempty"`
	IsAshore     bool   `json:"isAshore"`
	HostOverride string `json:"hostOverride,omitempty"`
}

// contextTracker inspects and updates the "ashore" Docker CLI context off the
// AppKit main thread and publishes updated status JSON to the menu UI.
type contextTracker struct {
	opMu sync.Mutex

	mu         sync.RWMutex
	status     contextStatus
	hasStatus  bool
	refreshing bool

	loadConfig func(dir string) (config.Config, error)
	inspect    func() dockerctx.Info
	ensure     func(socket string) (dockerctx.Info, error)
	publish    func(payload string)
}

func newContextTracker(publish func(payload string)) *contextTracker {
	return &contextTracker{
		loadConfig: config.Load,
		inspect:    dockerctx.Inspect,
		ensure:     dockerctx.Ensure,
		publish:    publish,
	}
}

func statusFromInfo(info dockerctx.Info, socket string) contextStatus {
	return contextStatus{
		Available:    info.DockerAvailable,
		Active:       info.ActiveContext,
		IsAshore:     info.ActiveIsAshore(socket),
		HostOverride: info.DockerHostEnv,
	}
}

// Status returns the last cached Docker context status and whether at least one
// inspection or update has completed.
func (t *contextTracker) Status() (contextStatus, bool) {
	t.mu.RLock()
	st, ok := t.status, t.hasStatus
	t.mu.RUnlock()
	return st, ok
}

func (t *contextTracker) loadSocket(stateDir string) string {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return ""
	}
	load := t.loadConfig
	if load == nil {
		load = config.Load
	}
	cfg, err := load(dir)
	if err != nil {
		return config.Default(dir).Socket
	}
	return cfg.Socket
}

func (t *contextTracker) updateAndPublish(st contextStatus, force bool) {
	t.mu.Lock()
	changed := !t.hasStatus || t.status != st
	t.status = st
	t.hasStatus = true
	t.mu.Unlock()

	if t.publish == nil || (!force && !changed) {
		return
	}
	buf, err := json.Marshal(st)
	if err != nil {
		return
	}
	t.publish(string(buf))
}

// Refresh inspects the Docker CLI context against stateDir's configured socket,
// updates the cached status, and publishes JSON when the status is new or has
// changed.
func (t *contextTracker) Refresh(stateDir string) contextStatus {
	t.opMu.Lock()
	defer t.opMu.Unlock()

	inspect := t.inspect
	if inspect == nil {
		inspect = dockerctx.Inspect
	}
	st := statusFromInfo(inspect(), t.loadSocket(stateDir))
	t.updateAndPublish(st, false)
	return st
}

// RefreshAsync schedules a non-overlapping background Refresh so periodic
// samplers never block waiting on the Docker CLI.
func (t *contextTracker) RefreshAsync(stateDir string) {
	t.mu.Lock()
	if t.refreshing {
		t.mu.Unlock()
		return
	}
	t.refreshing = true
	t.mu.Unlock()

	go func() {
		defer func() {
			t.mu.Lock()
			t.refreshing = false
			t.mu.Unlock()
		}()
		t.Refresh(stateDir)
	}()
}

// UseAshore loads stateDir's configuration, ensures and selects the "ashore"
// Docker context for its socket, updates cached state, and publishes the new
// JSON payload.
func (t *contextTracker) UseAshore(stateDir string) error {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return fmt.Errorf("ashore: state directory is empty")
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	load := t.loadConfig
	if load == nil {
		load = config.Load
	}
	cfg, err := load(dir)
	if err != nil {
		return err
	}
	ensure := t.ensure
	if ensure == nil {
		ensure = dockerctx.Ensure
	}
	info, err := ensure(cfg.Socket)
	t.updateAndPublish(statusFromInfo(info, cfg.Socket), true)
	return err
}
