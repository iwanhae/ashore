package engine

import (
	"path/filepath"
	"reflect"
	"testing"

	"ashore/internal/config"
	"z.gfire.dev/gvx/pkg/gvx"
)

func TestSandboxConfigKeepsImageEntrypoint(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.Mounts = []config.Bind{{Host: dir, Guest: dir}}
	cfg.MemoryMB = 2048

	got, err := sandboxConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Argv) != 0 {
		t.Fatalf("Argv = %q, want the image entrypoint preserved", got.Argv)
	}
	if !reflect.DeepEqual(got.Cmd, []string{"dockerd"}) {
		t.Fatalf("Cmd = %q", got.Cmd)
	}
	if got.OCIImage != config.DefaultImage || got.PullPolicy != gvx.PullMissing {
		t.Fatalf("image = %s policy = %s", got.OCIImage, got.PullPolicy)
	}
	if !got.NetRaw || !got.AllowPacketSocketWrite || !got.AllowSUID || !got.AutoPublishPorts {
		t.Fatalf("privileges = netRaw %v packet %v suid %v publish %v",
			got.NetRaw, got.AllowPacketSocketWrite, got.AllowSUID, got.AutoPublishPorts)
	}
	if got.NetworkMode != gvx.NetModeNAT || got.Platform != gvx.PlatformAuto {
		t.Fatalf("platform %s network %s", got.Platform, got.NetworkMode)
	}
	if got.Resources.MemoryBytes != 2048<<20 {
		t.Fatalf("memory = %d", got.Resources.MemoryBytes)
	}
	if len(got.PortForwards) != 1 {
		t.Fatalf("forwards = %+v", got.PortForwards)
	}
	pf := got.PortForwards[0]
	if pf.HostSocket != cfg.Socket || pf.GuestSocket != config.GuestDockerSock || pf.Protocol != "unix" {
		t.Fatalf("forward = %+v", pf)
	}
	if len(got.Mounts) != 2 {
		t.Fatalf("mounts = %+v", got.Mounts)
	}
	vol := got.Mounts[0]
	if vol.Kind != gvx.MountVolume || vol.VolumeName != config.DefaultVolume || vol.GuestPath != config.GuestDockerData {
		t.Fatalf("volume mount = %+v", vol)
	}
	bind := got.Mounts[1]
	if bind.Kind != gvx.MountBind || bind.HostPath != dir || bind.GuestPath != dir {
		t.Fatalf("bind mount = %+v", bind)
	}
	if got.VolumeDir != filepath.Join(dir, "volumes") || got.OCICacheDir != filepath.Join(dir, "cache") {
		t.Fatalf("volume dir %s cache %s", got.VolumeDir, got.OCICacheDir)
	}
}
