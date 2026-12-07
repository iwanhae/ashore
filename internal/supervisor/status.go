package supervisor

import (
	"encoding/json"
	"fmt"
	"io"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/dockersock"
)

// StatusReport summarizes Ashore's runtime and configuration state.
type StatusReport struct {
	State       string         `json:"state"`
	EnginePID   int            `json:"enginePid,omitempty"`
	APIReady    bool           `json:"apiReady"`
	Socket      string         `json:"socket"`
	Context     dockerctx.Info `json:"context"`
	MemoryMB    int64          `json:"memoryMB"`
	Mounts      []config.Bind  `json:"mounts,omitempty"`
	MenuState   string         `json:"menuState"`
	MenuPID     int            `json:"menuPid,omitempty"`
	MenuEnabled bool           `json:"menuEnabled"`
}

// Healthy reports whether the engine is running and answering /_ping.
func (r StatusReport) Healthy() bool {
	return r.State == "running" && r.APIReady
}

// InspectStatus gathers the current engine, menu bar, Docker API, and context status.
func InspectStatus(stateDir string) (StatusReport, error) {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return StatusReport{}, err
	}
	rep := StatusReport{
		State:       "stopped",
		Socket:      cfg.Socket,
		Context:     dockerctx.Inspect(),
		MemoryMB:    cfg.MemoryMB,
		Mounts:      cfg.Mounts,
		MenuState:   "stopped",
		MenuEnabled: cfg.MenuEnabled(),
	}
	if pid, ok := menuPID(stateDir); ok {
		rep.MenuState = "running"
		rep.MenuPID = pid
	}
	if pid, ok := enginePID(stateDir); ok {
		rep.EnginePID = pid
		if dockersock.Ping(cfg.Socket) {
			rep.State = "running"
			rep.APIReady = true
		} else {
			rep.State = "starting"
		}
	} else if dockersock.Ping(cfg.Socket) {
		rep.State = "running"
		rep.APIReady = true
	}
	return rep, nil
}

// PrintStatus renders rep to w in human-readable form or JSON.
func PrintStatus(w io.Writer, rep StatusReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	stateLine := rep.State
	if rep.EnginePID > 0 {
		stateLine = fmt.Sprintf("%s (pid %d)", rep.State, rep.EnginePID)
	}
	fmt.Fprintf(w, "Status:   %s\n", stateLine)

	if rep.APIReady {
		fmt.Fprintf(w, "API:      ready (%s)\n", config.DockerHost(rep.Socket))
	} else if rep.State == "starting" {
		fmt.Fprintf(w, "API:      not ready (%s)\n", rep.Socket)
	} else {
		fmt.Fprintf(w, "API:      stopped (%s)\n", rep.Socket)
	}

	fmt.Fprintf(w, "Context:  %s\n", formatContextStatus(rep))
	if rep.Context.DockerHostEnv != "" && rep.Context.DockerHostEnv != config.DockerHost(rep.Socket) {
		fmt.Fprintf(w, "Warning:  DOCKER_HOST=%s overrides context (run `unset DOCKER_HOST`)\n", rep.Context.DockerHostEnv)
	}

	if rep.MemoryMB > 0 {
		fmt.Fprintf(w, "Memory:   %d MB\n", rep.MemoryMB)
	} else {
		fmt.Fprintln(w, "Memory:   auto")
	}

	if len(rep.Mounts) == 0 {
		fmt.Fprintln(w, "Mounts:   none (run `ashore mount add <dir>`)")
	} else {
		for i, m := range rep.Mounts {
			prefix := "Mounts:   "
			if i > 0 {
				prefix = "          "
			}
			if m.Host == m.Guest {
				fmt.Fprintf(w, "%s%s\n", prefix, m.Host)
			} else {
				fmt.Fprintf(w, "%s%s -> %s\n", prefix, m.Host, m.Guest)
			}
		}
	}

	menuLine := rep.MenuState
	if rep.MenuPID > 0 {
		menuLine = fmt.Sprintf("%s (pid %d)", rep.MenuState, rep.MenuPID)
	} else if !rep.MenuEnabled {
		menuLine = "disabled"
	}
	fmt.Fprintf(w, "Menu bar: %s\n", menuLine)
	return nil
}

func formatContextStatus(rep StatusReport) string {
	if !rep.Context.DockerAvailable {
		return "docker CLI not found"
	}
	wantHost := config.DockerHost(rep.Socket)
	if rep.Context.ActiveIsAshore(rep.Socket) {
		return fmt.Sprintf("%s (active)", dockerctx.ContextName)
	}
	if rep.Context.ActiveContext == dockerctx.ContextName && rep.Context.AshoreHost != wantHost {
		return fmt.Sprintf("%s (endpoint mismatch: %s; run `ashore use`)", dockerctx.ContextName, rep.Context.AshoreHost)
	}
	if rep.Context.ActiveContext != "" {
		return fmt.Sprintf("%s (run `ashore use` to switch to %s)", rep.Context.ActiveContext, dockerctx.ContextName)
	}
	return fmt.Sprintf("not configured (run `ashore use`)")
}
