package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"ashore/internal/completion"
)

func init() {
	registerCommand(command{
		name:    "completion",
		group:   groupConfiguration,
		order:   50,
		summary: "generate shell completion scripts (zsh, bash, fish)",
		run:     runCompletion,
	})
}

func runCompletion(_ context.Context, _ string, args []string, _ io.Reader, stdout, stderr io.Writer) (int, error) {
	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	fs.Usage = func() { completionUsage(stderr) }
	if code, ok := parseFlags(fs, args, 1, stderr); !ok {
		return code, nil
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2, nil
	}

	reg := registeredCommands()
	specs := make([]completion.CommandSpec, 0, len(reg))
	for _, c := range reg {
		specs = append(specs, completion.CommandSpec{
			Name:    c.name,
			Summary: c.summary,
		})
	}

	script, err := completion.Generate(fs.Arg(0), specs)
	if err != nil {
		if errors.Is(err, completion.ErrUnsupportedShell) {
			fmt.Fprintf(stderr, "ashore completion: %v\n\n", err)
			fs.Usage()
			return 2, nil
		}
		return 1, err
	}
	if _, err := io.WriteString(stdout, script); err != nil {
		return 1, err
	}
	return 0, nil
}

func completionUsage(w io.Writer) {
	fmt.Fprint(w, `Usage: ashore completion <zsh|bash|fish>

Print a shell completion script for ashore to stdout.

Install:
  zsh:
    ashore completion zsh > "${fpath[1]}/_ashore"
    # or add to ~/.zshrc:
    source <(ashore completion zsh)

  bash:
    # add to ~/.bashrc:
    source <(ashore completion bash)

  fish:
    ashore completion fish > ~/.config/fish/completions/ashore.fish
`)
}
