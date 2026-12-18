// Package supervisor starts, stops, and inspects detached Ashore processes.
package supervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/dockersock"
)

const (
	readyTimeout    = 10 * time.Minute
	stopTimeout     = 45 * time.Second
	menuStopTimeout = 3 * time.Second
)

// StartOptions controls how Ashore starts.
type StartOptions struct {
	NoMenu    bool
	NoContext bool
	WithK8s   bool
	Verbose   bool
	Stdout    io.Writer
	Stderr    io.Writer
}

// StopOptions controls how Ashore stops.
type StopOptions struct {
	Force    bool
	KeepMenu bool
	Stdout   io.Writer
	Stderr   io.Writer
}

func outWriter(w io.Writer) io.Writer {
	if w != nil {
		return w
	}
	return os.Stdout
}

func errWriter(w io.Writer) io.Writer {
	if w != nil {
		return w
	}
	return os.Stderr
}

// LogOptions controls how logs are printed.
type LogOptions struct {
	Follow bool
	All    bool
	Menu   bool
	K8s    bool
	Tail   int
}

// Start launches the engine, waits until dockerd answers /_ping, configures
// the Docker context, and opens the menu bar (unless disabled).
func Start(ctx context.Context, stateDir string, opts StartOptions) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("ashore starts the engine on macOS")
	}
	cfg, err := loadAndInitConfig(stateDir)
	if err != nil {
		return err
	}
	stdout := outWriter(opts.Stdout)
	stderr := errWriter(opts.Stderr)

	alreadyRunning, pid, err := startEngine(ctx, stateDir, cfg, opts.Verbose, stdout, stderr)
	if err != nil {
		return err
	}

	var ctxInfo dockerctx.Info
	var ctxErr error
	if !opts.NoContext {
		ctxInfo, ctxErr = dockerctx.Ensure(cfg.Socket)
		if ctxErr != nil {
			if errors.Is(ctxErr, dockerctx.ErrNoDocker) {
				fmt.Fprintf(stderr, "warning: Docker CLI not found on PATH; set DOCKER_HOST=%s\n", config.DockerHost(cfg.Socket))
			} else {
				fmt.Fprintf(stderr, "warning: could not configure docker context %q: %v\n", dockerctx.ContextName, ctxErr)
			}
		}
	} else {
		ctxInfo = dockerctx.Inspect()
	}

	if cfg.MenuEnabled() && !opts.NoMenu {
		if err := ensureMenu(stateDir); err != nil {
			fmt.Fprintf(stderr, "warning: menu bar failed to start: %v\n", err)
		}
	}

	if alreadyRunning {
		fmt.Fprintf(stdout, "Ashore is already running (pid %d)\n", pid)
	} else if !opts.NoContext && ctxErr == nil {
		fmt.Fprintf(stdout, "Ashore is running (context: %s)\n", dockerctx.ContextName)
	} else {
		fmt.Fprintf(stdout, "Ashore is running (DOCKER_HOST=%s)\n", config.DockerHost(cfg.Socket))
	}

	if ctxInfo.DockerHostEnv != "" && ctxInfo.DockerHostEnv != config.DockerHost(cfg.Socket) {
		fmt.Fprintf(stderr, "warning: DOCKER_HOST=%s is set in your shell and overrides the %q context\n", ctxInfo.DockerHostEnv, dockerctx.ContextName)
		fmt.Fprintf(stderr, "         run `unset DOCKER_HOST` to use Ashore\n")
	}

	if cfg.K8s.Enabled || opts.WithK8s {
		if err := StartK8s(ctx, stateDir, K8sStartOptions{
			NoKubeconfig: opts.NoContext,
			Verbose:      opts.Verbose,
			Stdout:       stdout,
			Stderr:       stderr,
		}); err != nil {
			return err
		}
	}
	return nil
}

// EnsureEngine launches the detached engine when no live engine is recorded.
// Used by the menu bar's Start Engine action.
func EnsureEngine(ctx context.Context, stateDir string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("ashore starts the engine on macOS")
	}
	cfg, err := loadAndInitConfig(stateDir)
	if err != nil {
		return err
	}
	_, _, err = startEngine(ctx, stateDir, cfg, false, os.Stdout, os.Stderr)
	return err
}

// Restart stops Ashore (engine and menu bar) and starts it again.
func Restart(ctx context.Context, stateDir string, opts StartOptions) error {
	if err := Stop(stateDir, StopOptions{Stdout: opts.Stdout, Stderr: opts.Stderr}); err != nil {
		return err
	}
	return Start(ctx, stateDir, opts)
}

// RestartEngine restarts only the engine process, leaving the menu bar running.
// Used by the menu bar's Restart action.
func RestartEngine(ctx context.Context, stateDir string) error {
	if _, _, err := StopEngine(stateDir, false); err != nil {
		return err
	}
	return EnsureEngine(ctx, stateDir)
}

