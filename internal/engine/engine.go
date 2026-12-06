// Package engine runs dockerd inside one gvx sandbox.
package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"ashore/internal/config"
	"z.gfire.dev/gvx/pkg/gvx"
)

// Run pulls the engine image if needed and blocks until dockerd exits.
// Canceling ctx stops the guest. A canceled context is a clean shutdown.
func Run(ctx context.Context, cfg config.Config) error {
	gcfg, err := sandboxConfig(cfg)
	if err != nil {
		return err
	}
	for _, dir := range []string{filepath.Dir(cfg.Socket), cfg.VolumeDir, cfg.CacheDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("ashore: create %s: %w", dir, err)
		}
	}
	fmt.Fprintf(os.Stderr, "ashore engine: starting %s\n", cfg.Image)
	sb, err := gvx.New(ctx, gcfg)
	if err != nil {
		return err
	}
	defer sb.Close()
	code, err := sb.Run(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("dockerd exited with status %d", code)
	}
	return nil
}

func sandboxConfig(cfg config.Config) (gvx.Config, error) {
	mounts := []gvx.Mount{{
		Kind:       gvx.MountVolume,
		Driver:     gvx.DriverExt4lite,
		VolumeName: cfg.Volume,
		GuestPath:  config.GuestDockerData,
	}}
	for _, m := range cfg.Mounts {
		mounts = append(mounts, gvx.Mount{
			Kind:      gvx.MountBind,
			HostPath:  m.Host,
			GuestPath: m.Guest,
		})
	}
	var memory int64
	if cfg.MemoryMB > 0 {
		memory = cfg.MemoryMB << 20
	}
	return gvx.Config{
		Platform:               gvx.PlatformAuto,
		NetworkMode:            gvx.NetModeNAT,
		NetRaw:                 true,
		AllowPacketSocketWrite: true,
		AllowSUID:              true,
		AutoPublishPorts:       cfg.AutoPublish,
		OCIImage:               cfg.Image,
		OCICacheDir:            cfg.CacheDir,
		VolumeDir:              cfg.VolumeDir,
		PullPolicy:             gvx.PullMissing,
		Cmd:                    []string{"dockerd"},
		Mounts:                 mounts,
		PortForwards: []gvx.PortForward{{
			HostSocket:  cfg.Socket,
			GuestSocket: config.GuestDockerSock,
			Protocol:    "unix",
		}},
		Name:     "ashore",
		Hostname: "ashore",
		Resources: gvx.Resources{
			MemoryBytes: memory,
		},
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Warnings: os.Stderr,
	}, nil
}
