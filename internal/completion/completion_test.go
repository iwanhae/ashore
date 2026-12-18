package completion

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func sampleCommands() []CommandSpec {
	return []CommandSpec{
		{Name: "start", Summary: "start Ashore, select the Docker context, and show the menu bar"},
		{Name: "stop", Summary: "stop Ashore and close the menu bar"},
		{Name: "restart", Summary: "restart Ashore"},
		{Name: "status", Summary: "show engine, API, Docker context, and mount status"},
		{Name: "k8s", Summary: "manage the built-in k3s Kubernetes cluster (start, stop, status, load, ...)"},
		{Name: "mount", Summary: "manage host directories exposed inside the sandbox (ls, add, rm)"},
		{Name: "config", Summary: "view or update ~/.ashore/config.json (show, set, edit, path)"},
		{Name: "use", Summary: `switch the Docker CLI context to "ashore"`},
		{Name: "completion", Summary: "generate shell completion scripts (zsh, bash, fish)"},
		{Name: "logs", Summary: "show recent engine logs (-f to follow, --menu for menu bar)"},
		{Name: "doctor", Summary: "verify prerequisites, signing, Docker context, and health"},
		{Name: "reset", Summary: "stop Ashore and delete stored volumes (--cache, --all)"},
		{Name: "version", Summary: "print version information"},
		{Name: "custom-quote", Summary: "handle 'single' and \\backslash\\ safely"},
		// Hidden internal commands that must never appear.
		{Name: "__engine", Summary: "internal engine"},
		{Name: "__k8s", Summary: "internal k8s"},
		{Name: "__menu", Summary: "internal menu"},
		{Name: "__menu-preview", Summary: "internal menu preview"},
	}
}

func TestGenerateAllShells(t *testing.T) {
	cmds := sampleCommands()
	publicNames := []string{
		"start", "stop", "restart", "status", "k8s",
		"mount", "config", "use", "completion",
		"logs", "doctor", "reset", "version",
		"custom-quote",
	}
	hiddenNames := []string{"__engine", "__k8s", "__menu", "__menu-preview"}
	requiredTokens := []string{
		// Sub-subcommands
		"ls", "add", "rm",
		"show", "set", "edit", "path",
		"load", "kubeconfig",
		"zsh", "bash", "fish",
		// Booleans
		"true", "false",
	}
	longFlags := []string{
		"no-menu", "no-context", "k8s", "verbose",
		"force", "keep-menu",
		"json", "restart",
		"follow", "tail", "all", "menu",
		"cache", "yes",
		"no-kubeconfig",
	}

	shellMarkers := map[Shell][]string{
		Zsh:  {"#compdef ashore", "_ashore_k8s", "_directories", "compdef _ashore ashore"},
		Bash: {"complete -F _ashore_completions ashore", "compgen -d"},
		Fish: {"complete -c ashore", "__fish_complete_directories"},
	}

	for _, shell := range SupportedShells {
		t.Run(string(shell), func(t *testing.T) {
			script, err := Generate(string(shell), cmds)
			if err != nil {
				t.Fatalf("Generate(%q) returned error: %v", shell, err)
			}
			if strings.TrimSpace(script) == "" {
				t.Fatalf("Generate(%q) returned empty script", shell)
			}

			for _, name := range publicNames {
				if !strings.Contains(script, name) {
					t.Errorf("%s script missing public command %q", shell, name)
				}
			}
			for _, key := range ConfigKeys {
				if !strings.Contains(script, key.Name) {
					t.Errorf("%s script missing config key %q", shell, key.Name)
				}
			}
			for _, tok := range requiredTokens {
				if !strings.Contains(script, tok) {
					t.Errorf("%s script missing expected token %q", shell, tok)
				}
			}
			for _, flagName := range longFlags {
				wantFlag := "--" + flagName
				if shell == Fish {
					wantFlag = "-l " + flagName
				}
				if !strings.Contains(script, wantFlag) {
					t.Errorf("%s script missing flag %q", shell, wantFlag)
				}
			}
			for _, marker := range shellMarkers[shell] {
				if !strings.Contains(script, marker) {
					t.Errorf("%s script missing shell marker %q", shell, marker)
				}
			}
			for _, hidden := range hiddenNames {
				if strings.Contains(script, hidden) {
					t.Errorf("%s script leaked hidden command %q", shell, hidden)
				}
			}

			syntaxCheckShell(t, string(shell), script)
		})
	}
}

func syntaxCheckShell(t *testing.T, shell, script string) {
	t.Helper()
	bin, err := exec.LookPath(shell)
	if err != nil {
		t.Logf("skipping %s -n syntax check: %s not found in PATH", shell, shell)
		return
	}
	path := filepath.Join(t.TempDir(), "ashore."+shell)
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-n", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s -n failed: %v\noutput:\n%s", shell, err, string(out))
	}
}

