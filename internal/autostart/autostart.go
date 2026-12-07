// Package autostart manages the macOS LaunchAgent that starts Ashore at login.
package autostart

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Label is the macOS LaunchAgent job identifier.
	Label = "io.github.iwanhae.ashore"
	// PlistFileName is the LaunchAgent property list file name.
	PlistFileName = Label + ".plist"
	// LogFile is the autostart stdout/stderr log file inside the state directory.
	LogFile = "autostart.log"
)

// ErrUnsupported reports that LaunchAgent autostart is unavailable on this OS.
var ErrUnsupported = errors.New("ashore: autostart is only supported on macOS")

var defaultPathEntries = []string{
	"/opt/homebrew/bin",
	"/usr/local/bin",
	"/usr/bin",
	"/bin",
	"/usr/sbin",
	"/sbin",
}

// Info describes the current LaunchAgent state inspected from disk.
type Info struct {
	Enabled       bool
	PlistPath     string
	BinaryPath    string
	BinaryMatches bool
	BinaryExists  bool
}

// Plist holds the parsed fields of an Ashore LaunchAgent property list.
type Plist struct {
	Label                string
	ProgramArguments     []string
	RunAtLoad            bool
	KeepAlive            bool
	AbandonProcessGroup  bool
	StandardOutPath      string
	StandardErrorPath    string
	EnvironmentVariables map[string]string
}

// Runner executes an external command (such as launchctl) and returns its
// combined stdout and stderr output.
type Runner func(name string, args ...string) ([]byte, error)

// Manager manages the LaunchAgent plist and launchctl lifecycle with
// injectable dependencies for unit testing.
type Manager struct {
	PlistPath string
	GetUID    func() int
	Run       Runner
	EnvPath   func() string
}

// DefaultPlistPath returns ~/Library/LaunchAgents/io.github.iwanhae.ashore.plist.
func DefaultPlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("ashore: locate home directory: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", PlistFileName), nil
}

// ExecutablePath returns the cleaned absolute path to the running ashore binary.
func ExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("ashore: locate executable: %w", err)
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		return "", fmt.Errorf("ashore: resolve executable %q: %w", exe, err)
	}
	return filepath.Clean(abs), nil
}

// BuildPATH returns a deduplicated colon-separated PATH that always starts with
// standard macOS/Homebrew directories and preserves any additional absolute
// directories from currentPATH.
func BuildPATH(currentPATH string) string {
	seen := make(map[string]struct{}, len(defaultPathEntries)+8)
	entries := make([]string, 0, len(defaultPathEntries)+8)
	add := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" || !strings.HasPrefix(p, "/") {
			return
		}
		p = filepath.Clean(p)
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		entries = append(entries, p)
	}
	for _, d := range defaultPathEntries {
		add(d)
	}
	for _, d := range strings.Split(currentPATH, ":") {
		add(d)
	}
	return strings.Join(entries, ":")
}

