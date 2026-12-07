package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ashore/internal/completion"
)

func TestCompletionCommandShells(t *testing.T) {
	// Point ASHORE_STATE_DIR to a non-existent directory to verify completion
	// works without an existing ~/.ashore or running engine.
	missingStateDir := filepath.Join(t.TempDir(), "nonexistent-ashore-state")
	t.Setenv("ASHORE_STATE_DIR", missingStateDir)

	reg := registeredCommands()
	hidden := []string{"__engine", "__menu", "__menu-preview"}

	for _, shell := range []string{"zsh", "bash", "fish"} {
		t.Run(shell, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run([]string{"completion", shell}, strings.NewReader(""), &stdout, &stderr)
			if code != 0 {
				t.Fatalf("ashore completion %s returned %d (stderr=%q)", shell, code, stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("ashore completion %s wrote unexpected stderr: %q", shell, stderr.String())
			}

			script := stdout.String()
			if strings.TrimSpace(script) == "" {
				t.Fatalf("ashore completion %s emitted empty output", shell)
			}

			for _, c := range reg {
				if !strings.Contains(script, c.name) {
					t.Errorf("ashore completion %s missing registered command %q", shell, c.name)
				}
			}
			for _, key := range completion.ConfigKeys {
				if !strings.Contains(script, key.Name) {
					t.Errorf("ashore completion %s missing config key %q", shell, key.Name)
				}
			}
			for _, h := range hidden {
				if strings.Contains(script, h) {
					t.Errorf("ashore completion %s leaked hidden command %q", shell, h)
				}
			}

			if bin, err := exec.LookPath(shell); err == nil {
				path := filepath.Join(t.TempDir(), "ashore."+shell)
				if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(bin, "-n", path)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s -n failed on generated script: %v\n%s", shell, err, string(out))
				}
			}
		})
	}

	if _, err := os.Stat(missingStateDir); !os.IsNotExist(err) {
		t.Fatalf("ashore completion unexpectedly created state dir %s", missingStateDir)
	}
}

func TestCompletionCommandErrorsAndHelp(t *testing.T) {
	t.Setenv("ASHORE_STATE_DIR", filepath.Join(t.TempDir(), "missing"))

	t.Run("help exits 0 with install hints", func(t *testing.T) {
		for _, args := range [][]string{
			{"completion", "--help"},
			{"completion", "-h"},
			{"completion", "zsh", "--help"},
		} {
			var stdout, stderr bytes.Buffer
			code := run(args, strings.NewReader(""), &stdout, &stderr)
			if code != 0 {
				t.Fatalf("%v returned %d, want 0 (stderr=%q)", args, code, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("%v wrote unexpected stdout: %q", args, stdout.String())
			}
			helpText := stderr.String()
			for _, want := range []string{"Usage: ashore completion <zsh|bash|fish>", "zsh", "bash", "fish"} {
				if !strings.Contains(helpText, want) {
					t.Fatalf("%v help missing %q:\n%s", args, want, helpText)
				}
			}
		}
	})

	t.Run("invalid usage exits 2", func(t *testing.T) {
		cases := []struct {
			name     string
			args     []string
			wantPart string
		}{
			{
				name:     "missing shell",
				args:     []string{"completion"},
				wantPart: "Usage: ashore completion <zsh|bash|fish>",
			},
			{
				name:     "unknown shell",
				args:     []string{"completion", "pwsh"},
				wantPart: `unsupported shell "pwsh"`,
			},
			{
				name:     "extra argument",
				args:     []string{"completion", "zsh", "extra"},
				wantPart: `unexpected argument "extra"`,
			},
			{
				name:     "unknown flag",
				args:     []string{"completion", "--bogus"},
				wantPart: "flag provided but not defined",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := run(tc.args, strings.NewReader(""), &stdout, &stderr)
				if code != 2 {
					t.Fatalf("%v returned %d, want 2 (stdout=%q stderr=%q)", tc.args, code, stdout.String(), stderr.String())
				}
				if stdout.Len() != 0 {
					t.Fatalf("%v wrote unexpected stdout: %q", tc.args, stdout.String())
				}
				if !strings.Contains(stderr.String(), tc.wantPart) {
					t.Fatalf("%v stderr = %q, want substring %q", tc.args, stderr.String(), tc.wantPart)
				}
			})
		}
	})
}

func TestCompletionCommandRegistration(t *testing.T) {
	cmd, ok := commandMap["completion"]
	if !ok {
		t.Fatal("completion command not registered")
	}
	if cmd.group != groupConfiguration {
		t.Fatalf("completion group = %q, want %q", cmd.group, groupConfiguration)
	}
	if cmd.order != 50 {
		t.Fatalf("completion order = %d, want 50", cmd.order)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("--help returned %d", code)
	}
	if !strings.Contains(stdout.String(), "ashore completion ") {
		t.Fatalf("root --help missing completion command:\n%s", stdout.String())
	}
}
