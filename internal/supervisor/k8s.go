package supervisor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ashore/internal/config"
	"ashore/internal/dockersock"
	"ashore/internal/k8s"
	"ashore/internal/kubectx"
)

const k8sReadyTimeout = 10 * time.Minute

var (
	k8sReadyCheck = k8s.Ready
	k8sPortInUse  = k8s.PortInUse
	kubectxRemove = kubectx.Remove
)

// K8sStartOptions controls how the Kubernetes cluster starts.
type K8sStartOptions struct {
	NoKubeconfig bool
	Verbose      bool
	Stdout       io.Writer
	Stderr       io.Writer
}

// K8sStopOptions controls how the Kubernetes cluster stops.
type K8sStopOptions struct {
	Force  bool
	Stdout io.Writer
	Stderr io.Writer
}

// K8sResetOptions controls what ResetK8s removes.
type K8sResetOptions struct {
	Yes bool
}

// StartK8s launches the detached k3s sandbox, waits until /readyz answers 200,
// and configures the "ashore" kubectl context (unless NoKubeconfig is set).
func StartK8s(ctx context.Context, stateDir string, opts K8sStartOptions) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("ashore starts Kubernetes on macOS")
	}
	cfg, err := loadAndInitConfig(stateDir)
	if err != nil {
		return err
	}
	stdout := outWriter(opts.Stdout)
	stderr := errWriter(opts.Stderr)

	alreadyRunning, pid, err := startK8sEngine(ctx, stateDir, cfg, opts.Verbose, stdout, stderr)
	if err != nil {
		return err
	}

	kcPath := config.K8sKubeconfigPath(stateDir)
	serverURL := config.K8sAPIServerURL(cfg.K8s.Port)

	var ctxInfo kubectx.Info
	var ctxErr error
	if !opts.NoKubeconfig {
		ctxInfo, ctxErr = kubectx.Ensure(kcPath, serverURL)
		if ctxErr != nil {
			if errors.Is(ctxErr, kubectx.ErrNoKubectl) {
				fmt.Fprintf(stderr, "warning: kubectl not found on PATH; set KUBECONFIG=%s\n", kcPath)
			} else {
				fmt.Fprintf(stderr, "warning: could not configure kubectl context %q: %v\n", kubectx.ContextName, ctxErr)
			}
		}
	} else {
		ctxInfo = kubectx.Inspect()
	}

	if alreadyRunning {
		fmt.Fprintf(stdout, "Kubernetes is already running (pid %d, %s)\n", pid, serverURL)
	} else if !opts.NoKubeconfig && ctxErr == nil {
		fmt.Fprintf(stdout, "Kubernetes is running (context: %s, %s)\n", kubectx.ContextName, serverURL)
	} else {
		fmt.Fprintf(stdout, "Kubernetes is running (KUBECONFIG=%s)\n", kcPath)
	}

	if kubeconfigEnvOverrides(ctxInfo.KubeconfigEnv, kcPath) {
		fmt.Fprintf(stderr, "warning: KUBECONFIG=%s is set in your shell and may override the %q context\n", ctxInfo.KubeconfigEnv, kubectx.ContextName)
		fmt.Fprintf(stderr, "         run `unset KUBECONFIG` or `export KUBECONFIG=%s`\n", kcPath)
	}
	return nil
}

// EnsureK8s launches the detached Kubernetes engine when no live process is recorded.
// Used by the menu bar's Start Kubernetes action.
func EnsureK8s(ctx context.Context, stateDir string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("ashore starts Kubernetes on macOS")
	}
	cfg, err := loadAndInitConfig(stateDir)
	if err != nil {
		return err
	}
	_, _, err = startK8sEngine(ctx, stateDir, cfg, false, os.Stdout, os.Stderr)
	if err != nil {
		return err
	}
	_, _ = kubectx.Ensure(config.K8sKubeconfigPath(stateDir), config.K8sAPIServerURL(cfg.K8s.Port))
	return nil
}

// RestartK8s stops and starts the Kubernetes cluster.
func RestartK8s(ctx context.Context, stateDir string, opts K8sStartOptions) error {
	if err := StopK8s(stateDir, K8sStopOptions{Stdout: opts.Stdout, Stderr: opts.Stderr}); err != nil {
		return err
	}
	return StartK8s(ctx, stateDir, opts)
}

