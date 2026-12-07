// Package config reads Ashore's on-disk settings.
package config

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
	Menu        *bool  `json:"menu,omitempty"`
	Mounts      []Bind `json:"mounts,omitempty"`
}

// MenuEnabled reports whether the menu bar status item should start with Ashore.
func (c Config) MenuEnabled() bool {
	if c.Menu == nil {
		return true
	}
	return *c.Menu
}

// FilePath returns the path to config.json inside stateDir.
func FilePath(stateDir string) string {
	return filepath.Join(stateDir, FileName)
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
	path := FilePath(stateDir)
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return Save(stateDir, cfg)
}

// Save validates and writes cfg to config.json inside stateDir atomically.
func Save(stateDir string, cfg Config) error {
	cfg.fillBlanks(stateDir)
	if err := cfg.normalize(stateDir); err != nil {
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

	tmp, err := os.CreateTemp(stateDir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, FilePath(stateDir)); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ParseMemoryMB parses memory limits such as "auto", "0", "4096", "4096m", or "4g".
func ParseMemoryMB(raw string) (int64, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "auto" || s == "0" {
		return 0, nil
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "gib"):
		mult = 1024
		s = strings.TrimSuffix(s, "gib")
	case strings.HasSuffix(s, "gb"):
		mult = 1024
		s = strings.TrimSuffix(s, "gb")
	case strings.HasSuffix(s, "gi"):
		mult = 1024
		s = strings.TrimSuffix(s, "gi")
	case strings.HasSuffix(s, "g"):
		mult = 1024
		s = strings.TrimSuffix(s, "g")
	case strings.HasSuffix(s, "mib"):
		s = strings.TrimSuffix(s, "mib")
	case strings.HasSuffix(s, "mb"):
		s = strings.TrimSuffix(s, "mb")
	case strings.HasSuffix(s, "mi"):
		s = strings.TrimSuffix(s, "mi")
	case strings.HasSuffix(s, "m"):
		s = strings.TrimSuffix(s, "m")
	}
	s = strings.TrimSpace(s)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, fmt.Errorf("ashore: invalid memory %q (expected e.g. auto, 2048, 4g)", raw)
	}
	return int64(math.Round(v * mult)), nil
}

// ParseBind parses a mount specification of the form <host> or <host>:<guest>.
// Relative host paths are resolved against the current working directory.
func ParseBind(spec string) (Bind, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return Bind{}, fmt.Errorf("ashore: mount path is empty")
	}
	hostPart, guestPart, hasGuest := strings.Cut(spec, ":")
	host, err := resolveHostPath(hostPart)
	if err != nil {
		return Bind{}, err
	}
	guest := host
	if hasGuest {
		guest, err = expandHome(guestPart)
		if err != nil {
			return Bind{}, err
		}
		if !filepath.IsAbs(guest) {
			return Bind{}, fmt.Errorf("ashore: guest mount path %q must be absolute", guestPart)
		}
		guest = filepath.Clean(guest)
	}
	return Bind{Host: host, Guest: guest}, nil
}

func resolveHostPath(p string) (string, error) {
	p, err := expandHome(p)
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", fmt.Errorf("ashore: host mount path is empty")
	}
	if !filepath.IsAbs(p) {
		p, err = filepath.Abs(p)
		if err != nil {
			return "", fmt.Errorf("ashore: resolve %q: %w", p, err)
		}
	}
	return filepath.Clean(p), nil
}

// AddMount adds or updates b in cfg.Mounts. It returns true if cfg.Mounts changed.
func AddMount(cfg *Config, b Bind) bool {
	for i, existing := range cfg.Mounts {
		if existing.Host == b.Host {
			if existing.Guest == b.Guest {
				return false
			}
			cfg.Mounts[i] = b
			return true
		}
	}
	cfg.Mounts = append(cfg.Mounts, b)
	return true
}

// RemoveMount removes the mount matching target (host or guest path).
func RemoveMount(cfg *Config, target string) (Bind, bool) {
	cleaned := filepath.Clean(strings.TrimSpace(target))
	resolved, err := resolveHostPath(target)
	for i, m := range cfg.Mounts {
		if (err == nil && (m.Host == resolved || m.Guest == resolved)) || m.Host == cleaned || m.Guest == cleaned {
			cfg.Mounts = append(cfg.Mounts[:i], cfg.Mounts[i+1:]...)
			return m, true
		}
	}
	return Bind{}, false
}

// SetKey updates a single scalar configuration field and validates the result.
func SetKey(stateDir string, cfg *Config, key, value string) error {
	next := *cfg
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "memory", "memorymb", "memory-mb":
		mb, err := ParseMemoryMB(value)
		if err != nil {
			return err
		}
		next.MemoryMB = mb
	case "image":
		next.Image = strings.TrimSpace(value)
	case "volume":
		next.Volume = strings.TrimSpace(value)
	case "socket":
		next.Socket = strings.TrimSpace(value)
	case "volumedir", "volume-dir":
		next.VolumeDir = strings.TrimSpace(value)
	case "cachedir", "cache-dir":
		next.CacheDir = strings.TrimSpace(value)
	case "autopublish", "auto-publish":
		b, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("ashore: invalid boolean %q for %s", value, key)
		}
		next.AutoPublish = b
	case "menu":
		b, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("ashore: invalid boolean %q for %s", value, key)
		}
		next.Menu = &b
	default:
		return fmt.Errorf("ashore: unknown config key %q (valid: memory, image, volume, auto-publish, menu, socket, volume-dir, cache-dir)", key)
	}
	next.fillBlanks(stateDir)
	if err := next.normalize(stateDir); err != nil {
		return err
	}
	*cfg = next
	return nil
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
	seenGuests := make(map[string]struct{}, len(c.Mounts))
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
		if _, dup := seenGuests[m.Guest]; dup {
			return fmt.Errorf("ashore: duplicate guest mount path %q", m.Guest)
		}
		seenGuests[m.Guest] = struct{}{}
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
