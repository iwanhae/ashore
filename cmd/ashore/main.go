package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"ashore/internal/config"
	"ashore/internal/engine"
	"ashore/internal/k8s"
	"ashore/internal/menu"
	"ashore/internal/supervisor"
)

var version = "dev"

type commandGroup string

const (
	groupLifecycle     commandGroup = "Lifecycle"
	groupConfiguration commandGroup = "Configuration"
	groupDiagnostics   commandGroup = "Diagnostics"
)

var groupOrder = []commandGroup{
	groupLifecycle,
	groupConfiguration,
	groupDiagnostics,
}

type command struct {
	name    string
	group   commandGroup
	order   int
	summary string
	run     func(ctx context.Context, stateDir string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error)
}

var (
	commandList []command
	commandMap  = map[string]command{}
)

func registerCommand(cmd command) {
	if _, exists := commandMap[cmd.name]; exists {
		panic(fmt.Sprintf("duplicate command registration: %q", cmd.name))
	}
	commandMap[cmd.name] = cmd
	commandList = append(commandList, cmd)
}

func groupRank(g commandGroup) int {
	for i, group := range groupOrder {
		if g == group {
			return i
		}
	}
	return len(groupOrder)
}

func registeredCommands() []command {
	cmds := slices.Clone(commandList)
	slices.SortFunc(cmds, func(a, b command) int {
		if c := cmp.Compare(groupRank(a.group), groupRank(b.group)); c != 0 {
			return c
		}
		if a.group != b.group {
			return cmp.Compare(string(a.group), string(b.group))
		}
		if c := cmp.Compare(a.order, b.order); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})
	return cmds
}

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
	case supervisor.K8sCommand:
		cfg, loadErr := config.Load(stateDir)
		if loadErr != nil {
			err = loadErr
			code = 1
			break
		}
		err = k8s.Run(ctx, stateDir, cfg)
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
		cmd, ok := commandMap[args[0]]
		if !ok {
			fmt.Fprintf(stderr, "ashore: unknown command %q\n\n", args[0])
			usage(stderr)
			return 2
		}
		code, err = cmd.run(ctx, stateDir, args[1:], stdin, stdout, stderr)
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

func usage(w io.Writer) {
	cmds := registeredCommands()
	width := 10
	for _, c := range cmds {
		if len(c.name) > width {
			width = len(c.name)
		}
	}

	fmt.Fprintln(w, "Ashore runs Docker Engine and single-node Kubernetes (k3s) on macOS without a Linux VM.")
	var currentGroup commandGroup
	for _, c := range cmds {
		if c.group != currentGroup {
			currentGroup = c.group
			fmt.Fprintf(w, "\n%s:\n", currentGroup)
		}
		fmt.Fprintf(w, "  ashore %-*s %s\n", width, c.name, c.summary)
	}
	fmt.Fprint(w, `
Workflows:
  # 1. Build a Docker image, deploy to k3s (no registry), and test the Service:
    ashore start --k8s
    docker build -t myapp:dev .
    ashore k8s load myapp:dev
    kubectl apply -f k8s/                       # use imagePullPolicy: IfNotPresent or Never
    curl http://myapp.ashore.local              # requires: ashore k8s net enable (one-time sudo)

  # 2. Access any K8s Service or Gateway API directly at L4 (HTTP, gRPC, DB, ...):
    ashore k8s net enable                       # one-time sudo: *.ashore.local + ports 80/443
    curl http://web.ashore.local                # default ns: <svc>.ashore.local
    curl http://api.staging.ashore.local:8080   # other ns:   <svc>.<ns>.ashore.local:<port>
    psql -h pg.staging.ashore.local -p 5432     # each Service gets its own 127.20.0.x IP

  # 3. Bind-mount host files in Docker containers:
    ashore mount add . --restart                # docker run -v resolves inside the sandbox otherwise
    docker run --rm -v "$PWD:/work" alpine ls /work

  # 4. Inspect health and machine-readable status (for scripts / AI agents):
    ashore doctor
    ashore status --json
    ashore k8s status --json

Notes:
  - Contexts:   "ashore start" activates Docker context "ashore" (~/.ashore/docker.sock);
                "ashore k8s start" activates kubectl context "ashore".
  - Networking: Docker published ports bind on 127.0.0.1. K8s Services (TCP 80, 443, >=1024)
                are reachable via *.ashore.local once "ashore k8s net enable" is run;
                unknown *.ashore.local subdomains route to the default LoadBalancer/Gateway.
  - State:      ~/.ashore (override with ASHORE_STATE_DIR).

Run "ashore <command> --help" for command flags.
`)
}
