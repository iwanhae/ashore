package supervisor

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"ashore/internal/autostart"
	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/kubectx"
)

var (
	dockerctxRemove    = dockerctx.Remove
	autostartPlistPath = autostart.DefaultPlistPath
	autostartStatus    = autostart.Status
	autostartDisable   = autostart.Disable
)

// ResetOptions controls what Reset removes.
type ResetOptions struct {
	Cache bool
	All   bool
	Yes   bool
}

// Reset stops Ashore and removes stored state according to opts.
func Reset(stateDir string, opts ResetOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	stdout = outWriter(stdout)
	stderr = errWriter(stderr)
	cfg, err := config.Load(stateDir)
	if err != nil {
		// Fall back to defaults so reset can still clean up a broken config.
		cfg = config.Default(stateDir)
	}

	var autostartPath string
	var items []string
	if opts.All {
		items = append(items, fmt.Sprintf("State directory: %s (config, volumes, cache, logs)", stateDir))
		items = append(items, fmt.Sprintf("Docker context:  %s", dockerctx.ContextName))
		if kubectx.Inspect().AshoreExists {
			items = append(items, fmt.Sprintf("Kube context:    %s", kubectx.ContextName))
		}
		if p, err := autostartPlistPath(); err == nil {
			if info, _ := autostartStatus(p, ""); info.Enabled {
				autostartPath = p
				items = append(items, fmt.Sprintf("LaunchAgent:     %s", p))
			}
		}
	} else {
		items = append(items, fmt.Sprintf("Docker data volume: %s (all containers, images, and volumes)", cfg.VolumeDir))
		if opts.Cache {
			items = append(items, fmt.Sprintf("OCI image cache:    %s", cfg.CacheDir))
		}
	}

	if !opts.Yes {
		fmt.Fprintln(stdout, "This will stop Ashore and delete:")
		for _, item := range items {
			fmt.Fprintf(stdout, "  - %s\n", item)
		}
		fmt.Fprint(stdout, "Proceed? [y/N]: ")
		reader := bufio.NewReader(stdin)
		line, readErr := reader.ReadString('\n')
		if readErr != nil && len(line) == 0 {
			return fmt.Errorf("ashore: reset canceled (pass -y to skip confirmation)")
		}
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(stdout, "Canceled.")
			return nil
		}
	}

	if err := Stop(stateDir, StopOptions{Stdout: stdout, Stderr: stderr}); err != nil {
		return err
	}

	if opts.All {
		if err := dockerctxRemove(); err != nil {
			fmt.Fprintf(stderr, "warning: could not remove docker context %q: %v\n", dockerctx.ContextName, err)
		}
		if err := kubectxRemove(); err != nil {
			fmt.Fprintf(stderr, "warning: could not remove kubectl context %q: %v\n", kubectx.ContextName, err)
		}
		if autostartPath != "" {
			if err := autostartDisable(); err != nil {
				fmt.Fprintf(stderr, "warning: could not remove LaunchAgent %s: %v\n", autostartPath, err)
			}
		}
		if err := os.RemoveAll(stateDir); err != nil {
			return fmt.Errorf("ashore: remove %s: %w", stateDir, err)
		}
		fmt.Fprintf(stdout, "Removed %s and docker context %q\n", stateDir, dockerctx.ContextName)
		return nil
	}

	if err := os.RemoveAll(cfg.VolumeDir); err != nil {
		return fmt.Errorf("ashore: remove %s: %w", cfg.VolumeDir, err)
	}
	if opts.Cache {
		if err := os.RemoveAll(cfg.CacheDir); err != nil {
			return fmt.Errorf("ashore: remove %s: %w", cfg.CacheDir, err)
		}
	}
	fmt.Fprintln(stdout, "Reset complete.")
	return nil
}
