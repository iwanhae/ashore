package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func setTempStateDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ashore-cli-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("ASHORE_STATE_DIR", dir)
	return dir
}

func TestHelpAndFlagRejection(t *testing.T) {
	setTempStateDir(t)

	for _, cmd := range []string{"start", "stop", "restart", "status", "mount", "config", "use", "logs", "doctor", "reset"} {
		var out, errBuf bytes.Buffer
		code := run([]string{cmd, "--help"}, strings.NewReader(""), &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s --help returned %d (stdout=%q stderr=%q)", cmd, code, out.String(), errBuf.String())
		}
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"stop", "--bogus"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("stop --bogus returned %d, want 2", code)
	}
	errBuf.Reset()
	if code := run([]string{"start", "extra"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("start extra returned %d, want 2", code)
	}
	errBuf.Reset()
	if code := run([]string{"menu"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("removed menu command returned %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "no longer a standalone command") {
		t.Fatalf("unexpected menu message: %q", errBuf.String())
	}
}

func TestVersionAndRootHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("version returned %d", code)
	}
	if !strings.HasPrefix(out.String(), "ashore ") {
		t.Fatalf("version output = %q", out.String())
	}

	out.Reset()
	if code := run([]string{"--help"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("--help returned %d", code)
	}
	if strings.Contains(out.String(), "__engine") || strings.Contains(out.String(), "__menu") {
		t.Fatalf("internal commands leaked into help:\n%s", out.String())
	}
}

func TestMountAndConfigFlow(t *testing.T) {
	dir := setTempStateDir(t)
	hostDir := t.TempDir()

	var out, errBuf bytes.Buffer
	if code := run([]string{"mount", "add", hostDir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount add returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	if code := run([]string{"mount"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount ls returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), hostDir) {
		t.Fatalf("mount ls missing %s:\n%s", hostDir, out.String())
	}

	out.Reset()
	if code := run([]string{"config", "set", "memory", "4g"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config set returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	if code := run([]string{"config", "show"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config show returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "4096 MB") {
		t.Fatalf("config show = %s", out.String())
	}

	out.Reset()
	if code := run([]string{"mount", "rm", hostDir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount rm returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	if code := run([]string{"config", "path"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config path returned %d", code)
	}
	if strings.TrimSpace(out.String()) != filepath.Join(dir, "config.json") {
		t.Fatalf("config path = %q", out.String())
	}
}

func TestStatusStoppedExitsNonZero(t *testing.T) {
	setTempStateDir(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"status"}, strings.NewReader(""), &out, &errBuf)
	if code != 1 {
		t.Fatalf("stopped status returned %d, want 1", code)
	}
	if !strings.Contains(out.String(), "Status:   stopped") {
		t.Fatalf("status output = %q", out.String())
	}
}

func TestParseFlagsInterspersed(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		maxPositional  int
		wantCode       int
		wantOK         bool
		wantRestart    bool
		wantTail       int
		wantPos        []string
		wantStderrPart string
	}{
		{
			name:          "leading bool flag",
			args:          []string{"--restart", "pos1"},
			maxPositional: 1,
			wantOK:        true,
			wantRestart:   true,
			wantTail:      100,
			wantPos:       []string{"pos1"},
		},
		{
			name:          "trailing bool flag",
			args:          []string{"pos1", "--restart"},
			maxPositional: 1,
			wantOK:        true,
			wantRestart:   true,
			wantTail:      100,
			wantPos:       []string{"pos1"},
		},
		{
			name:          "bool flag between positionals",
			args:          []string{"pos1", "--restart", "pos2"},
			maxPositional: 2,
			wantOK:        true,
			wantRestart:   true,
			wantTail:      100,
			wantPos:       []string{"pos1", "pos2"},
		},
		{
			name:          "inline bool flag false",
			args:          []string{"pos1", "--restart=false"},
			maxPositional: 1,
			wantOK:        true,
			wantRestart:   false,
			wantTail:      100,
			wantPos:       []string{"pos1"},
		},
		{
			name:          "trailing value flag separate arg",
			args:          []string{"pos1", "-n", "42"},
			maxPositional: 1,
			wantOK:        true,
			wantTail:      42,
			wantPos:       []string{"pos1"},
		},
		{
			name:          "trailing value flag equals syntax",
			args:          []string{"pos1", "--tail=25"},
			maxPositional: 1,
			wantOK:        true,
			wantTail:      25,
			wantPos:       []string{"pos1"},
		},
		{
			name:          "value flag with negative integer after positional",
			args:          []string{"pos1", "-n", "-5"},
			maxPositional: 1,
			wantOK:        true,
			wantTail:      -5,
			wantPos:       []string{"pos1"},
		},
		{
			name:           "dangling value flag after positional",
			args:           []string{"pos1", "-n"},
			maxPositional:  1,
			wantCode:       2,
			wantOK:         false,
			wantStderrPart: "flag needs an argument",
		},
		{
			name:           "unknown trailing flag",
			args:           []string{"pos1", "--bogus"},
			maxPositional:  1,
			wantCode:       2,
			wantOK:         false,
			wantStderrPart: "flag provided but not defined",
		},
		{
			name:           "bad flag syntax after positional",
			args:           []string{"pos1", "---bad"},
			maxPositional:  1,
			wantCode:       2,
			wantOK:         false,
			wantStderrPart: "bad flag syntax",
		},
		{
			name:           "excess positional with trailing flag",
			args:           []string{"pos1", "pos2", "--restart"},
			maxPositional:  1,
			wantCode:       2,
			wantOK:         false,
			wantStderrPart: `unexpected argument "pos2"`,
		},
		{
			name:          "double dash treats dash-prefixed arg as positional",
			args:          []string{"--", "-weird"},
			maxPositional: 1,
			wantOK:        true,
			wantTail:      100,
			wantPos:       []string{"-weird"},
		},
		{
			name:          "flag before double dash and flag-like positional after",
			args:          []string{"--restart", "--", "--bogus"},
			maxPositional: 1,
			wantOK:        true,
			wantRestart:   true,
			wantTail:      100,
			wantPos:       []string{"--bogus"},
		},
		{
			name:          "positional before double dash and flag after",
			args:          []string{"pos1", "--", "--restart"},
			maxPositional: 2,
			wantOK:        true,
			wantRestart:   false,
			wantTail:      100,
			wantPos:       []string{"pos1", "--restart"},
		},
		{
			name:          "help after double dash is positional",
			args:          []string{"--", "--help"},
			maxPositional: 1,
			wantOK:        true,
			wantTail:      100,
			wantPos:       []string{"--help"},
		},
		{
			name:          "single dash is positional",
			args:          []string{"-", "--restart"},
			maxPositional: 1,
			wantOK:        true,
			wantRestart:   true,
			wantTail:      100,
			wantPos:       []string{"-"},
		},
		{
			name:          "trailing --help",
			args:          []string{"pos1", "--help"},
			maxPositional: 1,
			wantCode:      0,
			wantOK:        false,
		},
		{
			name:          "trailing -h",
			args:          []string{"pos1", "-h"},
			maxPositional: 1,
			wantCode:      0,
			wantOK:        false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var restart bool
			tail := 100
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.BoolVar(&restart, "restart", false, "restart")
			fs.IntVar(&tail, "n", 100, "tail")
			fs.IntVar(&tail, "tail", 100, "tail")

			var stderr bytes.Buffer
			code, ok := parseFlags(fs, tc.args, tc.maxPositional, &stderr)
			if code != tc.wantCode || ok != tc.wantOK {
				t.Fatalf("parseFlags(%v) = (%d, %v), want (%d, %v); stderr=%q",
					tc.args, code, ok, tc.wantCode, tc.wantOK, stderr.String())
			}
			if tc.wantStderrPart != "" && !strings.Contains(stderr.String(), tc.wantStderrPart) {
				t.Fatalf("stderr = %q, want substring %q", stderr.String(), tc.wantStderrPart)
			}
			if !tc.wantOK {
				return
			}
			if restart != tc.wantRestart {
				t.Fatalf("restart = %v, want %v", restart, tc.wantRestart)
			}
			if tail != tc.wantTail {
				t.Fatalf("tail = %d, want %d", tail, tc.wantTail)
			}
			if !slices.Equal(fs.Args(), tc.wantPos) {
				t.Fatalf("fs.Args() = %v, want %v", fs.Args(), tc.wantPos)
			}
		})
	}
}

func TestMountAndConfigTrailingFlags(t *testing.T) {
	setTempStateDir(t)
	hostDir1 := t.TempDir()
	hostDir2 := t.TempDir()

	var out, errBuf bytes.Buffer
	// mount add <dir> --restart
	if code := run([]string{"mount", "add", hostDir1, "--restart"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount add <dir> --restart returned %d: %s", code, errBuf.String())
	}

	// mount add --restart <dir>
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "add", "--restart", hostDir2}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount add --restart <dir> returned %d: %s", code, errBuf.String())
	}

	// Verify both mounts are listed
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "ls"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount ls returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), hostDir1) || !strings.Contains(out.String(), hostDir2) {
		t.Fatalf("mount ls missing added dirs:\n%s", out.String())
	}

	// mount rm <dir> --restart
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "rm", hostDir1, "--restart"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount rm <dir> --restart returned %d: %s", code, errBuf.String())
	}

	// config set memory 4g --restart
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"config", "set", "memory", "4g", "--restart"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config set memory 4g --restart returned %d: %s", code, errBuf.String())
	}

	// config set menu false --restart
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"config", "set", "menu", "false", "--restart"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config set menu false --restart returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"config", "show"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config show returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "4096 MB") {
		t.Fatalf("config show missing 4096 MB:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Menu bar:     false") {
		t.Fatalf("config show missing Menu bar: false:\n%s", out.String())
	}

	// Unknown trailing flags must still be rejected with exit code 2
	for _, args := range [][]string{
		{"mount", "add", hostDir1, "--bogus"},
		{"mount", "rm", hostDir2, "--bogus"},
		{"config", "set", "memory", "4g", "--bogus"},
		{"mount", "add", hostDir1, "--", "--restart"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(args, strings.NewReader(""), &out, &errBuf); code != 2 {
			t.Fatalf("%v returned %d, want 2 (stderr=%q)", args, code, errBuf.String())
		}
	}

	// -- terminator allows a dash-prefixed directory path
	dashParent := t.TempDir()
	dashDir := filepath.Join(dashParent, "-weird")
	if err := os.Mkdir(dashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dashParent)
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "add", "--", "-weird"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount add -- -weird returned %d: %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "rm", "--restart", "--", "-weird"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount rm --restart -- -weird returned %d: %s", code, errBuf.String())
	}

	// --help before and after positional args exits 0
	for _, args := range [][]string{
		{"mount", "add", "--help"},
		{"mount", "add", hostDir1, "--help"},
		{"mount", "rm", "--help"},
		{"mount", "rm", hostDir1, "--help"},
		{"config", "set", "--help"},
		{"config", "set", "memory", "4g", "--help"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(args, strings.NewReader(""), &out, &errBuf); code != 0 {
			t.Fatalf("%v returned %d, want 0 (stderr=%q)", args, code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "Usage:") {
			t.Fatalf("%v missing usage in stderr: %q", args, errBuf.String())
		}
	}
}

func TestEditorCommand(t *testing.T) {
	t.Run("simple editor", func(t *testing.T) {
		cmd := editorCommand("vi", "/tmp/config.json")
		wantArgs := []string{"sh", "-c", `vi "$1"`, "sh", "/tmp/config.json"}
		if !slices.Equal(cmd.Args, wantArgs) {
			t.Fatalf("cmd.Args = %q, want %q", cmd.Args, wantArgs)
		}
	})

	t.Run("editor with flags", func(t *testing.T) {
		cmd := editorCommand("code --wait", "/tmp/my config.json")
		wantArgs := []string{"sh", "-c", `code --wait "$1"`, "sh", "/tmp/my config.json"}
		if !slices.Equal(cmd.Args, wantArgs) {
			t.Fatalf("cmd.Args = %q, want %q", cmd.Args, wantArgs)
		}
	})

	t.Run("quoted path with spaces and flags", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "My Editors")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(dir, "my editor.sh")
		outFile := filepath.Join(dir, "args.txt")
		body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + outFile + "'\n"
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}

		target := filepath.Join(dir, "config file.json")
		editor := `"` + script + `" --wait`
		cmd := editorCommand(editor, target)
		wantArgs := []string{"sh", "-c", editor + ` "$1"`, "sh", target}
		if !slices.Equal(cmd.Args, wantArgs) {
			t.Fatalf("cmd.Args = %q, want %q", cmd.Args, wantArgs)
		}
		if err := cmd.Run(); err != nil {
			t.Fatalf("cmd.Run() failed: %v", err)
		}
		got, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatal(err)
		}
		wantOut := "--wait\n" + target + "\n"
		if string(got) != wantOut {
			t.Fatalf("script args = %q, want %q", string(got), wantOut)
		}
	})

	t.Run("unquoted executable path with spaces", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Visual Studio Code.app", "bin")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(dir, "code")
		outFile := filepath.Join(t.TempDir(), "args.txt")
		body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + outFile + "'\n"
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}

		target := filepath.Join(dir, "config.json")
		cmd := editorCommand(script, target)
		wantArgs := []string{script, target}
		if !slices.Equal(cmd.Args, wantArgs) {
			t.Fatalf("cmd.Args = %q, want %q", cmd.Args, wantArgs)
		}
		if err := cmd.Run(); err != nil {
			t.Fatalf("cmd.Run() failed: %v", err)
		}
		got, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != target+"\n" {
			t.Fatalf("script args = %q, want %q", string(got), target+"\n")
		}
	})
}

