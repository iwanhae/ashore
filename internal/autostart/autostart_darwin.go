//go:build darwin

package autostart

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func defaultRunner(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// Enable writes ~/Library/LaunchAgents/io.github.iwanhae.ashore.plist and loads
// it into the user's launchd GUI domain.
func Enable(stateDir, binPath string) error {
	return (&Manager{}).Enable(stateDir, binPath)
}

// Disable unloads and removes ~/Library/LaunchAgents/io.github.iwanhae.ashore.plist.
func Disable() error {
	return (&Manager{}).Disable()
}

// Enable writes the LaunchAgent plist and bootstraps it with launchctl.
func (m *Manager) Enable(stateDir, binPath string) error {
	plistPath, err := m.resolvePlistPath()
	if err != nil {
		return err
	}
	if strings.TrimSpace(binPath) == "" {
		binPath, err = ExecutablePath()
		if err != nil {
			return err
		}
	}
	if strings.TrimSpace(stateDir) != "" {
		if err := os.MkdirAll(stateDir, 0o700); err != nil {
			return fmt.Errorf("ashore: create state directory %s: %w", stateDir, err)
		}
	}

	data, err := RenderPlist(binPath, stateDir, m.envPath())
	if err != nil {
		return err
	}

	hadPlist := fileExists(plistPath)
	if err := writeFileAtomic(plistPath, data, 0o644); err != nil {
		return fmt.Errorf("ashore: write LaunchAgent plist %s: %w", plistPath, err)
	}

	domain := m.domain()
	run := m.runner()

	if hadPlist {
		if out, err := run("launchctl", "bootout", domain, plistPath); err != nil && !isNotLoadedError(err, string(out)) {
			return fmt.Errorf("ashore: launchctl bootout %s %s: %w", domain, plistPath, formatCmdErr(err, out))
		}
	}

	out, err := run("launchctl", "bootstrap", domain, plistPath)
	if err != nil {
		if isAlreadyLoadedError(err, string(out)) {
			if hadPlist {
				return nil
			}
			// A job with this label was already loaded in launchd even though the
			// plist did not exist on disk; unload and re-bootstrap once.
			if bOut, bErr := run("launchctl", "bootout", domain, plistPath); bErr != nil && !isNotLoadedError(bErr, string(bOut)) {
				return fmt.Errorf("ashore: launchctl bootout %s %s: %w", domain, plistPath, formatCmdErr(bErr, bOut))
			}
			retryOut, retryErr := run("launchctl", "bootstrap", domain, plistPath)
			if retryErr == nil || isAlreadyLoadedError(retryErr, string(retryOut)) {
				return nil
			}
			return fmt.Errorf("ashore: launchctl bootstrap %s %s: %w", domain, plistPath, formatCmdErr(retryErr, retryOut))
		}
		return fmt.Errorf("ashore: launchctl bootstrap %s %s: %w", domain, plistPath, formatCmdErr(err, out))
	}
	return nil
}

// Disable unloads the LaunchAgent from launchd (ignoring not-loaded errors)
// and deletes the plist file.
func (m *Manager) Disable() error {
	plistPath, err := m.resolvePlistPath()
	if err != nil {
		return err
	}
	if !fileExists(plistPath) {
		return nil
	}

	domain := m.domain()
	run := m.runner()
	if out, err := run("launchctl", "bootout", domain, plistPath); err != nil && !isNotLoadedError(err, string(out)) {
		return fmt.Errorf("ashore: launchctl bootout %s %s: %w", domain, plistPath, formatCmdErr(err, out))
	}
	if err := os.Remove(plistPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("ashore: remove LaunchAgent plist %s: %w", plistPath, err)
	}
	return nil
}

func (m *Manager) resolvePlistPath() (string, error) {
	if strings.TrimSpace(m.PlistPath) != "" {
		return m.PlistPath, nil
	}
	return DefaultPlistPath()
}

func (m *Manager) runner() Runner {
	if m.Run != nil {
		return m.Run
	}
	return defaultRunner
}

func (m *Manager) envPath() string {
	if m.EnvPath != nil {
		return m.EnvPath()
	}
	return os.Getenv("PATH")
}

func (m *Manager) domain() string {
	uid := os.Getuid()
	if m.GetUID != nil {
		uid = m.GetUID()
	}
	return fmt.Sprintf("gui/%d", uid)
}

func formatCmdErr(err error, out []byte) error {
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return err
	}
	return fmt.Errorf("%s (%w)", msg, err)
}

func isNotLoadedError(err error, output string) bool {
	if err == nil {
		return false
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		if code == 3 || code == 113 {
			return true
		}
	}
	lower := strings.ToLower(output + " " + err.Error())
	for _, needle := range []string{
		"no such process",
		"could not find service",
		"not loaded",
		"no such file",
		"boot-out failed: 3",
		"boot-out failed: 5",
		"input/output error",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isAlreadyLoadedError(err error, output string) bool {
	if err == nil {
		return false
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 37 {
		return true
	}
	lower := strings.ToLower(output + " " + err.Error())
	for _, needle := range []string{
		"already loaded",
		"operation already in progress",
		"bootstrap failed: 37",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}