// RestartK8sEngine restarts the Kubernetes engine process without stdout chatter.
func RestartK8sEngine(ctx context.Context, stateDir string) error {
	if _, _, err := StopK8sEngine(stateDir, false); err != nil {
		return err
	}
	return EnsureK8s(ctx, stateDir)
}

func startK8sEngine(ctx context.Context, stateDir string, cfg config.Config, verbose bool, stdout, stderr io.Writer) (already bool, pid int, err error) {
	stdout = outWriter(stdout)
	stderr = errWriter(stderr)
	if err := ctx.Err(); err != nil {
		return false, 0, err
	}

	unlock, err := lockFile(k8sLockPath(stateDir))
	if err != nil {
		return false, 0, err
	}
	if err := ctx.Err(); err != nil {
		unlock()
		return false, 0, err
	}

	kcPath := config.K8sKubeconfigPath(stateDir)
	if existingPID, ok := k8sPID(stateDir); ok {
		unlock()
		if k8sReadyCheck(kcPath, cfg.K8s.Port) {
			return true, existingPID, nil
		}
		fmt.Fprintf(stdout, "Waiting for Kubernetes (pid %d)...\n", existingPID)
		if err := waitK8sReady(ctx, kcPath, cfg.K8s.Port, existingPID); err != nil {
			return false, 0, err
		}
		return true, existingPID, nil
	}

	if k8sPortInUse(cfg.K8s.Port) {
		unlock()
		return false, 0, fmt.Errorf("ashore k8s: port %d is already in use on 127.0.0.1 (change with `ashore config set k8s.port <port>`)", cfg.K8s.Port)
	}

	logPath := filepath.Join(stateDir, config.K8sLogFile)
	volPath := filepath.Join(cfg.VolumeDir, cfg.K8s.Volume+".ext4")
	_, volErr := os.Stat(volPath)
	firstLaunch := os.IsNotExist(volErr)

	var startOff int64
	pid, startOff, err = spawn(stateDir, K8sCommand, config.K8sLogFile, config.K8sPidFile)
	unlock()
	if err != nil {
		return false, 0, err
	}

	if firstLaunch {
		fmt.Fprintf(stdout, "Starting Kubernetes (pulling %s and initializing cluster; this may take 1-2 minutes)...\n", cfg.K8s.Image)
	} else {
		fmt.Fprintln(stdout, "Starting Kubernetes...")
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

	err = waitK8sReady(ctx, kcPath, cfg.K8s.Port, pid)
	if tailCancel != nil {
		tailCancel()
		<-tailDone
	}
	if err != nil {
		terminate(pid, false)
		if u, lockErr := lockFile(k8sLockPath(stateDir)); lockErr == nil {
			_ = removePIDIfMatch(k8sPidPath(stateDir), pid)
			u()
		} else {
			_ = removePIDIfMatch(k8sPidPath(stateDir), pid)
		}
		if !verbose && !errors.Is(err, context.Canceled) {
			if snippet := bytes.TrimSpace(lastNLines(readFromOffset(logPath, startOff), 20)); len(snippet) > 0 {
				fmt.Fprintf(stderr, "\nRecent Kubernetes log:\n%s\n\n", snippet)
			}
		}
		return false, 0, err
	}
	return false, pid, nil
}

// StopK8s shuts down the Kubernetes cluster.
func StopK8s(stateDir string, opts K8sStopOptions) error {
	stdout := outWriter(opts.Stdout)
	wasRunning, killed, err := StopK8sEngine(stateDir, opts.Force)
	if err != nil {
		return err
	}
	if !wasRunning {
		fmt.Fprintln(stdout, "Kubernetes is not running")
		return nil
	}
	if killed {
		fmt.Fprintln(stdout, "Kubernetes stopped (killed)")
		return nil
	}
	fmt.Fprintln(stdout, "Kubernetes stopped")
	return nil
}

// StopK8sEngine signals the Kubernetes engine and waits for it to exit.
func StopK8sEngine(stateDir string, force bool) (wasRunning bool, killed bool, err error) {
	if !force {
		if _, err := os.Stat(stateDir); os.IsNotExist(err) {
			return false, false, nil
		}
		unlock, err := lockFile(k8sLockPath(stateDir))
		if err != nil {
			return false, false, err
		}
		defer unlock()
	}
	pid, ok := k8sPID(stateDir)
	if !ok {
		return false, false, nil
	}
	killed, err = stopPID(pid, k8sPidPath(stateDir), stopTimeout, force)
	_ = os.Remove(config.K8sControlSocket(stateDir))
	return true, killed, err
}

// ResetK8s stops Kubernetes and removes only Kubernetes state (its ext4 volume,
// kubeconfig directory, and "ashore" kubectl context), leaving Docker intact.
func ResetK8s(stateDir string, opts K8sResetOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	stdout = outWriter(stdout)
	stderr = errWriter(stderr)
	cfg, err := config.Load(stateDir)
	if err != nil {
		cfg = config.Default(stateDir)
	}

	volPath := filepath.Join(cfg.VolumeDir, cfg.K8s.Volume+".ext4")
	k8sDir := config.K8sDir(stateDir)
	items := []string{
		fmt.Sprintf("Kubernetes volume: %s (all pods, cluster state, and k3s images)", volPath),
		fmt.Sprintf("Kubernetes state:  %s", k8sDir),
		fmt.Sprintf("Kube context:      %s", kubectx.ContextName),
	}

	if !opts.Yes {
		fmt.Fprintln(stdout, "This will stop Kubernetes and delete:")
		for _, item := range items {
			fmt.Fprintf(stdout, "  - %s\n", item)
		}
		fmt.Fprint(stdout, "Proceed? [y/N]: ")
		reader := bufio.NewReader(stdin)
		line, readErr := reader.ReadString('\n')
		if readErr != nil && len(line) == 0 {
			return fmt.Errorf("ashore k8s reset: canceled (pass -y to skip confirmation)")
		}
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(stdout, "Canceled.")
			return nil
		}
	}

	if err := StopK8s(stateDir, K8sStopOptions{Stdout: stdout, Stderr: stderr}); err != nil {
		return err
	}

	if err := kubectxRemove(); err != nil {
		fmt.Fprintf(stderr, "warning: could not remove kubectl context %q: %v\n", kubectx.ContextName, err)
	}
	if err := os.Remove(volPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("ashore k8s reset: remove %s: %w", volPath, err)
	}
	if err := os.RemoveAll(k8sDir); err != nil {
		return fmt.Errorf("ashore k8s reset: remove %s: %w", k8sDir, err)
	}
	fmt.Fprintln(stdout, "Kubernetes reset complete.")
	return nil
}