func TestMountAddRejectsDuplicateGuest(t *testing.T) {
	setTempStateDir(t)
	hostDir1 := t.TempDir()
	hostDir2 := t.TempDir()

	var out, errBuf bytes.Buffer
	if code := run([]string{"mount", "add", hostDir1 + ":/work"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("first mount add returned %d: %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "add", hostDir2 + ":/work"}, strings.NewReader(""), &out, &errBuf); code != 1 {
		t.Fatalf("duplicate guest mount add returned %d, want 1 (stdout=%q stderr=%q)", code, out.String(), errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "duplicate guest mount path") {
		t.Fatalf("stderr = %q, want duplicate guest mount path error", errBuf.String())
	}

	// Config remains valid with only the original mount.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"mount", "ls"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mount ls returned %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), hostDir1) || strings.Contains(out.String(), hostDir2) {
		t.Fatalf("unexpected mounts after rejected add:\n%s", out.String())
	}
}

func TestStopWhenNotRunningCapturesOutput(t *testing.T) {
	setTempStateDir(t)
	var out, errBuf bytes.Buffer
	if code := run([]string{"stop"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("stop returned %d, want 0 (stderr=%q)", code, errBuf.String())
	}
	if out.String() != "Ashore is not running\n" {
		t.Fatalf("stop stdout = %q, want %q", out.String(), "Ashore is not running\n")
	}
	if errBuf.Len() != 0 {
		t.Fatalf("stop stderr = %q, want empty", errBuf.String())
	}
}

func TestInstallScriptEntitlementsMatch(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")

	want, err := os.ReadFile(filepath.Join(repoRoot, "entitlements.plist"))
	if err != nil {
		t.Fatalf("read entitlements.plist: %v", err)
	}
	script, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "install.sh"))
	if err != nil {
		t.Fatalf("read scripts/install.sh: %v", err)
	}

	startMarker := []byte("cat >\"$workdir/entitlements.plist\" <<'EOF'\n")
	start := bytes.Index(script, startMarker)
	if start < 0 {
		t.Fatal("scripts/install.sh missing entitlements.plist heredoc start")
	}
	body := script[start+len(startMarker):]
	endMarker := []byte("\nEOF\n")
	end := bytes.Index(body, endMarker)
	if end < 0 {
		t.Fatal("scripts/install.sh missing entitlements.plist heredoc end")
	}
	got := body[:end+1] // keep trailing newline of plist content

	if !bytes.Equal(got, want) {
		t.Fatalf("scripts/install.sh entitlements.plist heredoc drifted from entitlements.plist:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRegisteredCommands(t *testing.T) {
	cmds := registeredCommands()
	got := make([]string, 0, len(cmds))
	for _, c := range cmds {
		if strings.HasPrefix(c.name, "__") {
			t.Fatalf("internal command %q leaked into registeredCommands()", c.name)
		}
		if c.run == nil {
			t.Fatalf("command %q registered with nil run handler", c.name)
		}
		got = append(got, c.name)
	}

	want := []string{
		"start", "stop", "restart", "status",
		"mount", "config", "use",
		"logs", "doctor", "reset", "version",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("registeredCommands() = %v, want %v", got, want)
	}

	var buf bytes.Buffer
	usage(&buf)
	wantUsage := `Ashore runs Docker Engine on macOS without a Linux virtual machine.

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
`
	if buf.String() != wantUsage {
		t.Fatalf("usage() mismatch:\ngot:\n%s\nwant:\n%s", buf.String(), wantUsage)
	}
}
