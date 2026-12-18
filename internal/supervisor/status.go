package supervisor

import (
	"encoding/json"
	"fmt"
	"io"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/dockersock"
	"ashore/internal/kubectx"
)

// K8sStatus summarizes the Kubernetes (k3s) cluster state.
type K8sStatus struct {
	Enabled    bool         `json:"enabled"`
	State      string       `json:"state"`
	PID        int          `json:"pid,omitempty"`
	APIReady   bool         `json:"apiReady"`
	Port       int          `json:"port"`
	Server     string       `json:"server"`
	Kubeconfig string       `json:"kubeconfig"`
	Context    kubectx.Info `json:"context"`
	MemoryMB   int64        `json:"memoryMB"`
}

// Healthy reports whether Kubernetes is running and answering /readyz.
func (k K8sStatus) Healthy() bool {
	return k.State == "running" && k.APIReady
}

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
	Kubernetes  K8sStatus      `json:"kubernetes"`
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
		Kubernetes:  inspectK8sWithConfig(stateDir, cfg),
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

// InspectK8sStatus gathers the current Kubernetes (k3s) cluster status.
func InspectK8sStatus(stateDir string) (K8sStatus, error) {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return K8sStatus{}, err
	}
	return inspectK8sWithConfig(stateDir, cfg), nil
}

func inspectK8sWithConfig(stateDir string, cfg config.Config) K8sStatus {
	kcPath := config.K8sKubeconfigPath(stateDir)
	ks := K8sStatus{
		Enabled:    cfg.K8s.Enabled,
		State:      "stopped",
		Port:       cfg.K8s.Port,
		Server:     config.K8sAPIServerURL(cfg.K8s.Port),
		Kubeconfig: kcPath,
		Context:    kubectx.Inspect(),
		MemoryMB:   cfg.K8s.MemoryMB,
	}
	if pid, ok := k8sPID(stateDir); ok {
		ks.PID = pid
		if k8sReadyCheck(kcPath, cfg.K8s.Port) {
			ks.State = "running"
			ks.APIReady = true
		} else {
			ks.State = "starting"
		}
	}
	return ks
}

// PrintK8sStatus renders Kubernetes status in human-readable form or JSON.
func PrintK8sStatus(w io.Writer, rep K8sStatus, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	stateLine := rep.State
	if rep.PID > 0 {
		stateLine = fmt.Sprintf("%s (pid %d)", rep.State, rep.PID)
	}
	fmt.Fprintf(w, "Status:     %s\n", stateLine)
	if rep.APIReady {
		fmt.Fprintf(w, "API:        ready (%s)\n", rep.Server)
	} else if rep.State == "starting" {
		fmt.Fprintf(w, "API:        not ready (%s)\n", rep.Server)
	} else {
		fmt.Fprintf(w, "API:        stopped (%s)\n", rep.Server)
	}
	fmt.Fprintf(w, "Context:    %s\n", formatKubeContextStatus(rep))
	if kubeconfigEnvOverrides(rep.Context.KubeconfigEnv, rep.Kubeconfig) {
		fmt.Fprintf(w, "Warning:    KUBECONFIG=%s may override context\n", rep.Context.KubeconfigEnv)
	}
	fmt.Fprintf(w, "Kubeconfig: %s\n", rep.Kubeconfig)
	if rep.MemoryMB > 0 {
		fmt.Fprintf(w, "Memory:     %d MB\n", rep.MemoryMB)
	} else {
		fmt.Fprintln(w, "Memory:     auto")
	}
	fmt.Fprintf(w, "Auto-start: %t (with `ashore start`)\n", rep.Enabled)
	return nil
}

func formatKubeContextStatus(rep K8sStatus) string {
	if !rep.Context.KubectlAvailable {
		return "kubectl not found"
	}
	if rep.Context.ActiveIsAshore(rep.Server) {
		return fmt.Sprintf("%s (active)", kubectx.ContextName)
	}
	if rep.Context.ActiveContext == kubectx.ContextName && rep.Context.AshoreServer != rep.Server {
		return fmt.Sprintf("%s (server mismatch: %s; run `ashore k8s use`)", kubectx.ContextName, rep.Context.AshoreServer)
	}
	if rep.Context.ActiveContext != "" {
		return fmt.Sprintf("%s (run `ashore k8s use` to switch to %s)", rep.Context.ActiveContext, kubectx.ContextName)
	}
	return "not configured (run `ashore k8s start`)"
}

func formatK8sSummary(k K8sStatus) string {
	switch k.State {
	case "running":
		if k.Context.ActiveIsAshore(k.Server) {
			return fmt.Sprintf("running (pid %d, %s, context: %s)", k.PID, k.Server, kubectx.ContextName)
		}
		return fmt.Sprintf("running (pid %d, %s)", k.PID, k.Server)
	case "starting":
		return fmt.Sprintf("starting (pid %d)", k.PID)
	default:
		if k.Enabled {
			return "stopped (enabled)"
		}
		return "stopped (run `ashore k8s start`)"
	}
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
	fmt.Fprintf(w, "K8s:      %s\n", formatK8sSummary(rep.Kubernetes))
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
