package ashore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseScriptNextVersion(t *testing.T) {
	scriptPath, err := filepath.Abs("scripts/release.sh")
	if err != nil {
		t.Fatalf("resolve release.sh path: %v", err)
	}

	cases := []struct {
		name    string
		tag     string
		commits []string
		env     []string
		want    string
		wantErr bool
	}{
		{
			name:    "no prior tag defaults to v0.1.0",
			commits: []string{"feat: initial commit"},
			want:    "v0.1.0",
		},
		{
			name:    "fix commit bumps patch",
			tag:     "v0.1.1",
			commits: []string{"fix: handle nil config"},
			want:    "v0.1.2",
		},
		{
			name:    "non-conventional commit bumps patch",
			tag:     "v0.1.1",
			commits: []string{"Update README"},
			want:    "v0.1.2",
		},
		{
			name:    "feat in body only does not bump minor",
			tag:     "v0.1.1",
			commits: []string{"docs: update notes\n\nfeat: mentioned in body"},
			want:    "v0.1.2",
		},
		{
			name:    "feature prefix is not feat",
			tag:     "v0.1.1",
			commits: []string{"feature: non-standard type"},
			want:    "v0.1.2",
		},
		{
			name:    "feat bumps minor",
			tag:     "v0.1.1",
			commits: []string{"feat: add autostart"},
			want:    "v0.2.0",
		},
		{
			name: "scoped feat mixed with fixes bumps minor",
			tag:  "v1.2.3",
			commits: []string{
				"fix: patch race",
				"feat(menu): add context switcher",
				"chore: bump deps",
			},
			want: "v1.3.0",
		},
		{
			name:    "breaking bang from 0.x bumps major to 1.0.0",
			tag:     "v0.1.1",
			commits: []string{"feat!: redesign CLI"},
			want:    "v1.0.0",
		},
		{
			name: "breaking scoped fix overrides feat and bumps major",
			tag:  "v1.2.3",
			commits: []string{
				"feat: add completion",
				"fix(cli)!: change exit code",
			},
			want: "v2.0.0",
		},
		{
			name:    "BREAKING CHANGE footer from 0.x bumps major",
			tag:     "v0.4.2",
			commits: []string{"refactor(config): simplify schema\n\nBREAKING CHANGE: drop old key"},
			want:    "v1.0.0",
		},
		{
			name:    "BREAKING-CHANGE footer bumps major",
			tag:     "v1.0.0",
			commits: []string{"chore: remove deprecated flag\n\nBREAKING-CHANGE: --legacy removed"},
			want:    "v2.0.0",
		},
		{
			name:    "VERSION override wins even when HEAD is tagged",
			tag:     "v0.1.1",
			commits: nil,
			env:     []string{"VERSION=v1.0.0"},
			want:    "v1.0.0",
		},
		{
			name:    "invalid VERSION override fails",
			tag:     "v0.1.1",
			commits: []string{"fix: bug"},
			env:     []string{"VERSION=1.0.0"},
			wantErr: true,
		},
		{
			name:    "HEAD already tagged without override fails",
			tag:     "v0.1.1",
			commits: nil,
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			gitRun(t, repo, "init", "-q")
			gitRun(t, repo, "config", "user.email", "test@example.com")
			gitRun(t, repo, "config", "user.name", "Test")
			gitRun(t, repo, "commit", "--allow-empty", "-q", "-m", "chore: base")
			if tc.tag != "" {
				gitRun(t, repo, "tag", "-a", tc.tag, "-m", "Release "+tc.tag)
			}
			for _, msg := range tc.commits {
				gitRun(t, repo, "commit", "--allow-empty", "-q", "-m", msg)
			}

			cmd := exec.Command(scriptPath, "--next-version")
			cmd.Dir = repo
			// Strip VERSION from inherited environment so host env doesn't leak.
			for _, kv := range os.Environ() {
				if !strings.HasPrefix(kv, "VERSION=") {
					cmd.Env = append(cmd.Env, kv)
				}
			}
			cmd.Env = append(cmd.Env, tc.env...)

			out, err := cmd.CombinedOutput()
			got := strings.TrimSpace(string(out))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got success with output %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("release.sh --next-version failed: %v\noutput: %s", err, got)
			}
			if got != tc.want {
				t.Fatalf("got version %q, want %q", got, tc.want)
			}
		})
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