func TestGenerateBashRuntimeBehavior(t *testing.T) {
	bashBin, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found in PATH")
	}

	script, err := Generate("bash", sampleCommands())
	if err != nil {
		t.Fatalf("Generate(bash) failed: %v", err)
	}
	scriptPath := filepath.Join(t.TempDir(), "ashore.bash")
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		words     string
		cword     string
		wantWords []string
	}{
		{
			name:      "top-level commands",
			words:     `(ashore "")`,
			cword:     "1",
			wantWords: []string{"start", "k8s", "mount", "config", "completion", "version"},
		},
		{
			name:      "k8s subcommands",
			words:     `(ashore k8s "")`,
			cword:     "2",
			wantWords: []string{"start", "stop", "restart", "status", "logs", "load", "use", "kubeconfig", "reset"},
		},
		{
			name:      "k8s start flags",
			words:     `(ashore k8s start --)`,
			cword:     "3",
			wantWords: []string{"--no-kubeconfig", "--verbose", "--help"},
		},
		{
			name:      "k8s stop flags",
			words:     `(ashore k8s stop --)`,
			cword:     "3",
			wantWords: []string{"--force", "--help"},
		},
		{
			name:      "k8s status flags",
			words:     `(ashore k8s status --)`,
			cword:     "3",
			wantWords: []string{"--json", "--help"},
		},
		{
			name:      "k8s logs flags",
			words:     `(ashore k8s logs --)`,
			cword:     "3",
			wantWords: []string{"--follow", "--tail", "--all", "--help"},
		},
		{
			name:      "k8s reset flags",
			words:     `(ashore k8s reset --)`,
			cword:     "3",
			wantWords: []string{"--yes", "--help"},
		},
		{
			name:      "mount subcommands",
			words:     `(ashore mount "")`,
			cword:     "2",
			wantWords: []string{"ls", "add", "rm"},
		},
		{
			name:      "config subcommands",
			words:     `(ashore config "")`,
			cword:     "2",
			wantWords: []string{"show", "set", "edit", "path"},
		},
		{
			name:      "config set keys",
			words:     `(ashore config set "")`,
			cword:     "3",
			wantWords: []string{"memory", "image", "volume", "auto-publish", "menu", "socket", "volume-dir", "cache-dir", "k8s", "k8s.image", "k8s.volume", "k8s.port", "k8s.memory", "k8s.auto-publish"},
		},
		{
			name:      "config set keys after --restart",
			words:     `(ashore config set --restart "")`,
			cword:     "4",
			wantWords: []string{"memory", "auto-publish", "menu"},
		},
		{
			name:      "config set boolean values for auto-publish",
			words:     `(ashore config set auto-publish "")`,
			cword:     "4",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "config set boolean values for menu after --restart",
			words:     `(ashore config set --restart menu "")`,
			cword:     "5",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "config set boolean values for k8s",
			words:     `(ashore config set k8s "")`,
			cword:     "4",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "config set boolean values for k8s.enabled",
			words:     `(ashore config set k8s.enabled "")`,
			cword:     "4",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "config set boolean values for kubernetes",
			words:     `(ashore config set kubernetes "")`,
			cword:     "4",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "config set boolean values for k8s.auto-publish",
			words:     `(ashore config set k8s.auto-publish "")`,
			cword:     "4",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "config set boolean values for k8s.autopublish",
			words:     `(ashore config set k8s.autopublish "")`,
			cword:     "4",
			wantWords: []string{"true", "false"},
		},
		{
			name:      "completion shells",
			words:     `(ashore completion "")`,
			cword:     "2",
			wantWords: []string{"zsh", "bash", "fish"},
		},
		{
			name:      "start flags",
			words:     `(ashore start --)`,
			cword:     "2",
			wantWords: []string{"--no-menu", "--no-context", "--k8s", "--verbose", "--help"},
		},
		{
			name:      "logs flags",
			words:     `(ashore logs --)`,
			cword:     "2",
			wantWords: []string{"--follow", "--tail", "--all", "--menu", "--k8s", "--help"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			harness := `source "$1"; COMP_WORDS=` + tc.words + `; COMP_CWORD=` + tc.cword + `; _ashore_completions; printf '%s\n' "${COMPREPLY[@]}"`
			cmd := exec.Command(bashBin, "-c", harness, "bash", scriptPath)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("bash runtime check failed: %v\noutput:\n%s", err, string(out))
			}
			got := strings.Fields(string(out))
			for _, want := range tc.wantWords {
				if !slices.Contains(got, want) {
					t.Errorf("COMPREPLY = %v, missing %q", got, want)
				}
			}
		})
	}
}

func TestGenerateUnsupportedShell(t *testing.T) {
	for _, bad := range []string{"", "pwsh", "sh", "ZSH", "csh"} {
		if _, err := Generate(bad, sampleCommands()); err == nil {
			t.Errorf("Generate(%q) succeeded, want error", bad)
		} else if !strings.Contains(err.Error(), ErrUnsupportedShell.Error()) {
			t.Errorf("Generate(%q) error = %v, want %v", bad, err, ErrUnsupportedShell)
		}
	}
}

func TestFilterPublicCommands(t *testing.T) {
	in := []CommandSpec{
		{Name: "", Summary: "empty"},
		{Name: "  ", Summary: "blank"},
		{Name: "__engine", Summary: "hidden"},
		{Name: "__menu", Summary: "hidden"},
		{Name: "start", Summary: "start\n  Ashore\tnow"},
		{Name: "start", Summary: "duplicate"},
		{Name: "stop", Summary: "stop Ashore"},
	}
	got := filterPublicCommands(in)
	want := []CommandSpec{
		{Name: "start", Summary: "start Ashore now"},
		{Name: "stop", Summary: "stop Ashore"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("filterPublicCommands() = %+v, want %+v", got, want)
	}
}
