package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/supervisor"
)

func init() {
	registerCommand(command{
		name:    "mount",
		group:   groupConfiguration,
		order:   10,
		summary: "manage host directories exposed inside the sandbox (ls, add, rm)",
		run:     runMount,
	})
	registerCommand(command{
		name:    "config",
		group:   groupConfiguration,
		order:   20,
		summary: "view or update ~/.ashore/config.json (show, set, edit, path)",
		run:     runConfig,
	})
	registerCommand(command{
		name:    "use",
		group:   groupConfiguration,
		order:   30,
		summary: `switch the Docker CLI context to "ashore"`,
		run:     runUse,
	})
}

func runMount(ctx context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	sub := "ls"
	subArgs := args
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			mountUsage(stdout)
			return 0, nil
		case "ls", "list":
			sub = "ls"
			subArgs = args[1:]
		case "add":
			sub = "add"
			subArgs = args[1:]
		case "rm", "remove":
			sub = "rm"
			subArgs = args[1:]
		default:
			fmt.Fprintf(stderr, "ashore mount: unknown subcommand %q\n\n", args[0])
			mountUsage(stderr)
			return 2, nil
		}
	}

	switch sub {
	case "ls":
		fs := flag.NewFlagSet("mount ls", flag.ContinueOnError)
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore mount [ls]")
		}
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		cfg, err := config.Load(stateDir)
		if err != nil {
			return 1, err
		}
		if len(cfg.Mounts) == 0 {
			fmt.Fprintln(stdout, "No mounts configured. Run `ashore mount add <dir>` to expose a host directory.")
			return 0, nil
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "HOST\tGUEST")
		for _, m := range cfg.Mounts {
			fmt.Fprintf(tw, "%s\t%s\n", m.Host, m.Guest)
		}
		return 0, tw.Flush()

	case "add":
		var restart bool
		fs := flag.NewFlagSet("mount add", flag.ContinueOnError)
		fs.BoolVar(&restart, "restart", false, "restart Ashore if running to apply immediately")
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore mount add [--restart] <host>[:<guest>]")
			fs.PrintDefaults()
		}
		if code, ok := parseFlags(fs, subArgs, 1, stderr); !ok {
			return code, nil
		}
		if fs.NArg() != 1 {
			fs.Usage()
			return 2, nil
		}
		b, err := config.ParseBind(fs.Arg(0))
		if err != nil {
			return 1, err
		}
		st, statErr := os.Stat(b.Host)
		if statErr != nil {
			return 1, fmt.Errorf("ashore: host path %s: %w", b.Host, statErr)
		}
		if !st.IsDir() {
			return 1, fmt.Errorf("ashore: host path %s is not a directory", b.Host)
		}
		cfg, err := config.Load(stateDir)
		if err != nil {
			return 1, err
		}
		changed := config.AddMount(&cfg, b)
		if !changed {
			fmt.Fprintf(stdout, "Mount already configured: %s -> %s\n", b.Host, b.Guest)
			return 0, nil
		}
		if err := config.Save(stateDir, cfg); err != nil {
			return 1, err
		}
		fmt.Fprintf(stdout, "Added mount: %s -> %s\n", b.Host, b.Guest)
		return maybeRestart(ctx, stateDir, restart, stdout, stderr)

	case "rm":
		var restart bool
		fs := flag.NewFlagSet("mount rm", flag.ContinueOnError)
		fs.BoolVar(&restart, "restart", false, "restart Ashore if running to apply immediately")
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore mount rm [--restart] <path>")
			fs.PrintDefaults()
		}
		if code, ok := parseFlags(fs, subArgs, 1, stderr); !ok {
			return code, nil
		}
		if fs.NArg() != 1 {
			fs.Usage()
			return 2, nil
		}
		cfg, err := config.Load(stateDir)
		if err != nil {
			return 1, err
		}
		removed, ok := config.RemoveMount(&cfg, fs.Arg(0))
		if !ok {
			return 1, fmt.Errorf("ashore: no mount matching %q", fs.Arg(0))
		}
		if err := config.Save(stateDir, cfg); err != nil {
			return 1, err
		}
		fmt.Fprintf(stdout, "Removed mount: %s -> %s\n", removed.Host, removed.Guest)
		return maybeRestart(ctx, stateDir, restart, stdout, stderr)
	}
	return 0, nil
}

func mountUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  ashore mount [ls]                           list configured host mounts
  ashore mount add [--restart] <host>[:guest] expose a host directory inside the sandbox
  ashore mount rm [--restart] <path>          remove a configured mount
`)
}

func runConfig(ctx context.Context, stateDir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	sub := "show"
	subArgs := args
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			configUsage(stdout)
			return 0, nil
		case "show", "set", "edit", "path":
			sub = args[0]
			subArgs = args[1:]
		default:
			if strings.HasPrefix(args[0], "-") {
				// Allow `ashore config --json`.
				sub = "show"
				subArgs = args
			} else {
				fmt.Fprintf(stderr, "ashore config: unknown subcommand %q\n\n", args[0])
				configUsage(stderr)
				return 2, nil
			}
		}
	}

	switch sub {
	case "show":
		var asJSON bool
		fs := flag.NewFlagSet("config show", flag.ContinueOnError)
		fs.BoolVar(&asJSON, "json", false, "print configuration as JSON")
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore config [show] [--json]")
			fs.PrintDefaults()
		}
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		cfg, err := config.Load(stateDir)
		if err != nil {
			return 1, err
		}
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return 0, enc.Encode(cfg)
		}
		fmt.Fprintf(stdout, "File:         %s\n", config.FilePath(stateDir))
		fmt.Fprintf(stdout, "Image:        %s\n", cfg.Image)
		if cfg.MemoryMB > 0 {
			fmt.Fprintf(stdout, "Memory:       %d MB\n", cfg.MemoryMB)
		} else {
			fmt.Fprintln(stdout, "Memory:       auto")
		}
		fmt.Fprintf(stdout, "Auto-publish: %t\n", cfg.AutoPublish)
		fmt.Fprintf(stdout, "Menu bar:     %t\n", cfg.MenuEnabled())
		fmt.Fprintf(stdout, "Socket:       %s\n", cfg.Socket)
		fmt.Fprintf(stdout, "Volume:       %s (%s)\n", cfg.Volume, cfg.VolumeDir)
		fmt.Fprintf(stdout, "Cache:        %s\n", cfg.CacheDir)
		fmt.Fprintf(stdout, "Mounts:       %d\n", len(cfg.Mounts))
		fmt.Fprintf(stdout, "K8s enabled:  %t\n", cfg.K8s.Enabled)
		fmt.Fprintf(stdout, "K8s image:    %s\n", cfg.K8s.Image)
		fmt.Fprintf(stdout, "K8s port:     %d\n", cfg.K8s.Port)
		if cfg.K8s.MemoryMB > 0 {
			fmt.Fprintf(stdout, "K8s memory:   %d MB\n", cfg.K8s.MemoryMB)
		} else {
			fmt.Fprintln(stdout, "K8s memory:   auto")
		}
		fmt.Fprintf(stdout, "K8s volume:   %s\n", cfg.K8s.Volume)
		fmt.Fprintf(stdout, "K8s auto-pub: %t\n", cfg.K8s.AutoPublishEnabled())
		return 0, nil

	case "path":
		fs := flag.NewFlagSet("config path", flag.ContinueOnError)
		fs.Usage = func() { fmt.Fprintln(stderr, "Usage: ashore config path") }
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		fmt.Fprintln(stdout, config.FilePath(stateDir))
		return 0, nil

	case "set":
		var restart bool
		fs := flag.NewFlagSet("config set", flag.ContinueOnError)
		fs.BoolVar(&restart, "restart", false, "restart Ashore if running to apply immediately")
		fs.Usage = func() {
			fmt.Fprintln(stderr, "Usage: ashore config set [--restart] <key> <value>")
			fmt.Fprintln(stderr, "Keys: memory, image, volume, auto-publish, menu, socket, volume-dir, cache-dir, k8s, k8s.image, k8s.volume, k8s.port, k8s.memory, k8s.auto-publish")
			fs.PrintDefaults()
		}
		if code, ok := parseFlags(fs, subArgs, 2, stderr); !ok {
			return code, nil
		}
		if fs.NArg() != 2 {
			fs.Usage()
			return 2, nil
		}
		cfg, err := config.Load(stateDir)
		if err != nil {
			return 1, err
		}
		if err := config.SetKey(stateDir, &cfg, fs.Arg(0), fs.Arg(1)); err != nil {
			return 1, err
		}
		if err := config.Save(stateDir, cfg); err != nil {
			return 1, err
		}
		fmt.Fprintf(stdout, "Updated %s = %s in %s\n", fs.Arg(0), fs.Arg(1), config.FilePath(stateDir))
		return maybeRestart(ctx, stateDir, restart, stdout, stderr)

	case "edit":
		fs := flag.NewFlagSet("config edit", flag.ContinueOnError)
		fs.Usage = func() { fmt.Fprintln(stderr, "Usage: ashore config edit") }
		if code, ok := parseFlags(fs, subArgs, 0, stderr); !ok {
			return code, nil
		}
		if err := config.SaveIfMissing(stateDir, config.Default(stateDir)); err != nil {
			return 1, err
		}
		editor := strings.TrimSpace(os.Getenv("VISUAL"))
		if editor == "" {
			editor = strings.TrimSpace(os.Getenv("EDITOR"))
		}
		if editor == "" {
			editor = "vi"
		}
		cmd := editorCommand(editor, config.FilePath(stateDir))
		cmd.Stdin = stdin
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			return 1, fmt.Errorf("ashore: editor %q: %w", editor, err)
		}
		if _, err := config.Load(stateDir); err != nil {
			return 1, fmt.Errorf("ashore: edited config is invalid: %w", err)
		}
		fmt.Fprintln(stdout, "Configuration valid.")
		return maybeRestart(ctx, stateDir, false, stdout, stderr)
	}
	return 0, nil
}

func editorCommand(editor, filePath string) *exec.Cmd {
	if st, err := os.Stat(editor); err == nil && !st.IsDir() {
		return exec.Command(editor, filePath)
	}
	return exec.Command("sh", "-c", editor+` "$1"`, "sh", filePath)
}

func configUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  ashore config [show] [--json]               print effective configuration
  ashore config set [--restart] <key> <val>   update a setting (memory, image, menu, auto-publish, ...)
  ashore config edit                          open config.json in $EDITOR and validate on exit
  ashore config path                          print the config.json path
`)
}

