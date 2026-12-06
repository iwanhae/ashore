// Package supervisor starts and stops the detached engine process.
package supervisor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"ashore/internal/config"
	"ashore/internal/dockersock"
)

const (
	readyTimeout = 10 * time.Minute
	stopTimeout  = 45 * time.Second
)

// Start launches `ashore engine` in its own session and waits until dockerd
// answers /_ping. The child keeps running after Start returns.
func Start(ctx context.Context, stateDir string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("ashore starts the engine on macOS in this prototype")
	}
	cfg, err := config.Load(stateDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	if err := config.SaveIfMissing(stateDir, cfg); err != nil {
		return err
	}
	if pid, ok := enginePID(stateDir); ok {
		fmt.Printf("engine: already running (pid %d)\n", pid)
		printReady(cfg)
		return nil
	}

	logPath := stateDir + string(os.PathSeparator) + config.LogFile
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fmt.Fprintf(logf, "\n--- ashore engine %s ---\n", time.Now().Format(time.RFC3339))

	exe, err := os.Executable()
	if err != nil {
		_ = logf.Close()
		return fmt.Errorf("ashore: find this executable: %w", err)
	}
	cmd := exec.Command(exe, "engine")
	cmd.Env = replaceEnv(os.Environ(), "ASHORE_STATE_DIR", stateDir)
	cmd.Dir = stateDir
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = detachSysProcAttr()
	if err := cmd.Start(); err != nil {
		_ = logf.Close()
		return err
	}
	pid := cmd.Process.Pid
	if err := writePID(stateDir, pid); err != nil {
		_ = cmd.Process.Kill()
		_ = logf.Close()
		return err
	}
	// The parent exits after readiness. Releasing the handle lets the child
	// be reparented instead of becoming a zombie of this short-lived process.
	_ = cmd.Process.Release()
	_ = logf.Close()

	fmt.Printf("starting dockerd (pid %d). the first launch pulls %s.\n", pid, cfg.Image)
	tailCtx, tailCancel := context.WithCancel(ctx)
	go followFile(tailCtx, logPath, os.Stdout)

	err = waitReady(ctx, cfg.Socket, pid)
	tailCancel()
	if err != nil {
		terminate(pid)
		_ = os.Remove(pidPath(stateDir))
		return err
	}
	fmt.Printf("engine: running (pid %d)\n", pid)
	printReady(cfg)
	return nil
}

// Stop signals the engine and waits for it to exit.
func Stop(stateDir string) error {
	pid, ok := enginePID(stateDir)
	if !ok {
		fmt.Println("engine: stopped")
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil && alive(pid) {
		return fmt.Errorf("ashore: signal %d: %w", pid, err)
	}
	deadline := time.Now().Add(stopTimeout)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			_ = os.Remove(pidPath(stateDir))
			fmt.Println("engine: stopped")
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = proc.Signal(syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	_ = os.Remove(pidPath(stateDir))
	fmt.Println("engine: stopped (killed)")
	return nil
}

// Status prints whether the engine process and the Docker API are up.
func Status(stateDir string) error {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return err
	}
	pid, ok := enginePID(stateDir)
	if !ok {
		fmt.Println("engine: stopped")
		return nil
	}
	fmt.Printf("engine: running (pid %d)\n", pid)
	if dockersock.Ping(cfg.Socket) {
		fmt.Println("api: ready")
		printReady(cfg)
		return nil
	}
	fmt.Println("api: not ready")
	fmt.Printf("socket: %s\n", cfg.Socket)
	return nil
}

// Logs prints the engine log. follow blocks until ctx is canceled, copying
// new bytes as they are written.
func Logs(ctx context.Context, stateDir string, follow bool) error {
	path := stateDir + string(os.PathSeparator) + config.LogFile
	if follow {
		followFile(ctx, path, os.Stdout)
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("ashore: no log at %s", path)
		}
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}

func waitReady(ctx context.Context, socket string, pid int) error {
	timer := time.NewTimer(readyTimeout)
	defer timer.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("ashore: dockerd did not answer /_ping within %s", readyTimeout)
		case <-tick.C:
			if !alive(pid) {
				return fmt.Errorf("ashore: engine %d exited before dockerd was ready", pid)
			}
			if dockersock.Ping(socket) {
				return nil
			}
		}
	}
}

func terminate(pid int) {
	if !alive(pid) {
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = proc.Signal(syscall.SIGKILL)
}

func printReady(cfg config.Config) {
	host := config.DockerHost(cfg.Socket)
	fmt.Printf("DOCKER_HOST=%s\n", host)
	fmt.Printf("docker context create ashore --docker host=%s\n", host)
	fmt.Printf("docker context use ashore\n")
}

func replaceEnv(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			continue
		}
		out = append(out, e)
	}
	return append(out, prefix+val)
}
