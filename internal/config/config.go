// Package config reads Ashore's on-disk settings.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// DirName is the state directory under the user's home.
	DirName = ".ashore"
	// FileName is the config file inside the state directory.
	FileName = "config.json"
	// PidFile records the engine process id.
	PidFile = "engine.pid"
	// LogFile is the engine's stdout and stderr.
	LogFile = "engine.log"
	// MenuPidFile records the menu bar process id.
	MenuPidFile = "menu.pid"
	// MenuLogFile is the menu process stdout and stderr.
	MenuLogFile = "menu.log"

	// DefaultImage is the guest that runs dockerd.
	DefaultImage = "docker:dind"
	// DefaultVolume is the ext4 volume mounted at /var/lib/docker.
	DefaultVolume = "docker"

	// GuestDockerSock is dockerd's socket inside the sandbox.
	GuestDockerSock = "/var/run/docker.sock"
	// GuestDockerData is dockerd's data directory inside the sandbox.
	GuestDockerData = "/var/lib/docker"
)

// maxSocketPath is len(sockaddr_un.sun_path)-1 on Darwin.
const maxSocketPath = 103

var volumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// Bind is one host directory exposed inside the sandbox.
type Bind struct {
	Host  string `json:"host"`
	Guest string `json:"guest,omitempty"`
}

// Config is the engine configuration.
type Config struct {
	Socket      string `json:"socket"`
	Image       string `json:"image"`
	Volume      string `json:"volume"`
	VolumeDir   string `json:"volumeDir"`
	CacheDir    string `json:"cacheDir"`
	MemoryMB    int64  `json:"memoryMB,omitempty"`
	AutoPublish bool   `json:"autoPublish"`
	Mounts      []Bind `json:"mounts,omitempty"`
}

// StateDir returns ASHORE_STATE_DIR, or ~/.ashore.
func StateDir() (string, error) {
	if d := strings.TrimSpace(os.Getenv("ASHORE_STATE_DIR")); d != "" {
		abs, err := filepath.Abs(d)
		if err != nil {
			return "", fmt.Errorf("ashore: resolve ASHORE_STATE_DIR: %w", err)
		}
		return abs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("ashore: locate the home directory: %w", err)
	}
	return filepath.Join(home, DirName), nil
}

// Default returns the configuration used when config.json is absent.
func Default(stateDir string) Config {
	return Config{
		Socket:      filepath.Join(stateDir, "docker.sock"),
		Image:       DefaultImage,
		Volume:      DefaultVolume,
		VolumeDir:   filepath.Join(stateDir, "volumes"),
		CacheDir:    filepath.Join(stateDir, "cache"),
		AutoPublish: true,
	}
}

// Load reads config.json from stateDir. A missing file returns Default.
func Load(stateDir string) (Config, error) {
	cfg := Default(stateDir)
	path := filepath.Join(stateDir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if err := cfg.normalize(stateDir); err != nil {
				return Config{}, err
			}
			return cfg, nil
		}
		return Config{}, fmt.Errorf("ashore: read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("ashore: parse %s: %w", path, err)
	}
	cfg.fillBlanks(stateDir)
	if err := cfg.normalize(stateDir); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// SaveIfMissing writes cfg when config.json does not exist yet.
func SaveIfMissing(stateDir string, cfg Config) error {
	path := filepath.Join(stateDir, FileName)
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

// DockerHost is the DOCKER_HOST value for socket.
func DockerHost(socket string) string {
	return "unix://" + socket
}

func (c *Config) fillBlanks(stateDir string) {
	base := Default(stateDir)
	if strings.TrimSpace(c.Socket) == "" {
		c.Socket = base.Socket
	}
	if strings.TrimSpace(c.Image) == "" {
		c.Image = base.Image
	}
	if strings.TrimSpace(c.Volume) == "" {
		c.Volume = base.Volume
	}
	if strings.TrimSpace(c.VolumeDir) == "" {
		c.VolumeDir = base.VolumeDir
	}
	if strings.TrimSpace(c.CacheDir) == "" {
		c.CacheDir = base.CacheDir
	}
}

func (c *Config) normalize(stateDir string) error {
	var err error
	if c.Socket, err = expandUnder(stateDir, c.Socket); err != nil {
		return err
	}
	if c.VolumeDir, err = expandUnder(stateDir, c.VolumeDir); err != nil {
		return err
	}
	if c.CacheDir, err = expandUnder(stateDir, c.CacheDir); err != nil {
		return err
	}
	if strings.TrimSpace(c.Image) == "" {
		return fmt.Errorf("ashore: image is empty")
	}
	if !volumeName.MatchString(c.Volume) {
		return fmt.Errorf("ashore: volume name %q must match [a-zA-Z0-9][a-zA-Z0-9_.-]*", c.Volume)
	}
	if c.MemoryMB < 0 {
		return fmt.Errorf("ashore: memoryMB must be zero or positive")
	}
	if len(c.Socket) > maxSocketPath {
		return fmt.Errorf("ashore: socket path is %d bytes; macOS allows %d", len(c.Socket), maxSocketPath)
	}
	for i := range c.Mounts {
		m := &c.Mounts[i]
		host, err := expandHome(m.Host)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(host) {
			return fmt.Errorf("ashore: mount host %q must be absolute", m.Host)
		}
		guest := m.Guest
		if strings.TrimSpace(guest) == "" {
			guest = host
		} else {
			guest, err = expandHome(guest)
			if err != nil {
				return err
			}
		}
		if !filepath.IsAbs(guest) {
			return fmt.Errorf("ashore: mount guest %q must be absolute", m.Guest)
		}
		m.Host, m.Guest = filepath.Clean(host), filepath.Clean(guest)
	}
	return nil
}

func expandUnder(stateDir, p string) (string, error) {
	p, err := expandHome(p)
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", nil
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(stateDir, p)
	}
	return filepath.Clean(p), nil
}

func expandHome(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("ashore: locate the home directory: %w", err)
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}
