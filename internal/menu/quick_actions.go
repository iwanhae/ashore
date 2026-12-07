package menu

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ashore/internal/config"
)

// openEngineLogPath returns the path to engine.log when it exists as a file
// (revealOnly=false). When engine.log is absent, it falls back to stateDir
// (revealOnly=true) if stateDir exists as a directory, or returns ("", false).
func openEngineLogPath(stateDir string) (path string, revealOnly bool) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return "", false
	}
	logPath := filepath.Join(dir, config.LogFile)
	if info, err := os.Stat(logPath); err == nil && !info.IsDir() {
		return logPath, false
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir, true
	}
	return "", false
}

// ensureConfigFilePath writes the default config.json when missing and returns
// its path inside stateDir.
func ensureConfigFilePath(stateDir string) (string, error) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return "", fmt.Errorf("ashore: state directory is empty")
	}
	if err := config.SaveIfMissing(dir, config.Default(dir)); err != nil {
		return "", err
	}
	return config.FilePath(dir), nil
}

// stateFolderPath returns the cleaned state directory path, or "" if blank.
func stateFolderPath(stateDir string) string {
	dir := strings.TrimSpace(stateDir)
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

// dockerHostValue loads the effective configuration for stateDir and formats
// its DOCKER_HOST URI (unix://...).
func dockerHostValue(stateDir string) (string, error) {
	dir := stateFolderPath(stateDir)
	if dir == "" {
		return "", fmt.Errorf("ashore: state directory is empty")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return "", err
	}
	return config.DockerHost(cfg.Socket), nil
}