// RenderPlist renders the macOS LaunchAgent XML property list for binPath.
func RenderPlist(binPath, stateDir, currentPATH string) ([]byte, error) {
	binPath = strings.TrimSpace(binPath)
	if binPath == "" {
		return nil, fmt.Errorf("ashore: executable path is empty")
	}
	absBin, err := filepath.Abs(binPath)
	if err != nil {
		return nil, fmt.Errorf("ashore: resolve executable %q: %w", binPath, err)
	}
	absBin = filepath.Clean(absBin)

	pathVal := BuildPATH(currentPATH)
	var logPath string
	if strings.TrimSpace(stateDir) != "" {
		absState, err := filepath.Abs(stateDir)
		if err != nil {
			return nil, fmt.Errorf("ashore: resolve state directory %q: %w", stateDir, err)
		}
		logPath = filepath.Join(filepath.Clean(absState), LogFile)
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buf.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	buf.WriteString(`<plist version="1.0">` + "\n")
	buf.WriteString("<dict>\n")
	writeKeyString(&buf, "\t", "Label", Label)
	buf.WriteString("\t<key>ProgramArguments</key>\n")
	buf.WriteString("\t<array>\n")
	writeStringElem(&buf, "\t\t", absBin)
	writeStringElem(&buf, "\t\t", "start")
	buf.WriteString("\t</array>\n")
	buf.WriteString("\t<key>RunAtLoad</key>\n")
	buf.WriteString("\t<true/>\n")
	buf.WriteString("\t<key>KeepAlive</key>\n")
	buf.WriteString("\t<false/>\n")
	buf.WriteString("\t<key>AbandonProcessGroup</key>\n")
	buf.WriteString("\t<true/>\n")
	buf.WriteString("\t<key>EnvironmentVariables</key>\n")
	buf.WriteString("\t<dict>\n")
	writeKeyString(&buf, "\t\t", "PATH", pathVal)
	buf.WriteString("\t</dict>\n")
	if logPath != "" {
		writeKeyString(&buf, "\t", "StandardOutPath", logPath)
		writeKeyString(&buf, "\t", "StandardErrorPath", logPath)
	}
	buf.WriteString("</dict>\n")
	buf.WriteString("</plist>\n")
	return buf.Bytes(), nil
}

func writeKeyString(buf *bytes.Buffer, indent, key, val string) {
	buf.WriteString(indent)
	buf.WriteString("<key>")
	_ = xml.EscapeText(buf, []byte(key))
	buf.WriteString("</key>\n")
	writeStringElem(buf, indent, val)
}

func writeStringElem(buf *bytes.Buffer, indent, val string) {
	buf.WriteString(indent)
	buf.WriteString("<string>")
	_ = xml.EscapeText(buf, []byte(val))
	buf.WriteString("</string>\n")
}

// ParsePlist parses a macOS XML LaunchAgent property list.
func ParsePlist(data []byte) (Plist, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))

	// Advance to <plist>.
	start, err := nextStartElement(dec)
	if err != nil {
		return Plist{}, fmt.Errorf("expected <plist>: %w", err)
	}
	if start.Name.Local != "plist" {
		return Plist{}, fmt.Errorf("unexpected root element <%s>", start.Name.Local)
	}

	// Advance to top-level <dict>.
	dictStart, err := nextStartElement(dec)
	if err != nil {
		return Plist{}, fmt.Errorf("expected <dict>: %w", err)
	}
	if dictStart.Name.Local != "dict" {
		return Plist{}, fmt.Errorf("unexpected plist child <%s>, want <dict>", dictStart.Name.Local)
	}

	var p Plist
	for {
		tok, err := dec.Token()
		if err != nil {
			return Plist{}, fmt.Errorf("read plist dict: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "dict" {
				// Consume remaining tokens until EOF to catch trailing XML corruption.
				for {
					if _, err := dec.Token(); err != nil {
						if errors.Is(err, io.EOF) {
							return p, nil
						}
						return Plist{}, fmt.Errorf("read plist trailer: %w", err)
					}
				}
			}
		case xml.StartElement:
			if t.Name.Local != "key" {
				return Plist{}, fmt.Errorf("expected <key> in plist dict, got <%s>", t.Name.Local)
			}
			var key string
			if err := dec.DecodeElement(&key, &t); err != nil {
				return Plist{}, fmt.Errorf("decode plist key: %w", err)
			}
			valStart, err := nextStartElement(dec)
			if err != nil {
				return Plist{}, fmt.Errorf("missing value for key %q: %w", key, err)
			}
			if err := decodePlistValue(dec, key, valStart, &p); err != nil {
				return Plist{}, err
			}
		}
	}
}

