package autostart

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestBuildPATH(t *testing.T) {
	wantDefault := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	if got := BuildPATH(""); got != wantDefault {
		t.Fatalf("BuildPATH(\"\") = %q, want %q", got, wantDefault)
	}

	got := BuildPATH("/Users/dev/.local/bin:/opt/homebrew/bin/:.:relative/bin:/usr/bin:/Users/dev/.local/bin:")
	want := wantDefault + ":/Users/dev/.local/bin"
	if got != want {
		t.Fatalf("BuildPATH(custom) = %q, want %q", got, want)
	}
}

func TestRenderAndParsePlist(t *testing.T) {
	binPath := "/usr/local/bin/ashore"
	stateDir := "/Users/tester/.ashore"
	raw, err := RenderPlist(binPath, stateDir, "/Users/tester/.docker/bin:/usr/bin")
	if err != nil {
		t.Fatalf("RenderPlist failed: %v", err)
	}

	text := string(raw)
	for _, want := range []string{
		"<key>Label</key>",
		"<string>io.github.iwanhae.ashore</string>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>KeepAlive</key>\n\t<false/>",
		"<key>AbandonProcessGroup</key>\n\t<true/>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("rendered plist missing %q:\n%s", want, text)
		}
	}

	p, err := ParsePlist(raw)
	if err != nil {
		t.Fatalf("ParsePlist failed: %v", err)
	}
	if p.Label != Label {
		t.Fatalf("Label = %q, want %q", p.Label, Label)
	}
	wantArgs := []string{binPath, "start"}
	if !slices.Equal(p.ProgramArguments, wantArgs) {
		t.Fatalf("ProgramArguments = %v, want %v", p.ProgramArguments, wantArgs)
	}
	if !p.RunAtLoad {
		t.Fatalf("RunAtLoad = false, want true")
	}
	if p.KeepAlive {
		t.Fatalf("KeepAlive = true, want false")
	}
	if !p.AbandonProcessGroup {
		t.Fatalf("AbandonProcessGroup = false, want true")
	}
	wantLog := filepath.Join(stateDir, LogFile)
	if p.StandardOutPath != wantLog || p.StandardErrorPath != wantLog {
		t.Fatalf("log paths = (%q, %q), want %q", p.StandardOutPath, p.StandardErrorPath, wantLog)
	}
	wantPATH := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:/Users/tester/.docker/bin"
	if p.EnvironmentVariables["PATH"] != wantPATH {
		t.Fatalf("PATH = %q, want %q", p.EnvironmentVariables["PATH"], wantPATH)
	}

	if runtime.GOOS == "darwin" {
		if plutil, err := exec.LookPath("plutil"); err == nil {
			tmp := filepath.Join(t.TempDir(), PlistFileName)
			if err := os.WriteFile(tmp, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(plutil, "-lint", tmp).CombinedOutput(); err != nil {
				t.Fatalf("plutil -lint failed: %v\n%s", err, string(out))
			}
		}
	}
}

func TestRenderAndParsePlistXMLEscaping(t *testing.T) {
	dir := filepath.Join(t.TempDir(), `A&B <"special"> 'dir'`)
	binPath := filepath.Join(dir, "ashore&1")
	stateDir := filepath.Join(dir, "state<1>")
	customPath := filepath.Join(dir, "bin&tools")

	raw, err := RenderPlist(binPath, stateDir, customPath)
	if err != nil {
		t.Fatalf("RenderPlist failed: %v", err)
	}
	if !strings.Contains(string(raw), "&amp;") || !strings.Contains(string(raw), "&lt;") {
		t.Fatalf("expected XML escaping in rendered plist:\n%s", string(raw))
	}

	p, err := ParsePlist(raw)
	if err != nil {
		t.Fatalf("ParsePlist failed: %v", err)
	}
	if len(p.ProgramArguments) != 2 || p.ProgramArguments[0] != binPath || p.ProgramArguments[1] != "start" {
		t.Fatalf("ProgramArguments = %q, want [%q, \"start\"]", p.ProgramArguments, binPath)
	}
	if p.StandardOutPath != filepath.Join(stateDir, LogFile) {
		t.Fatalf("StandardOutPath = %q, want %q", p.StandardOutPath, filepath.Join(stateDir, LogFile))
	}
	if !strings.Contains(p.EnvironmentVariables["PATH"], customPath) {
		t.Fatalf("PATH = %q, want to contain %q", p.EnvironmentVariables["PATH"], customPath)
	}
}

