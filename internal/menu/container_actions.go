package menu

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/series"
)

const (
	defaultContainerActionTimeout = 30 * time.Second
	defaultTerminalLaunchTimeout  = 10 * time.Second
)

// shellQuote wraps s in POSIX single quotes so shell metacharacters cannot be
// interpreted by the shell spawned inside Terminal.app.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// escapeAppleScript escapes s for inclusion inside an AppleScript double-quoted
// string literal.
func escapeAppleScript(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func containerLogsCommand(id string) string {
	return fmt.Sprintf("docker --context %s logs -f %s", dockerctx.ContextName, shellQuote(id))
}

func containerShellCommand(id string) string {
	return fmt.Sprintf("docker --context %s exec -it %s sh", dockerctx.ContextName, shellQuote(id))
}

func terminalAppleScript(command string) string {
	return fmt.Sprintf("tell application \"Terminal\"\nactivate\ndo script \"%s\"\nend tell", escapeAppleScript(command))
}

func openInTerminal(ctx context.Context, command string) error {
	script := terminalAppleScript(command)
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func validContainerID(id string) bool {
	return strings.TrimSpace(id) != "" && !strings.ContainsRune(id, 0)
}

func shortContainerID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// containerActionController dispatches per-container menu bar actions
// asynchronously so AppKit callbacks never block the UI thread.
type containerActionController struct {
	actionTimeout    time.Duration
	terminalTimeout  time.Duration
	loadSocket       func(dir string) (string, error)
	stopContainer    func(ctx context.Context, socket, id string) error
	restartContainer func(ctx context.Context, socket, id string) error
	openTerminal     func(ctx context.Context, command string) error
	poke             func()
	logf             func(format string, args ...any)
}

func newContainerActionController(poke func()) *containerActionController {
	return &containerActionController{
		actionTimeout:   defaultContainerActionTimeout,
		terminalTimeout: defaultTerminalLaunchTimeout,
		loadSocket: func(dir string) (string, error) {
			cfg, err := config.Load(dir)
			if err != nil {
				return "", err
			}
			return cfg.Socket, nil
		},
		stopContainer: func(ctx context.Context, socket, id string) error {
			return series.NewClient(socket).StopContainer(ctx, id)
		},
		restartContainer: func(ctx context.Context, socket, id string) error {
			return series.NewClient(socket).RestartContainer(ctx, id)
		},
		openTerminal: openInTerminal,
		poke:         poke,
		logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format, args...)
		},
	}
}

func (c *containerActionController) dockerTimeout() time.Duration {
	if c.actionTimeout > 0 {
		return c.actionTimeout
	}
	return defaultContainerActionTimeout
}

func (c *containerActionController) launchTimeout() time.Duration {
	if c.terminalTimeout > 0 {
		return c.terminalTimeout
	}
	return defaultTerminalLaunchTimeout
}

func (c *containerActionController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

func (c *containerActionController) notify() {
	if c.poke != nil {
		c.poke()
	}
}

// Stop stops a container asynchronously and triggers an immediate panel refresh.
func (c *containerActionController) Stop(dir, id string) {
	c.runDockerAction(dir, id, "stop", c.stopContainer)
}

// Restart restarts a container asynchronously and triggers an immediate panel refresh.
func (c *containerActionController) Restart(dir, id string) {
	c.runDockerAction(dir, id, "restart", c.restartContainer)
}

func (c *containerActionController) runDockerAction(
	dir, id, verb string,
	action func(ctx context.Context, socket, id string) error,
) {
	if !validContainerID(id) || action == nil || c.loadSocket == nil {
		return
	}
	go func() {
		defer c.notify()
		socket, err := c.loadSocket(dir)
		if err != nil {
			c.log("ashore: %s container %s: load config: %v\n", verb, shortContainerID(id), err)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), c.dockerTimeout())
		defer cancel()
		if err := action(ctx, socket, id); err != nil {
			c.log("ashore: %s container %s: %v\n", verb, shortContainerID(id), err)
		}
	}()
}

// OpenLogs opens a Terminal.app window tailing logs for the container.
func (c *containerActionController) OpenLogs(id string) {
	c.runTerminalCommand(id, "logs", containerLogsCommand)
}

// OpenShell opens a Terminal.app window attached to an interactive shell in the container.
func (c *containerActionController) OpenShell(id string) {
	c.runTerminalCommand(id, "shell", containerShellCommand)
}

func (c *containerActionController) runTerminalCommand(id, verb string, build func(string) string) {
	if !validContainerID(id) || c.openTerminal == nil {
		return
	}
	cmd := build(id)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.launchTimeout())
		defer cancel()
		if err := c.openTerminal(ctx, cmd); err != nil {
			c.log("ashore: open %s for container %s: %v\n", verb, shortContainerID(id), err)
		}
	}()
}