func decodePlistValue(dec *xml.Decoder, key string, start xml.StartElement, p *Plist) error {
	switch key {
	case "Label":
		if start.Name.Local != "string" {
			return dec.Skip()
		}
		return dec.DecodeElement(&p.Label, &start)
	case "StandardOutPath":
		if start.Name.Local != "string" {
			return dec.Skip()
		}
		return dec.DecodeElement(&p.StandardOutPath, &start)
	case "StandardErrorPath":
		if start.Name.Local != "string" {
			return dec.Skip()
		}
		return dec.DecodeElement(&p.StandardErrorPath, &start)
	case "RunAtLoad":
		b, ok := decodeBoolTag(start.Name.Local)
		if ok {
			p.RunAtLoad = b
		}
		return dec.Skip()
	case "KeepAlive":
		b, ok := decodeBoolTag(start.Name.Local)
		if ok {
			p.KeepAlive = b
		}
		return dec.Skip()
	case "AbandonProcessGroup":
		b, ok := decodeBoolTag(start.Name.Local)
		if ok {
			p.AbandonProcessGroup = b
		}
		return dec.Skip()
	case "ProgramArguments":
		if start.Name.Local != "array" {
			return dec.Skip()
		}
		args, err := decodeStringArray(dec)
		if err != nil {
			return err
		}
		p.ProgramArguments = args
		return nil
	case "EnvironmentVariables":
		if start.Name.Local != "dict" {
			return dec.Skip()
		}
		env, err := decodeStringDict(dec)
		if err != nil {
			return err
		}
		p.EnvironmentVariables = env
		return nil
	default:
		return dec.Skip()
	}
}

func decodeBoolTag(name string) (bool, bool) {
	switch name {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func decodeStringArray(dec *xml.Decoder) ([]string, error) {
	var out []string
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("read plist array: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "array" {
				return out, nil
			}
		case xml.StartElement:
			if t.Name.Local == "string" {
				var s string
				if err := dec.DecodeElement(&s, &t); err != nil {
					return nil, fmt.Errorf("decode array string: %w", err)
				}
				out = append(out, s)
			} else if err := dec.Skip(); err != nil {
				return nil, err
			}
		}
	}
}

func decodeStringDict(dec *xml.Decoder) (map[string]string, error) {
	out := make(map[string]string)
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("read plist sub-dict: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "dict" {
				return out, nil
			}
		case xml.StartElement:
			if t.Name.Local != "key" {
				if err := dec.Skip(); err != nil {
					return nil, err
				}
				continue
			}
			var k string
			if err := dec.DecodeElement(&k, &t); err != nil {
				return nil, fmt.Errorf("decode sub-dict key: %w", err)
			}
			valStart, err := nextStartElement(dec)
			if err != nil {
				return nil, fmt.Errorf("missing sub-dict value for %q: %w", k, err)
			}
			if valStart.Name.Local == "string" {
				var v string
				if err := dec.DecodeElement(&v, &valStart); err != nil {
					return nil, fmt.Errorf("decode sub-dict value for %q: %w", k, err)
				}
				out[k] = v
			} else if err := dec.Skip(); err != nil {
				return nil, err
			}
		}
	}
}

func nextStartElement(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se, nil
		}
	}
}

// Status inspects plistPath and compares its configured binary against expectedBin.
// If plistPath is empty, DefaultPlistPath() is used.
func Status(plistPath, expectedBin string) (Info, error) {
	if strings.TrimSpace(plistPath) == "" {
		var err error
		plistPath, err = DefaultPlistPath()
		if err != nil {
			return Info{}, err
		}
	}
	info := Info{PlistPath: plistPath}

	data, err := os.ReadFile(plistPath)
	if err != nil {
		if os.IsNotExist(err) {
			return info, nil
		}
		return info, fmt.Errorf("ashore: read LaunchAgent plist %s: %w", plistPath, err)
	}
	info.Enabled = true

	p, err := ParsePlist(data)
	if err != nil {
		return info, fmt.Errorf("ashore: parse LaunchAgent plist %s: %w", plistPath, err)
	}
	if len(p.ProgramArguments) > 0 {
		info.BinaryPath = p.ProgramArguments[0]
	}
	if info.BinaryPath != "" {
		if st, statErr := os.Stat(info.BinaryPath); statErr == nil && !st.IsDir() {
			info.BinaryExists = true
		}
		if expectedBin != "" {
			info.BinaryMatches = samePath(info.BinaryPath, expectedBin)
		}
	}
	return info, nil
}

// Status inspects the manager's configured plist path.
func (m *Manager) Status(expectedBin string) (Info, error) {
	return Status(m.PlistPath, expectedBin)
}

func samePath(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if ca == cb {
		return true
	}
	ra, errA := filepath.EvalSymlinks(ca)
	rb, errB := filepath.EvalSymlinks(cb)
	if errA == nil && errB == nil && filepath.Clean(ra) == filepath.Clean(rb) {
		return true
	}
	return false
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ashore-plist-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