func TestParsePlistRejectsInvalidXML(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"empty", ""},
		{"corrupt xml", "<plist><dict><key>Label</key><string>x"},
		{"wrong root", "<other><dict></dict></other>"},
		{"missing dict", "<plist><array></array></plist>"},
		{"unexpected tag in dict", "<plist><dict><string>orphan</string></dict></plist>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParsePlist([]byte(tc.body)); err == nil {
				t.Fatalf("ParsePlist(%s) succeeded, want error", tc.name)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	tmpDir := t.TempDir()
	plistPath := filepath.Join(tmpDir, PlistFileName)
	binA := filepath.Join(tmpDir, "ashore-a")
	binB := filepath.Join(tmpDir, "ashore-b")
	for _, p := range []string{binA, binB} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	binLink := filepath.Join(tmpDir, "ashore-link")
	if err := os.Symlink(binA, binLink); err != nil {
		t.Fatal(err)
	}

	t.Run("not installed", func(t *testing.T) {
		info, err := Status(plistPath, binA)
		if err != nil {
			t.Fatalf("Status returned error: %v", err)
		}
		if info.Enabled {
			t.Fatalf("Enabled = true, want false")
		}
		if info.PlistPath != plistPath {
			t.Fatalf("PlistPath = %q, want %q", info.PlistPath, plistPath)
		}
	})

	t.Run("enabled and matching", func(t *testing.T) {
		raw, err := RenderPlist(binA, tmpDir, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plistPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}

		info, err := Status(plistPath, binA)
		if err != nil {
			t.Fatalf("Status returned error: %v", err)
		}
		if !info.Enabled || !info.BinaryExists || !info.BinaryMatches || info.BinaryPath != binA {
			t.Fatalf("unexpected info: %+v", info)
		}

		// Symlink pointing to the same target matches.
		infoLink, err := Status(plistPath, binLink)
		if err != nil {
			t.Fatalf("Status(link) returned error: %v", err)
		}
		if !infoLink.BinaryMatches || !infoLink.BinaryExists {
			t.Fatalf("expected symlink to match, got %+v", infoLink)
		}
	})

	t.Run("enabled with mismatched binary", func(t *testing.T) {
		info, err := Status(plistPath, binB)
		if err != nil {
			t.Fatalf("Status returned error: %v", err)
		}
		if !info.Enabled || !info.BinaryExists || info.BinaryMatches {
			t.Fatalf("expected Enabled=true, BinaryExists=true, BinaryMatches=false; got %+v", info)
		}
	})

	t.Run("enabled with missing binary", func(t *testing.T) {
		missingBin := filepath.Join(tmpDir, "does-not-exist")
		raw, err := RenderPlist(missingBin, tmpDir, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plistPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}

		info, err := Status(plistPath, binA)
		if err != nil {
			t.Fatalf("Status returned error: %v", err)
		}
		if !info.Enabled || info.BinaryExists || info.BinaryMatches || info.BinaryPath != missingBin {
			t.Fatalf("expected Enabled=true, BinaryExists=false, BinaryMatches=false; got %+v", info)
		}
	})

	t.Run("malformed plist", func(t *testing.T) {
		if err := os.WriteFile(plistPath, []byte("not xml"), 0o644); err != nil {
			t.Fatal(err)
		}
		info, err := Status(plistPath, binA)
		if err == nil {
			t.Fatal("expected parse error for malformed plist")
		}
		if !info.Enabled {
			t.Fatalf("expected Enabled=true when plist file exists, got %+v", info)
		}
	})
}

