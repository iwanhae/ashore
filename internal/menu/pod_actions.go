package menu

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"ashore/internal/config"
	"ashore/internal/kubectx"
	"ashore/internal/series"
)

const defaultPodActionTimeout = 30 * time.Second

func podLogsCommand(namespace, name string) string {
	return fmt.Sprintf("kubectl --context %s -n %s logs -f %s", kubectx.ContextName, shellQuote(namespace), shellQuote(name))
}

func podShellCommand(namespace, name string) string {
	return fmt.Sprintf("kubectl --context %s -n %s exec -it %s -- /bin/sh", kubectx.ContextName, shellQuote(namespace), shellQuote(name))
}

func validPodTarget(namespace, name string) bool {
	return strings.TrimSpace(namespace) != "" &&
		strings.TrimSpace(name) != "" &&
		!strings.ContainsRune(namespace, 0) &&
		!strings.ContainsRune(name, 0)
}

// podActionController dispatches per-pod menu bar actions asynchronously so
// AppKit callbacks never block the UI thread.
type podActionController struct {
	actionTimeout   time.Duration
	terminalTimeout time.Duration
	deletePod       func(ctx context.Context, stateDir, namespace, name string) error
	openTerminal    func(ctx context.Context, command string) error
	poke            func()
	logf            func(format string, args ...any)
}

func newPodActionController(poke func()) *podActionController {
	return &podActionController{
		actionTimeout:   defaultPodActionTimeout,
		terminalTimeout: defaultTerminalLaunchTimeout,
		deletePod:       defaultDeletePod,
		openTerminal:    openInTerminal,
		poke:            poke,
		logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format, args...)
		},
	}
}

func defaultDeletePod(ctx context.Context, stateDir, namespace, name string) error {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return err
	}
	client, err := series.NewK8sClient(config.K8sKubeconfigPath(stateDir), cfg.K8s.Port)
	if err != nil {
		return err
	}
	return client.DeletePod(ctx, namespace, name)
}

func (c *podActionController) timeout() time.Duration {
	if c.actionTimeout > 0 {
		return c.actionTimeout
	}
	return defaultPodActionTimeout
}

func (c *podActionController) launchTimeout() time.Duration {
	if c.terminalTimeout > 0 {
		return c.terminalTimeout
	}
	return defaultTerminalLaunchTimeout
}

func (c *podActionController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

func (c *podActionController) notify() {
	if c.poke != nil {
		c.poke()
	}
}

// Delete deletes a pod asynchronously and triggers an immediate panel refresh.
func (c *podActionController) Delete(stateDir, namespace, name string) {
	if !validPodTarget(namespace, name) || c.deletePod == nil {
		return
	}
	go func() {
		defer c.notify()
		ctx, cancel := context.WithTimeout(context.Background(), c.timeout())
		defer cancel()
		if err := c.deletePod(ctx, stateDir, namespace, name); err != nil {
			c.log("ashore: delete pod %s/%s: %v\n", namespace, name, err)
		}
	}()
}

// OpenLogs opens a Terminal.app window tailing logs for the pod.
func (c *podActionController) OpenLogs(namespace, name string) {
	c.runTerminalCommand(namespace, name, "logs", podLogsCommand)
}

// OpenShell opens a Terminal.app window attached to an interactive shell in the pod.
func (c *podActionController) OpenShell(namespace, name string) {
	c.runTerminalCommand(namespace, name, "shell", podShellCommand)
}

func (c *podActionController) runTerminalCommand(namespace, name, verb string, build func(string, string) string) {
	if !validPodTarget(namespace, name) || c.openTerminal == nil {
		return
	}
	cmd := build(namespace, name)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.launchTimeout())
		defer cancel()
		if err := c.openTerminal(ctx, cmd); err != nil {
			c.log("ashore: open %s for pod %s/%s: %v\n", verb, namespace, name, err)
		}
	}()
}