func loadAndInitConfig(stateDir string) (config.Config, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return config.Config{}, err
	}
	cfg, err := config.Load(stateDir)
	if err != nil {
		return config.Config{}, err
	}
	if err := config.SaveIfMissing(stateDir, cfg); err != nil {
		return config.Config{}, err
	}
	return cfg, nil
}

func startEngine(ctx context.Context, stateDir string, cfg config.Config, verbose bool, stdout, stderr io.Writer) (already bool, pid int, err error) {
	stdout = outWriter(stdout)
	stderr = errWriter(stderr)
	if err := ctx.Err(); err != nil {
		return false, 0, err
	}

	unlock, err := lockFile(engineLockPath(stateDir))
	if err != nil {
		return false, 0, err
	}
	if err := ctx.Err(); err != nil {
		unlock()
		return false, 0, err
	}

	if existingPID, ok := enginePID(stateDir); ok {
		unlock()
		if dockersock.Ping(cfg.Socket) {
			return true, existingPID, nil
		}
		fmt.Fprintf(stdout, "Waiting for dockerd (pid %d)...\n", existingPID)
		if err := waitReady(ctx, cfg.Socket, existingPID); err != nil {
			return false, 0, err
		}
		return true, existingPID, nil
	}

	logPath := filepath.Join(stateDir, config.LogFile)
	firstLaunch := dirEmpty(cfg.CacheDir)

	var startOff int64
	pid, startOff, err = spawn(stateDir, EngineCommand, config.LogFile, config.PidFile)
	unlock()
	if err != nil {
		return false, 0, err
	}

	if firstLaunch {
		fmt.Fprintf(stdout, "Starting Ashore (pulling %s on first launch; this may take a few minutes)...\n", cfg.Image)
	} else {
		fmt.Fprintln(stdout, "Starting Ashore...")
	}

	var (
		tailCancel context.CancelFunc
		tailDone   chan struct{}
	)
	if verbose {
		var tailCtx context.Context
		tailCtx, tailCancel = context.WithCancel(ctx)
		tailDone = make(chan struct{})
		go func() {
			defer close(tailDone)
			followFileFrom(tailCtx, logPath, startOff, stdout)
		}()
	}
	err = waitReady(ctx, cfg.Socket, pid)
	if tailCancel != nil {
		tailCancel()
		<-tailDone
	}
	if err != nil {
		terminate(pid, false)
		if u, lockErr := lockFile(engineLockPath(stateDir)); lockErr == nil {
			_ = removePIDIfMatch(pidPath(stateDir), pid)
			u()
		} else {
			_ = removePIDIfMatch(pidPath(stateDir), pid)
		}
		if !verbose && !errors.Is(err, context.Canceled) {
			if snippet := bytes.TrimSpace(lastNLines(readFromOffset(logPath, startOff), 20)); len(snippet) > 0 {
				fmt.Fprintf(stderr, "\nRecent engine log:\n%s\n\n", snippet)
			}
		}
		return false, 0, err
	}
	return false, pid, nil
}

func dirEmpty(path string) bool {
	entries, err := os.ReadDir(path)
	if err != nil {
		return true
	}
	return len(entries) == 0
}

func ensureMenu(stateDir string) error {
	unlock, err := lockFile(menuLockPath(stateDir))
	if err != nil {
		return err
	}
	if _, ok := menuPID(stateDir); ok {
		unlock()
		return nil
	}
	pid, _, err := spawn(stateDir, MenuCommand, config.MenuLogFile, config.MenuPidFile)
	unlock()
	if err != nil {
		return err
	}
	time.Sleep(400 * time.Millisecond)
	if !isMarked(pid, MenuCommand) {
		if u, lockErr := lockFile(menuLockPath(stateDir)); lockErr == nil {
			_ = removePIDIfMatch(menuPidPath(stateDir), pid)
			u()
		} else {
			_ = removePIDIfMatch(menuPidPath(stateDir), pid)
		}
		return fmt.Errorf("menu exited; see %s", filepath.Join(stateDir, config.MenuLogFile))
	}
	return nil
}

