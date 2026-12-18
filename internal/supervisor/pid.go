package supervisor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"ashore/internal/config"
)

const (
	// EngineCommand is the internal subcommand used to run the detached engine.
	EngineCommand = "__engine"
	// MenuCommand is the internal subcommand used to run the detached menu bar.
	MenuCommand = "__menu"
	// K8sCommand is the internal subcommand used to run the detached k3s cluster.
	K8sCommand = "__k8s"

	engineLockFile = "engine.lock"
	menuLockFile   = "menu.lock"
	k8sLockFile    = "k8s.lock"
)

func pidPath(stateDir string) string {
	return filepath.Join(stateDir, config.PidFile)
}

func menuPidPath(stateDir string) string {
	return filepath.Join(stateDir, config.MenuPidFile)
}

func k8sPidPath(stateDir string) string {
	return filepath.Join(stateDir, config.K8sPidFile)
}

func engineLockPath(stateDir string) string {
	return filepath.Join(stateDir, engineLockFile)
}

func menuLockPath(stateDir string) string {
	return filepath.Join(stateDir, menuLockFile)
}

func k8sLockPath(stateDir string) string {
	return filepath.Join(stateDir, k8sLockFile)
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

// enginePID returns the pid of a live engine process recorded in stateDir.
// A stale pid file is removed.
func enginePID(stateDir string) (int, bool) {
	return markedPID(stateDir, config.PidFile, EngineCommand)
}

// menuPID returns the pid of a live menu bar process. A stale pid file is removed.
func menuPID(stateDir string) (int, bool) {
	return markedPID(stateDir, config.MenuPidFile, MenuCommand)
}

// k8sPID returns the pid of a live Kubernetes engine process. A stale pid file is removed.
func k8sPID(stateDir string) (int, bool) {
	return markedPID(stateDir, config.K8sPidFile, K8sCommand)
}

// EnginePID is the live engine process, if the pid file still names one.
func EnginePID(stateDir string) (int, bool) { return enginePID(stateDir) }

// MenuPID is the live menu process, if the pid file still names one.
func MenuPID(stateDir string) (int, bool) { return menuPID(stateDir) }

// K8sPID is the live Kubernetes engine process, if the pid file still names one.
func K8sPID(stateDir string) (int, bool) { return k8sPID(stateDir) }

// RemovePIDIfMatch removes path only if it still records pid.
func RemovePIDIfMatch(path string, pid int) error {
	return removePIDIfMatch(path, pid)
}

func removePIDIfMatch(path string, pid int) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || got != pid {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func markedPID(stateDir, name, subcmd string) (int, bool) {
	path := filepath.Join(stateDir, name)
	pid, err := readNamedPID(stateDir, name)
	if err != nil {
		if !os.IsNotExist(err) {
			_ = os.Remove(path)
		}
		return 0, false
	}
	if !isMarked(pid, subcmd) {
		_ = removePIDIfMatch(path, pid)
		return 0, false
	}
	return pid, true
}

func isEngine(pid int) bool { return isMarked(pid, EngineCommand) }

func isMarked(pid int, subcmd string) bool {
	if !alive(pid) {
		return false
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return false
	}
	return matchesCommand(string(out), subcmd)
}

// matchesCommand reports whether a ps command line invokes an executable with
// subcmd as its trailing argument token.
func matchesCommand(cmd, subcmd string) bool {
	if subcmd == "" {
		return false
	}
	cmd = strings.TrimSpace(cmd)
	if !strings.HasSuffix(cmd, subcmd) {
		return false
	}
	prefix := cmd[:len(cmd)-len(subcmd)]
	if prefix == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(prefix)
	if !unicode.IsSpace(last) {
		return false
	}
	return strings.TrimSpace(prefix) != ""
}
