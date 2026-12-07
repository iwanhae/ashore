package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"text/tabwriter"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/engine"
	"ashore/internal/menu"
	"ashore/internal/supervisor"
)

var version = "dev"

func main() {
	// menu's init pins this goroutine to the AppKit thread. Other commands
	// release it so the engine and CLI work are not stuck on that thread.
	if runtime.GOOS == "darwin" && (len(os.Args) < 2 || (os.Args[1] != supervisor.MenuCommand && os.Args[1] != "__menu-preview")) {
		runtime.UnlockOSThread()
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, versionString())
		return 0
	}

	stateDir, err := config.StateDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	var code int
	switch args[0] {
	case "start":
		code, err = runStart(ctx, stateDir, args[1:], stdout, stderr)
	case "stop":
		code, err = runStop(stateDir, args[1:], stdout, stderr)
	case "restart":
		code, err = runRestart(ctx, stateDir, args[1:], stdout, stderr)
	case "status":
		code, err = runStatus(stateDir, args[1:], stdout, stderr)
	case "mount":
		code, err = runMount(ctx, stateDir, args[1:], stdout, stderr)
	case "config":
		code, err = runConfig(ctx, stateDir, args[1:], stdin, stdout, stderr)
	case "use":
		code, err = runUse(stateDir, args[1:], stdout, stderr)
	case "logs":
		code, err = runLogs(ctx, stateDir, args[1:], stdout, stderr)
	case "doctor":
		code, err = runDoctor(stateDir, args[1:], stdout, stderr)
	case "reset":
		code, err = runReset(stateDir, args[1:], stdin, stdout, stderr)
	case supervisor.EngineCommand:
		cfg, loadErr := config.Load(stateDir)
		if loadErr != nil {
			err = loadErr
			code = 1
			break
		}
		err = engine.Run(ctx, cfg)
		if err != nil {
			code = 1
		}
	case supervisor.MenuCommand:
		err = menu.Run(ctx, stateDir)
		if err != nil {
			code = 1
		}
	case "__menu-preview":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "ashore: __menu-preview needs a directory")
			return 2
		}
		err = menu.Preview(args[1])
		if err != nil {
			code = 1
		}
	case "menu":
		fmt.Fprintln(stderr, `ashore: "menu" is no longer a standalone command; the menu bar starts and stops automatically with "ashore start" and "ashore stop"`)
		return 2
	default:
		fmt.Fprintf(stderr, "ashore: unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}

	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(stderr, err)
		if code == 0 {
			return 1
		}
	}
	return code
}

func parseFlags(fs *flag.FlagSet, args []string, maxPositional int, stderr io.Writer) (int, bool) {
	fs.SetOutput(stderr)
	if err := fs.Parse(reorderFlagArgs(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		return 2, false
	}
	if maxPositional >= 0 && fs.NArg() > maxPositional {
		fmt.Fprintf(stderr, "ashore %s: unexpected argument %q\n", fs.Name(), fs.Arg(maxPositional))
		fs.Usage()
		return 2, false
	}
	return 0, true
}

// reorderFlagArgs moves flags appearing after positional arguments ahead of a
// "--" terminator so flag.FlagSet parses interspersed flags while keeping
// fs.Args() in original positional order. Anything after an explicit "--"
// stays strictly positional.
func reorderFlagArgs(fs *flag.FlagSet, args []string) []string {
	var flagArgs, posArgs []string
	missingValue := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			posArgs = append(posArgs, a)
			continue
		}
		numMinuses := 1
		if a[1] == '-' {
			numMinuses = 2
		}
		name := a[numMinuses:]
		if len(name) == 0 || name[0] == '-' || name[0] == '=' {
			flagArgs = append(flagArgs, a)
			continue
		}
		name, _, hasValue := strings.Cut(name, "=")
		flagArgs = append(flagArgs, a)
		if hasValue {
			continue
		}
		f := fs.Lookup(name)
		if f == nil || isBoolFlag(f) {
			continue
		}
		if i+1 < len(args) {
			flagArgs = append(flagArgs, args[i+1])
			i++
		} else {
			missingValue = true
		}
	}
	if len(posArgs) == 0 || missingValue {
		return flagArgs
	}
	reordered := make([]string, 0, len(flagArgs)+1+len(posArgs))
	reordered = append(reordered, flagArgs...)
	reordered = append(reordered, "--")
	reordered = append(reordered, posArgs...)
	return reordered
}

func isBoolFlag(f *flag.Flag) bool {
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag()
}