// LoadK8sImage streams an image from Ashore's Docker engine into k3s's containerd.
func LoadK8sImage(ctx context.Context, stateDir, image string, stdout, stderr io.Writer) error {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return err
	}
	if !dockersock.Ping(cfg.Socket) {
		return fmt.Errorf("ashore k8s load: Ashore Docker engine is not running (run `ashore start`)")
	}
	if _, ok := k8sPID(stateDir); !ok {
		return fmt.Errorf("ashore k8s load: Kubernetes is not running (run `ashore k8s start`)")
	}
	return k8s.LoadImage(ctx, cfg.Socket, config.K8sControlSocket(stateDir), image, outWriter(stdout), errWriter(stderr))
}

func waitK8sReady(ctx context.Context, kubeconfigPath string, port, pid int) error {
	timer := time.NewTimer(k8sReadyTimeout)
	defer timer.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("ashore k8s: API server did not answer /readyz within %s", k8sReadyTimeout)
		case <-tick.C:
			if !alive(pid) {
				return fmt.Errorf("ashore k8s: k3s process %d exited before API server was ready", pid)
			}
			if k8sReadyCheck(kubeconfigPath, port) {
				return nil
			}
		}
	}
}

func kubeconfigEnvOverrides(envVal, k3sKubeconfig string) bool {
	if strings.TrimSpace(envVal) == "" {
		return false
	}
	defaultKC, _ := kubectx.DefaultKubeconfigPath()
	for _, p := range filepath.SplitList(envVal) {
		cleaned := filepath.Clean(strings.TrimSpace(p))
		if cleaned == filepath.Clean(k3sKubeconfig) || (defaultKC != "" && cleaned == filepath.Clean(defaultKC)) {
			return false
		}
	}
	return true
}