func TestManagerEnableAndDisable(t *testing.T) {
	if runtime.GOOS != "darwin" {
		m := &Manager{PlistPath: filepath.Join(t.TempDir(), PlistFileName)}
		if err := m.Enable(t.TempDir(), "/usr/local/bin/ashore"); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("Enable on %s = %v, want ErrUnsupported", runtime.GOOS, err)
		}
		if err := m.Disable(); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("Disable on %s = %v, want ErrUnsupported", runtime.GOOS, err)
		}
		return
	}

	type call struct {
		name string
		args []string
	}

	t.Run("fresh enable then re-enable then disable", func(t *testing.T) {
		tmp := t.TempDir()
		plistPath := filepath.Join(tmp, "LaunchAgents", PlistFileName)
		stateDir := filepath.Join(tmp, "state")
		binPath := filepath.Join(tmp, "ashore")
		if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		var calls []call
		m := &Manager{
			PlistPath: plistPath,
			GetUID:    func() int { return 501 },
			EnvPath:   func() string { return "/Users/dev/bin" },
			Run: func(name string, args ...string) ([]byte, error) {
				calls = append(calls, call{name: name, args: slices.Clone(args)})
				return nil, nil
			},
		}

		if err := m.Enable(stateDir, binPath); err != nil {
			t.Fatalf("Enable failed: %v", err)
		}
		if len(calls) != 1 || calls[0].name != "launchctl" || !slices.Equal(calls[0].args, []string{"bootstrap", "gui/501", plistPath}) {
			t.Fatalf("unexpected fresh enable calls: %+v", calls)
		}

		info, err := m.Status(binPath)
		if err != nil {
			t.Fatalf("Status failed: %v", err)
		}
		if !info.Enabled || !info.BinaryExists || !info.BinaryMatches {
			t.Fatalf("unexpected status after Enable: %+v", info)
		}

		// Re-enabling unloads before bootstrapping.
		calls = nil
		if err := m.Enable(stateDir, binPath); err != nil {
			t.Fatalf("re-Enable failed: %v", err)
		}
		if len(calls) != 2 ||
			!slices.Equal(calls[0].args, []string{"bootout", "gui/501", plistPath}) ||
			!slices.Equal(calls[1].args, []string{"bootstrap", "gui/501", plistPath}) {
			t.Fatalf("unexpected re-enable calls: %+v", calls)
		}

		// Disable unloads and removes the plist.
		calls = nil
		if err := m.Disable(); err != nil {
			t.Fatalf("Disable failed: %v", err)
		}
		if len(calls) != 1 || !slices.Equal(calls[0].args, []string{"bootout", "gui/501", plistPath}) {
			t.Fatalf("unexpected disable calls: %+v", calls)
		}
		if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
			t.Fatalf("plist should be removed after Disable, err=%v", err)
		}

		// Second Disable is an idempotent no-op.
		calls = nil
		if err := m.Disable(); err != nil {
			t.Fatalf("second Disable failed: %v", err)
		}
		if len(calls) != 0 {
			t.Fatalf("expected no launchctl calls when already disabled, got %+v", calls)
		}
	})

	t.Run("enable ignores already-loaded and retries cleanly", func(t *testing.T) {
		tmp := t.TempDir()
		plistPath := filepath.Join(tmp, PlistFileName)
		stateDir := filepath.Join(tmp, "state")

		var calls []string
		bootstrapCount := 0
		m := &Manager{
			PlistPath: plistPath,
			GetUID:    func() int { return 502 },
			EnvPath:   func() string { return "" },
			Run: func(name string, args ...string) ([]byte, error) {
				calls = append(calls, strings.Join(args, " "))
				if args[0] == "bootstrap" {
					bootstrapCount++
					if bootstrapCount == 1 {
						return []byte("Bootstrap failed: 37: Operation already in progress"), errors.New("exit status 37")
					}
				}
				return nil, nil
			},
		}

		if err := m.Enable(stateDir, "/usr/local/bin/ashore"); err != nil {
			t.Fatalf("Enable should recover from already-loaded: %v", err)
		}
		want := []string{
			"bootstrap gui/502 " + plistPath,
			"bootout gui/502 " + plistPath,
			"bootstrap gui/502 " + plistPath,
		}
		if !slices.Equal(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("disable ignores not-loaded errors", func(t *testing.T) {
		for _, msg := range []string{
			"Boot-out failed: 3: No such process",
			"Boot-out failed: 5: Input/output error",
			"Could not find service \"io.github.iwanhae.ashore\" in domain for user gui: 501",
		} {
			t.Run(msg, func(t *testing.T) {
				tmp := t.TempDir()
				plistPath := filepath.Join(tmp, PlistFileName)
				if err := os.WriteFile(plistPath, []byte("<plist><dict/></plist>"), 0o644); err != nil {
					t.Fatal(err)
				}
				m := &Manager{
					PlistPath: plistPath,
					GetUID:    func() int { return 501 },
					Run: func(string, ...string) ([]byte, error) {
						return []byte(msg), errors.New("exit status 3")
					},
				}
				if err := m.Disable(); err != nil {
					t.Fatalf("Disable should ignore %q, got: %v", msg, err)
				}
				if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
					t.Fatalf("plist should still be removed, err=%v", err)
				}
			})
		}
	})

	t.Run("propagates unexpected launchctl errors", func(t *testing.T) {
		tmp := t.TempDir()
		plistPath := filepath.Join(tmp, PlistFileName)
		m := &Manager{
			PlistPath: plistPath,
			GetUID:    func() int { return 501 },
			Run: func(string, ...string) ([]byte, error) {
				return []byte("Permission denied"), errors.New("exit status 1")
			},
		}
		if err := m.Enable(filepath.Join(tmp, "state"), "/usr/local/bin/ashore"); err == nil {
			t.Fatal("expected Enable to return error on unexpected launchctl failure")
		}
		if err := m.Disable(); err == nil {
			t.Fatal("expected Disable to return error on unexpected launchctl failure")
		}
	})
}
