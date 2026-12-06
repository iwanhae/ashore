package supervisor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"ashore/internal/config"
)

func pidPath(stateDir string) string {
	return filepath.Join(stateDir, config.PidFile)
}

func writePID(stateDir string, pid int) error {
	return writeNamedPID(stateDir, config.PidFile, pid)
}

func writeNamedPID(stateDir, name string, pid int) error {
	return os.WriteFile(filepath.Join(stateDir, name), []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

func readPID(stateDir string) (int, error) {
	return readNamedPID(stateDir, config.PidFile)
}

func readNamedPID(stateDir, name string) (int, error) {
	b, err := os.ReadFile(filepath.Join(stateDir, name))
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("ashore: pid file contains %q", strings.TrimSpace(string(b)))
	}
	return pid, nil
}

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil
}

// enginePID returns the pid of a live `ashore engine` process recorded in the
// state directory. A stale pid file is removed.
func enginePID(stateDir string) (int, bool) {
	return markedPID(stateDir, config.PidFile, "engine")
}

// menuPID returns the pid of a live `ashore menu` process. A stale pid file
// is removed.
func menuPID(stateDir string) (int, bool) {
	return markedPID(stateDir, config.MenuPidFile, "menu")
}

// EnginePID is the live engine process, if the pid file still names one.
func EnginePID(stateDir string) (int, bool) { return enginePID(stateDir) }

// MenuPID is the live menu process, if the pid file still names one.
func MenuPID(stateDir string) (int, bool) { return menuPID(stateDir) }

func markedPID(stateDir, name, marker string) (int, bool) {
	path := filepath.Join(stateDir, name)
	pid, err := readNamedPID(stateDir, name)
	if err != nil {
		if !os.IsNotExist(err) {
			_ = os.Remove(path)
		}
		return 0, false
	}
	if !isMarked(pid, marker) {
		_ = os.Remove(path)
		return 0, false
	}
	return pid, true
}

func isEngine(pid int) bool { return isMarked(pid, "engine") }

func isMarked(pid int, marker string) bool {
	if !alive(pid) {
		return false
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return false
	}
	cmd := string(out)
	return strings.Contains(cmd, "ashore") && strings.Contains(cmd, marker)
}