func runStart(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.StartOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.BoolVar(&opts.NoMenu, "no-menu", false, "do not launch the menu bar status item")
	fs.BoolVar(&opts.NoContext, "no-context", false, "do not create or switch the Docker CLI context")
	fs.BoolVar(&opts.Verbose, "verbose", false, "stream engine startup logs")
	fs.BoolVar(&opts.Verbose, "v", false, "stream engine startup logs")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore start [--no-menu] [--no-context] [-v|--verbose]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Start(ctx, stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runStop(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.StopOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	fs.BoolVar(&opts.Force, "force", false, "force-kill the engine immediately")
	fs.BoolVar(&opts.KeepMenu, "keep-menu", false, "leave the menu bar icon running")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore stop [--force] [--keep-menu]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Stop(stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runRestart(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.StartOptions{Stdout: stdout, Stderr: stderr}
	fs := flag.NewFlagSet("restart", flag.ContinueOnError)
	fs.BoolVar(&opts.NoMenu, "no-menu", false, "do not launch the menu bar status item")
	fs.BoolVar(&opts.NoContext, "no-context", false, "do not create or switch the Docker CLI context")
	fs.BoolVar(&opts.Verbose, "verbose", false, "stream engine startup logs")
	fs.BoolVar(&opts.Verbose, "v", false, "stream engine startup logs")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore restart [--no-menu] [--no-context] [-v|--verbose]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Restart(ctx, stateDir, opts); err != nil {
		return 1, err
	}
	return 0, nil
}

func runStatus(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	var asJSON bool
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.BoolVar(&asJSON, "json", false, "print status as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore status [--json]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	rep, err := supervisor.InspectStatus(stateDir)
	if err != nil {
		return 1, err
	}
	if err := supervisor.PrintStatus(stdout, rep, asJSON); err != nil {
		return 1, err
	}
	if !rep.Healthy() {
		return 1, nil
	}
	return 0, nil
}

func runMount(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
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
			fmt.Fprintln(stderr, "Keys: memory, image, volume, auto-publish, menu, socket, volume-dir, cache-dir")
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

func runUse(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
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

func runLogs(ctx context.Context, stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	opts := supervisor.LogOptions{Tail: 100}
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	fs.BoolVar(&opts.Follow, "f", false, "follow log output")
	fs.BoolVar(&opts.Follow, "follow", false, "follow log output")
	fs.IntVar(&opts.Tail, "n", 100, "number of recent lines to show")
	fs.IntVar(&opts.Tail, "tail", 100, "number of recent lines to show")
	fs.BoolVar(&opts.All, "all", false, "show the entire log file")
	fs.BoolVar(&opts.Menu, "menu", false, "show the menu bar log instead of the engine log")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore logs [-f|--follow] [-n|--tail N] [--all] [--menu]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Logs(ctx, stateDir, opts, stdout); err != nil {
		return 1, err
	}
	return 0, nil
}

func runDoctor(stateDir string, args []string, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore doctor")
		fmt.Fprintln(stderr, "Check macOS requirements, signing, config, Docker CLI, and engine health.")
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if !supervisor.Doctor(stateDir, stdout) {
		return 1, nil
	}
	return 0, nil
}

func runReset(stateDir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	var opts supervisor.ResetOptions
	fs := flag.NewFlagSet("reset", flag.ContinueOnError)
	fs.BoolVar(&opts.Cache, "cache", false, "also remove cached engine OCI image layers")
	fs.BoolVar(&opts.All, "all", false, "remove the entire state directory and the \"ashore\" Docker context")
	fs.BoolVar(&opts.Yes, "y", false, "skip confirmation prompt")
	fs.BoolVar(&opts.Yes, "yes", false, "skip confirmation prompt")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ashore reset [--cache] [--all] [-y|--yes]")
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args, 0, stderr); !ok {
		return code, nil
	}
	if err := supervisor.Reset(stateDir, opts, stdin, stdout, stderr); err != nil {
		return 1, err
	}
	return 0, nil
}

func versionString() string {
	v := version
	if v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && len(s.Value) >= 7 {
					v = "dev+" + s.Value[:7]
					break
				}
			}
		}
	}
	return fmt.Sprintf("ashore %s (%s/%s)", v, runtime.GOOS, runtime.GOARCH)
}

func usage(w io.Writer) {
	fmt.Fprint(w, `Ashore runs Docker Engine on macOS without a Linux virtual machine.

Lifecycle:
  ashore start      start Ashore, select the Docker context, and show the menu bar
  ashore stop       stop Ashore and close the menu bar
  ashore restart    restart Ashore
  ashore status     show engine, API, Docker context, and mount status

Configuration:
  ashore mount      manage host directories exposed inside the sandbox (ls, add, rm)
  ashore config     view or update ~/.ashore/config.json (show, set, edit, path)
  ashore use        switch the Docker CLI context to "ashore"

Diagnostics:
  ashore logs       show recent engine logs (-f to follow, --menu for menu bar)
  ashore doctor     verify prerequisites, signing, Docker context, and health
  ashore reset      stop Ashore and delete stored volumes (--cache, --all)
  ashore version    print version information

Run "ashore <command> --help" for command flags. State lives in ~/.ashore.
`)
}
