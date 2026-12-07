// Package dockerctx inspects and manages the "ashore" Docker CLI context.
package dockerctx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"ashore/internal/config"
)

// ContextName is the Docker CLI context created and selected by Ashore.
const ContextName = "ashore"

// ErrNoDocker reports that the Docker CLI is not installed on PATH.
var ErrNoDocker = errors.New("docker CLI not found on PATH")

// Info describes the current Docker CLI context state.
type Info struct {
	DockerAvailable bool   `json:"dockerAvailable"`
	DockerPath      string `json:"dockerPath,omitempty"`
	ActiveContext   string `json:"activeContext,omitempty"`
	AshoreExists    bool   `json:"ashoreExists"`
	AshoreHost      string `json:"ashoreHost,omitempty"`
	DockerHostEnv   string `json:"dockerHostEnv,omitempty"`
}

// ActiveIsAshore reports whether the Docker CLI is pointing at Ashore's socket
// (ignoring DOCKER_HOST overrides, which callers check via DockerHostEnv).
func (i Info) ActiveIsAshore(socket string) bool {
	if !i.DockerAvailable || !i.AshoreExists || i.ActiveContext != ContextName {
		return false
	}
	if socket == "" {
		return true
	}
	return i.AshoreHost == config.DockerHost(socket)
}

var (
	lookDocker = func() (string, error) { return exec.LookPath("docker") }
	runDocker  = defaultRunDocker
	envLookup  = os.Getenv
)

func defaultRunDocker(args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	// Clear DOCKER_HOST so context commands inspect/update the real context
	// store rather than complaining or targeting an overridden daemon.
	cmd.Env = withoutEnv(os.Environ(), "DOCKER_HOST")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if msg != "" {
			return "", fmt.Errorf("docker %s: %s", strings.Join(args, " "), msg)
		}
		return "", fmt.Errorf("docker %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out.String()), nil
}

func withoutEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Inspect returns the current Docker CLI and "ashore" context state.
func Inspect() Info {
	info := Info{
		DockerHostEnv: strings.TrimSpace(envLookup("DOCKER_HOST")),
	}
	path, err := lookDocker()
	if err != nil {
		return info
	}
	info.DockerAvailable = true
	info.DockerPath = path

	if active, err := runDocker("context", "show"); err == nil {
		info.ActiveContext = active
	}
	if host, err := runDocker("context", "inspect", ContextName, "--format", "{{.Endpoints.docker.Host}}"); err == nil {
		info.AshoreExists = true
		info.AshoreHost = host
	}
	return info
}

// Ensure creates or updates the "ashore" context for socket and selects it.
func Ensure(socket string) (Info, error) {
	info := Inspect()
	if !info.DockerAvailable {
		return info, ErrNoDocker
	}
	wantHost := config.DockerHost(socket)
	switch {
	case !info.AshoreExists:
		if _, err := runDocker("context", "create", ContextName, "--description", "Ashore Docker Engine", "--docker", "host="+wantHost); err != nil {
			return info, err
		}
	case info.AshoreHost != wantHost:
		if _, err := runDocker("context", "update", ContextName, "--docker", "host="+wantHost); err != nil {
			return info, err
		}
	}
	if info.ActiveContext != ContextName {
		if _, err := runDocker("context", "use", ContextName); err != nil {
			return info, err
		}
	}
	info.AshoreExists = true
	info.AshoreHost = wantHost
	info.ActiveContext = ContextName
	return info, nil
}

// Remove deletes the "ashore" Docker context if it exists, switching back to
// "default" first when "ashore" is currently active.
func Remove() error {
	info := Inspect()
	if !info.DockerAvailable || !info.AshoreExists {
		return nil
	}
	if info.ActiveContext == ContextName {
		_, _ = runDocker("context", "use", "default")
	}
	_, err := runDocker("context", "rm", "-f", ContextName)
	return err
}
