// Package kubectx inspects and manages the "ashore" kubectl context in ~/.kube/config.
package kubectx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ContextName is the kubectl context, cluster, and user name created and selected by Ashore.
const ContextName = "ashore"

// ErrNoKubectl reports that the kubectl CLI is not installed on PATH.
var ErrNoKubectl = errors.New("kubectl CLI not found on PATH")

// Info describes the current kubectl CLI and "ashore" context state.
type Info struct {
	KubectlAvailable bool   `json:"kubectlAvailable"`
	KubectlPath      string `json:"kubectlPath,omitempty"`
	ActiveContext    string `json:"activeContext,omitempty"`
	AshoreExists     bool   `json:"ashoreExists"`
	AshoreServer     string `json:"ashoreServer,omitempty"`
	KubeconfigEnv    string `json:"kubeconfigEnv,omitempty"`
}

// ActiveIsAshore reports whether kubectl's default kubeconfig is pointing at
// Ashore's cluster (ignoring KUBECONFIG overrides, which callers check via
// KubeconfigEnv).
func (i Info) ActiveIsAshore(expectedServer string) bool {
	if !i.KubectlAvailable || !i.AshoreExists || i.ActiveContext != ContextName {
		return false
	}
	if expectedServer == "" {
		return true
	}
	return i.AshoreServer == expectedServer
}

var (
	lookKubectl           = func() (string, error) { return exec.LookPath("kubectl") }
	runKubectl            = defaultRunKubectl
	envLookup             = os.Getenv
	defaultKubeconfigPath = defaultDefaultKubeconfigPath
)

// DefaultKubeconfigPath returns the default kubeconfig file path (~/.kube/config).
func DefaultKubeconfigPath() (string, error) {
	return defaultKubeconfigPath()
}

func defaultDefaultKubeconfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".kube", "config"), nil
}