// spawn runs `ashore <command>` in its own session. The caller releases the
// process so a short-lived parent does not keep it as a zombie. It returns the
// child PID and the byte offset in the log file where this session starts
// (after any rotation).
func spawn(stateDir, command, logName, pidName string) (int, int64, error) {
	logPath := filepath.Join(stateDir, logName)
	_ = rotateLog(logPath, maxLogBytes)
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, 0, err
	}
	defer logf.Close()
	var startOff int64
	if st, err := logf.Stat(); err == nil {
		startOff = st.Size()
	}
	fmt.Fprintf(logf, "\n--- ashore %s %s ---\n", command, time.Now().Format(time.RFC3339))

	exe, err := os.Executable()
	if err != nil {
		return 0, 0, fmt.Errorf("ashore: find this executable: %w", err)
	}
	cmd := exec.Command(exe, command)
	cmd.Env = replaceEnv(os.Environ(), "ASHORE_STATE_DIR", stateDir)
	cmd.Dir = stateDir
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = detachSysProcAttr()
	if err := cmd.Start(); err != nil {
		return 0, 0, err
	}
	pid := cmd.Process.Pid
	if err := writeNamedPID(stateDir, pidName, pid); err != nil {
		_ = cmd.Process.Kill()
		return 0, 0, err
	}
	_ = cmd.Process.Release()
	return pid, startOff, nil
}

// Stop shuts down the menu bar (unless KeepMenu is set) and the engine.
func Stop(stateDir string, opts StopOptions) error {
	stdout := outWriter(opts.Stdout)
	var menuWasRunning bool
	if !opts.KeepMenu {
		var err error
		menuWasRunning, err = StopMenu(stateDir)
		if err != nil {
			return err
		}
	}
	k8sWasRunning, k8sKilled, err := StopK8sEngine(stateDir, opts.Force)
	if err != nil {
		return err
	}
	engWasRunning, killed, err := StopEngine(stateDir, opts.Force)
	if err != nil {
		return err
	}
	if !engWasRunning && !menuWasRunning && !k8sWasRunning {
		fmt.Fprintln(stdout, "Ashore is not running")
		return nil
	}
	if killed || k8sKilled {
		fmt.Fprintln(stdout, "Ashore stopped (killed)")
		return nil
	}
	fmt.Fprintln(stdout, "Ashore stopped")
	return nil
}

// StopEngine signals the engine and waits for it to exit.
func StopEngine(stateDir string, force bool) (wasRunning bool, killed bool, err error) {
	if !force {
		if _, err := os.Stat(stateDir); os.IsNotExist(err) {
			return false, false, nil
		}
		unlock, err := lockFile(engineLockPath(stateDir))
		if err != nil {
			return false, false, err
		}
		defer unlock()
	}
	pid, ok := enginePID(stateDir)
	if !ok {
		return false, false, nil
	}
	killed, err = stopPID(pid, pidPath(stateDir), stopTimeout, force)
	return true, killed, err
}

// StopMenu signals the menu bar process and waits briefly for it to exit.
func StopMenu(stateDir string) (wasRunning bool, err error) {
	if _, err := os.Stat(stateDir); os.IsNotExist(err) {
		return false, nil
	}
	unlock, err := lockFile(menuLockPath(stateDir))
	if err != nil {
		return false, err
	}
	defer unlock()
	pid, ok := menuPID(stateDir)
	if !ok {
		return false, nil
	}
	_, err = stopPID(pid, menuPidPath(stateDir), menuStopTimeout, false)
	return true, err
}

func stopPID(pid int, path string, timeout time.Duration, force bool) (killed bool, err error) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false, err
	}
	if force {
		_ = proc.Signal(syscall.SIGKILL)
		time.Sleep(200 * time.Millisecond)
		_ = removePIDIfMatch(path, pid)
		return true, nil
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil && alive(pid) {
		return false, fmt.Errorf("ashore: signal %d: %w", pid, err)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			_ = removePIDIfMatch(path, pid)
			return false, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = proc.Signal(syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	_ = removePIDIfMatch(path, pid)
	return true, nil
}

// Logs prints the engine, Kubernetes, or menu log.
func Logs(ctx context.Context, stateDir string, opts LogOptions, w io.Writer) error {
	name := config.LogFile
	if opts.Menu {
		name = config.MenuLogFile
	} else if opts.K8s {
		name = config.K8sLogFile
	}
	path := filepath.Join(stateDir, name)
	n := opts.Tail
	if opts.All {
		n = 0
	}
	var (
		endOff int64
		err    error
	)
	if n <= 0 {
		endOff, err = streamFile(path, w)
	} else {
		var data []byte
		data, endOff, err = tailFile(path, n)
		if err == nil && len(data) > 0 {
			_, err = w.Write(data)
		}
	}
	if err != nil {
		if os.IsNotExist(err) {
			if !opts.Follow {
				return fmt.Errorf("ashore: no log at %s", path)
			}
			followFileFrom(ctx, path, 0, w)
			return nil
		}
		return err
	}
	if opts.Follow {
		followFileFrom(ctx, path, endOff, w)
	}
	return nil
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

func terminate(pid int, force bool) {
	if !alive(pid) {
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if force {
		_ = proc.Signal(syscall.SIGKILL)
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
