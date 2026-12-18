// Package k8s runs a single-node k3s Kubernetes cluster inside one gvx sandbox.
package k8s

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"ashore/internal/config"
	"z.gfire.dev/gvx/pkg/gvx"
	"z.gfire.dev/gvx/pkg/gvx/control"
)

const controlShutdownTimeout = 5 * time.Second

// Run pulls the k3s image if needed and blocks until k3s exits.
// Canceling ctx stops the guest. A canceled context is a clean shutdown.
func Run(ctx context.Context, stateDir string, cfg config.Config) error {
	k8sDir := config.K8sDir(stateDir)
	ctrlSock := config.K8sControlSocket(stateDir)
	for _, dir := range []string{cfg.VolumeDir, cfg.CacheDir, k8sDir, filepath.Dir(ctrlSock)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("ashore k8s: create %s: %w", dir, err)
		}
	}

	// Remove any stale kubeconfig from a previous run so readiness checks
	// wait for k3s to emit a fresh file for this boot.
	_ = os.Remove(config.K8sKubeconfigPath(stateDir))

	ep, err := control.Listen(ctrlSock, control.ListenOptions{})
	if err != nil {
		return fmt.Errorf("ashore k8s: listen control socket %s: %w", ctrlSock, err)
	}
	defer func() {
		if ep.Cleanup != nil {
			ep.Cleanup()
		}
	}()

	gcfg, err := sandboxConfig(stateDir, cfg, ep)
	if err != nil {
		_ = ep.Listener.Close()
		return err
	}

	fmt.Fprintf(os.Stderr, "ashore k8s: starting %s (port %d)\n", cfg.K8s.Image, cfg.K8s.Port)
	sb, err := gvx.New(ctx, gcfg)
	if err != nil {
		return err
	}
	defer sb.Close()

	ctrlCtx, ctrlCancel := context.WithCancel(context.Background())
	ctrlDone := make(chan struct{})
	go func() {
		defer close(ctrlDone)
		if serveErr := sb.ServeControl(ctrlCtx); serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			fmt.Fprintf(os.Stderr, "ashore k8s: control server: %v\n", serveErr)
		}
	}()

	proxyDone := make(chan struct{})
	go func() {
		defer close(proxyDone)
		port := cfg.K8s.Port
		if port <= 0 {
			port = config.DefaultK8sPort
		}
		runServiceProxy(ctrlCtx, sb.Stack(), config.K8sKubeconfigPath(stateDir), port)
	}()

	code, runErr := sb.Run(ctx)

	ctrlCancel()
	drainCtx, drainCancel := context.WithTimeout(context.Background(), controlShutdownTimeout)
	_ = sb.ShutdownControl(drainCtx)
	drainCancel()
	<-ctrlDone
	<-proxyDone

	if errors.Is(runErr, context.Canceled) {
		return nil
	}
	if runErr != nil {
		return runErr
	}
	if code != 0 {
		return fmt.Errorf("k3s exited with status %d", code)
	}
	return nil
}

func k3sServerArgs(cfg config.Config) []string {
	port := cfg.K8s.Port
	if port <= 0 {
		port = config.DefaultK8sPort
	}
	return []string{
		"server",
		"--flannel-backend=host-gw",
		"--disable=traefik,servicelb",
		"--https-listen-port=" + strconv.Itoa(port),
		"--write-kubeconfig=" + config.GuestK3sOutput + "/" + config.K8sKubeconfigFile,
		"--write-kubeconfig-mode=644",
	}
}

func sandboxConfig(stateDir string, cfg config.Config, ep *control.Endpoint) (gvx.Config, error) {
	port := cfg.K8s.Port
	if port <= 0 {
		port = config.DefaultK8sPort
	}
	mounts := []gvx.Mount{
		{
			Kind:       gvx.MountVolume,
			Driver:     gvx.DriverExt4lite,
			VolumeName: cfg.K8s.Volume,
			GuestPath:  config.GuestK3sData,
		},
		{
			Kind:      gvx.MountBind,
			HostPath:  config.K8sDir(stateDir),
			GuestPath: config.GuestK3sOutput,
		},
	}
	for _, m := range cfg.Mounts {
		if m.Guest == config.GuestK3sOutput || m.Guest == config.GuestK3sData {
			continue
		}
		mounts = append(mounts, gvx.Mount{
			Kind:      gvx.MountBind,
			HostPath:  m.Host,
			GuestPath: m.Guest,
		})
	}
	var memory int64
	if cfg.K8s.MemoryMB > 0 {
		memory = cfg.K8s.MemoryMB << 20
	}
	gcfg := gvx.Config{
		Platform:               gvx.PlatformAuto,
		NetworkMode:            gvx.NetModeNAT,
		NetRaw:                 true,
		AllowPacketSocketWrite: true,
		AllowSUID:              true,
		AutoPublishPorts:       cfg.K8s.AutoPublishEnabled(),
		OCIImage:               cfg.K8s.Image,
		OCICacheDir:            cfg.CacheDir,
		VolumeDir:              cfg.VolumeDir,
		PullPolicy:             gvx.PullMissing,
		Envv:                   []string{"IPTABLES_MODE=legacy"},
		Cmd:                    k3sServerArgs(cfg),
		Mounts:                 mounts,
		PortForwards: []gvx.PortForward{{
			HostPort:    uint16(port),
			GuestPort:   uint16(port),
			Protocol:    "tcp",
			BindAddress: "127.0.0.1",
		}},
		Name:     "ashore-k8s",
		Hostname: "ashore",
		Resources: gvx.Resources{
			MemoryBytes: memory,
		},
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Warnings: os.Stderr,
	}
	if ep != nil {
		gcfg.ControlListener = ep.Listener
		gcfg.ControlToken = ep.Token
	}
	return gcfg, nil
}