func maybeRestart(ctx context.Context, stateDir string, restart bool, stdout, stderr io.Writer) (int, error) {
	if _, running := supervisor.EnginePID(stateDir); !running {
		return 0, nil
	}
	if restart {
		if err := supervisor.Restart(ctx, stateDir, supervisor.StartOptions{Stdout: stdout, Stderr: stderr}); err != nil {
			return 1, err
		}
		return 0, nil
	}
	fmt.Fprintln(stdout, "Engine is running. Run `ashore restart` to apply.")
	return 0, nil
}

func runUse(_ context.Context, stateDir string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("use", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore use")
		fmt.Fprintln(stderr, "Create/update the \"ashore\" Docker CLI context and make it active.")
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	cfg, err := config.Load(stateDir)
	if err != nil {
		return 1, err
	}
	info, err := dockerctx.Ensure(cfg.Socket)
	if err != nil {
		return 1, fmt.Errorf("ashore: %w", err)
	}
	fmt.Fprintf(stdout, "Switched docker context to %q (%s)\n", dockerctx.ContextName, config.DockerHost(cfg.Socket))
	if info.DockerHostEnv != "" && info.DockerHostEnv != config.DockerHost(cfg.Socket) {
		fmt.Fprintf(stderr, "warning: DOCKER_HOST=%s is set in your shell and overrides the %q context\n", info.DockerHostEnv, dockerctx.ContextName)
		fmt.Fprintf(stderr, "         run `unset DOCKER_HOST` to use Ashore\n")
	}
	return 0, nil
}