func defaultRunKubectl(extraEnv []string, args ...string) (string, error) {
	cmd := exec.Command("kubectl", args...)
	// Clear KUBECONFIG so context commands inspect/update the default
	// kubeconfig rather than an overridden one, unless extraEnv supplies it.
	env := withoutEnv(os.Environ(), "KUBECONFIG")
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return "", fmt.Errorf("kubectl %s: %s", strings.Join(args, " "), msg)
		}
		return "", fmt.Errorf("kubectl %s: %w", strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

func withoutEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Inspect returns the current kubectl CLI and "ashore" context state.
func Inspect() Info {
	info := Info{
		KubeconfigEnv: strings.TrimSpace(envLookup("KUBECONFIG")),
	}
	path, err := lookKubectl()
	if err != nil {
		return info
	}
	info.KubectlAvailable = true
	info.KubectlPath = path

	cfgPath, err := DefaultKubeconfigPath()
	if err != nil {
		return info
	}

	if active, err := runKubectl(nil, "--kubeconfig", cfgPath, "config", "current-context"); err == nil {
		info.ActiveContext = strings.TrimSpace(active)
	}
	if ctxName, err := runKubectl(nil, "--kubeconfig", cfgPath, "config", "view", "-o", `jsonpath={.contexts[?(@.name=="`+ContextName+`")].name}`); err == nil && strings.TrimSpace(ctxName) == ContextName {
		info.AshoreExists = true
	}
	if server, err := runKubectl(nil, "--kubeconfig", cfgPath, "config", "view", "-o", `jsonpath={.clusters[?(@.name=="`+ContextName+`")].cluster.server}`); err == nil {
		if s := strings.TrimSpace(server); s != "" {
			info.AshoreServer = s
		}
	}
	return info
}

// RewriteKubeconfig rewrites a k3s-generated kubeconfig YAML so that the
// cluster name, user name, context name, context.cluster, context.user, and
// current-context are all contextName. If serverURL is non-empty, the cluster's
// server field is also replaced with serverURL.
func RewriteKubeconfig(srcYAML []byte, contextName, serverURL string) ([]byte, error) {
	if strings.TrimSpace(contextName) == "" || strings.ContainsAny(contextName, "\r\n") {
		return nil, fmt.Errorf("invalid context name %q", contextName)
	}
	if strings.ContainsAny(serverURL, "\r\n") {
		return nil, fmt.Errorf("invalid server URL %q", serverURL)
	}

	normalized := strings.ReplaceAll(string(srcYAML), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var (
		section           string
		sub               string
		subIndent         int
		rewroteCluster    bool
		rewroteContext    bool
		rewroteUser       bool
		sawCurrentContext bool
	)

	out := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}

		indent := leadingSpaces(line)
		content := line[indent:]

		if indent == 0 && !strings.HasPrefix(content, "-") {
			k, _, ok := splitYAMLKeyVal(content)
			if ok {
				section = k
				sub = ""
				subIndent = 0
				if k == "current-context" {
					out = append(out, "current-context: "+contextName)
					sawCurrentContext = true
					continue
				}
			}
			out = append(out, line)
			continue
		}

		if section != "clusters" && section != "contexts" && section != "users" {
			out = append(out, line)
			continue
		}

		isItem := content == "-" || strings.HasPrefix(content, "- ")
		if isItem {
			sub = ""
			subIndent = 0
			afterDash := strings.TrimPrefix(content, "-")
			dashSpaces := leadingSpaces(afterDash)
			itemKeyIndent := indent + 1 + dashSpaces
			keyPart := afterDash[dashSpaces:]

			if k, _, ok := splitYAMLKeyVal(keyPart); ok {
				switch {
				case section == "clusters" && k == "cluster":
					sub = "cluster"
					subIndent = itemKeyIndent
				case section == "contexts" && k == "context":
					sub = "context"
					subIndent = itemKeyIndent
				case section == "users" && k == "user":
					sub = "user"
					subIndent = itemKeyIndent
				case k == "name":
					prefix := line[:itemKeyIndent]
					out = append(out, prefix+"name: "+contextName)
					markRewritten(section, &rewroteCluster, &rewroteContext, &rewroteUser)
					continue
				}
			}
			out = append(out, line)
			continue
		}

		if sub != "" && indent <= subIndent {
			sub = ""
			subIndent = 0
		}

		if k, _, ok := splitYAMLKeyVal(content); ok {
			switch {
			case sub == "" && section == "clusters" && k == "cluster":
				sub = "cluster"
				subIndent = indent
			case sub == "" && section == "contexts" && k == "context":
				sub = "context"
				subIndent = indent
			case sub == "" && section == "users" && k == "user":
				sub = "user"
				subIndent = indent
			case sub == "" && k == "name":
				out = append(out, line[:indent]+"name: "+contextName)
				markRewritten(section, &rewroteCluster, &rewroteContext, &rewroteUser)
				continue
			case sub == "cluster" && k == "server" && serverURL != "":
				out = append(out, line[:indent]+"server: "+serverURL)
				continue
			case sub == "context" && k == "cluster":
				out = append(out, line[:indent]+"cluster: "+contextName)
				continue
			case sub == "context" && k == "user":
				out = append(out, line[:indent]+"user: "+contextName)
				continue
			}
		}

		out = append(out, line)
	}

	if !rewroteCluster || !rewroteContext || !rewroteUser {
		return nil, errors.New("invalid kubeconfig: missing clusters, contexts, or users entries")
	}
	if !sawCurrentContext {
		out = append(out, "current-context: "+contextName)
	}

	return []byte(strings.Join(out, "\n") + "\n"), nil
}

func markRewritten(section string, cluster, context, user *bool) {
	switch section {
	case "clusters":
		*cluster = true
	case "contexts":
		*context = true
	case "users":
		*user = true
	}
}

func leadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func splitYAMLKeyVal(s string) (key, val string, ok bool) {
	idx := strings.IndexByte(s, ':')
	if idx <= 0 {
		return "", "", false
	}
	// In YAML, a mapping colon is either at end-of-line or followed by whitespace.
	if idx+1 < len(s) && s[idx+1] != ' ' && s[idx+1] != '\t' {
		return "", "", false
	}
	key = strings.TrimSpace(s[:idx])
	val = strings.TrimSpace(s[idx+1:])
	return key, val, key != ""
}

