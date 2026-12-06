package supervisor

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"ashore/internal/config"
)

func pidPath(stateDir string) string {
	return stateDir + string(os.PathSeparator) + config.PidFile
}

func writePID(stateDir string, pid int) error {
	return os.WriteFile(pidPath(stateDir), []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

func readPID(stateDir string) (int, error) {
	b, err := os.ReadFile(pidPath(stateDir))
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
	pid, err := readPID(stateDir)
	if err != nil {
		if !os.IsNotExist(err) {
			_ = os.Remove(pidPath(stateDir))
		}
		return 0, false
	}
	if !isEngine(pid) {
		_ = os.Remove(pidPath(stateDir))
		return 0, false
	}
	return pid, true
}

func isEngine(pid int) bool {
	if !alive(pid) {
		return false
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return false
	}
	cmd := string(out)
	return strings.Contains(cmd, "ashore") && strings.Contains(cmd, "engine")
}