// Ensure merges the k3s kubeconfig at k3sKubeconfigPath into ~/.kube/config
// under the "ashore" context/cluster/user names (optionally rewriting the
// server URL to expectedServer) and selects "ashore" as the current context.
func Ensure(k3sKubeconfigPath, expectedServer string) (Info, error) {
	info := Inspect()
	if !info.KubectlAvailable {
		return info, ErrNoKubectl
	}

	raw, err := os.ReadFile(k3sKubeconfigPath)
	if err != nil {
		return info, fmt.Errorf("read k3s kubeconfig: %w", err)
	}
	rewritten, err := RewriteKubeconfig(raw, ContextName, expectedServer)
	if err != nil {
		return info, fmt.Errorf("rewrite k3s kubeconfig: %w", err)
	}

	cfgPath, err := DefaultKubeconfigPath()
	if err != nil {
		return info, err
	}
	cfgDir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return info, fmt.Errorf("create kubeconfig dir: %w", err)
	}

	tmpNew, err := writeTempFile(cfgDir, ".ashore-new-*", rewritten, 0o600)
	if err != nil {
		return info, fmt.Errorf("write temp kubeconfig: %w", err)
	}
	defer os.Remove(tmpNew)

	var finalData []byte
	if _, statErr := os.Stat(cfgPath); statErr == nil {
		existingPath := cfgPath
		if info.AshoreExists {
			// Copy the existing kubeconfig and strip any old "ashore" entries
			// before flattening so stale certs or fields can never leak into
			// the updated entry, without mutating ~/.kube/config in place.
			existingBytes, err := os.ReadFile(cfgPath)
			if err != nil {
				return info, fmt.Errorf("read existing kubeconfig: %w", err)
			}
			tmpExisting, err := writeTempFile(cfgDir, ".ashore-existing-*", existingBytes, 0o600)
			if err != nil {
				return info, fmt.Errorf("copy existing kubeconfig: %w", err)
			}
			defer os.Remove(tmpExisting)
			deleteAshoreEntries(tmpExisting)
			existingPath = tmpExisting
		}

		// With KUBECONFIG=<new>:<existing>, kubectl config view --flatten
		// gives precedence to the first file for any duplicate names.
		kubeconfigList := tmpNew + string(os.PathListSeparator) + existingPath
		flattened, err := runKubectl([]string{"KUBECONFIG=" + kubeconfigList}, "config", "view", "--flatten")
		if err != nil {
			return info, fmt.Errorf("merge kubeconfig: %w", err)
		}
		if strings.TrimSpace(flattened) == "" {
			return info, errors.New("merge kubeconfig: empty output from kubectl")
		}
		if !strings.HasSuffix(flattened, "\n") {
			flattened += "\n"
		}
		finalData = []byte(flattened)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return info, fmt.Errorf("stat kubeconfig: %w", statErr)
	} else {
		finalData = rewritten
	}

	if err := writeFileAtomic(cfgPath, finalData, 0o600); err != nil {
		return info, fmt.Errorf("write kubeconfig: %w", err)
	}

	if _, err := runKubectl(nil, "--kubeconfig", cfgPath, "config", "use-context", ContextName); err != nil {
		return info, err
	}

	return Inspect(), nil
}

// Use switches ~/.kube/config's current-context to "ashore" if it exists.
func Use(expectedServer string) (Info, error) {
	info := Inspect()
	if !info.KubectlAvailable {
		return info, ErrNoKubectl
	}
	if !info.AshoreExists {
		return info, fmt.Errorf("kubectl context %q does not exist", ContextName)
	}
	cfgPath, err := DefaultKubeconfigPath()
	if err != nil {
		return info, err
	}
	if info.ActiveContext != ContextName {
		if _, err := runKubectl(nil, "--kubeconfig", cfgPath, "config", "use-context", ContextName); err != nil {
			return info, err
		}
		info.ActiveContext = ContextName
	}
	return info, nil
}

// Remove deletes the "ashore" context, cluster, and user from ~/.kube/config,
// and unsets current-context if it was "ashore". It is a no-op if kubectl is
// missing, ~/.kube/config does not exist, or "ashore" is not present.
func Remove() error {
	info := Inspect()
	if !info.KubectlAvailable {
		return nil
	}
	cfgPath, err := DefaultKubeconfigPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !info.AshoreExists && info.AshoreServer == "" && info.ActiveContext != ContextName {
		return nil
	}
	if info.ActiveContext == ContextName {
		if _, err := runKubectl(nil, "--kubeconfig", cfgPath, "config", "unset", "current-context"); err != nil {
			return err
		}
	}
	deleteAshoreEntries(cfgPath)
	return nil
}

func deleteAshoreEntries(cfgPath string) {
	_, _ = runKubectl(nil, "--kubeconfig", cfgPath, "config", "delete-context", ContextName)
	_, _ = runKubectl(nil, "--kubeconfig", cfgPath, "config", "delete-cluster", ContextName)
	_, _ = runKubectl(nil, "--kubeconfig", cfgPath, "config", "delete-user", ContextName)
}

func writeTempFile(dir, pattern string, data []byte, perm os.FileMode) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := writeTempFile(filepath.Dir(path), ".ashore-kubeconfig-*", data, perm)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
