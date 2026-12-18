package kubectx

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const realisticK3sKubeconfig = `apiVersion: v1
clusters:
- cluster:
    certificate-authority-data: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCk1JSUJkekNDQVI2Z0F3SUJBZ0lCQURBS0JnZ3Foa2pPUFFRREFqQWpNU0V3SHdZRFZRUUREQmhyTTNNdGMyVnkKLS0tLS1FTkQgQ0VSVElGSUNBVEUtLS0tLQo=
    server: https://127.0.0.1:6443
  name: default
contexts:
- context:
    cluster: default
    user: default
  name: default
current-context: default
kind: Config
preferences: {}
users:
- name: default
  user:
    client-certificate-data: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0tCk1JSUJrVENDQVRhZ0F3SUJBZ0lJUnp0S1h3PT0KLS0tLS1FTkQgQ0VSVElGSUNBVEUtLS0tLQo=
    client-key-data: LS0tLS1CRUdJTiBFQyBQUklWQVRFIEtFWS0tLS0tCk1IY0NBUUVFSUFBQUFBPT0KLS0tLS1FTkQgRUMgUFJJVkFURSBLRVktLS0tLQo=
`

func TestActiveIsAshore(t *testing.T) {
	cases := []struct {
		name     string
		info     Info
		expected string
		want     bool
	}{
		{
			name: "missing kubectl",
			info: Info{KubectlAvailable: false, AshoreExists: true, ActiveContext: ContextName, AshoreServer: "https://127.0.0.1:6443"},
			want: false,
		},
		{
			name: "ashore does not exist",
			info: Info{KubectlAvailable: true, AshoreExists: false, ActiveContext: ContextName},
			want: false,
		},
		{
			name: "other context active",
			info: Info{KubectlAvailable: true, AshoreExists: true, ActiveContext: "minikube", AshoreServer: "https://127.0.0.1:6443"},
			want: false,
		},
		{
			name:     "active and empty expected server",
			info:     Info{KubectlAvailable: true, AshoreExists: true, ActiveContext: ContextName, AshoreServer: "https://127.0.0.1:6443"},
			expected: "",
			want:     true,
		},
		{
			name:     "active and matching server",
			info:     Info{KubectlAvailable: true, AshoreExists: true, ActiveContext: ContextName, AshoreServer: "https://127.0.0.1:16443"},
			expected: "https://127.0.0.1:16443",
			want:     true,
		},
		{
			name:     "active and mismatched server",
			info:     Info{KubectlAvailable: true, AshoreExists: true, ActiveContext: ContextName, AshoreServer: "https://127.0.0.1:6443"},
			expected: "https://127.0.0.1:16443",
			want:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.info.ActiveIsAshore(tc.expected); got != tc.want {
				t.Fatalf("ActiveIsAshore(%q) = %v, want %v", tc.expected, got, tc.want)
			}
		})
	}
}

func TestRewriteKubeconfig(t *testing.T) {
	got, err := RewriteKubeconfig([]byte(realisticK3sKubeconfig), ContextName, "https://127.0.0.1:16443")
	if err != nil {
		t.Fatalf("RewriteKubeconfig: %v", err)
	}
	s := string(got)

	for _, want := range []string{
		"    server: https://127.0.0.1:16443\n",
		"  name: ashore\n",
		"    cluster: ashore\n",
		"    user: ashore\n",
		"current-context: ashore\n",
		"- name: ashore\n",
		"certificate-authority-data: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0t",
		"client-certificate-data: LS0tLS1CRUdJTiBDRVJUSUZJQ0FURS0tLS0t",
		"client-key-data: LS0tLS1CRUdJTiBFQyBQUklWQVRFIEtFWS0tLS0t",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("rewritten kubeconfig missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "default") {
		t.Errorf("rewritten kubeconfig still contains 'default':\n%s", s)
	}
	if strings.Contains(s, "https://127.0.0.1:6443") {
		t.Errorf("rewritten kubeconfig still contains old server URL:\n%s", s)
	}
}

func TestRewriteKubeconfigPreservesServerWhenEmpty(t *testing.T) {
	got, err := RewriteKubeconfig([]byte(realisticK3sKubeconfig), "custom", "")
	if err != nil {
		t.Fatalf("RewriteKubeconfig: %v", err)
	}
	s := string(got)
	if !strings.Contains(s, "    server: https://127.0.0.1:6443\n") {
		t.Errorf("expected original server URL to be preserved:\n%s", s)
	}
	if !strings.Contains(s, "current-context: custom\n") {
		t.Errorf("expected current-context custom:\n%s", s)
	}
}

func TestRewriteKubeconfigAlternativeLayouts(t *testing.T) {
	alt := strings.ReplaceAll(`apiVersion: v1
clusters:
  - cluster:
      server: https://10.0.0.1:6443
    name: default
contexts:
  - name: default
    context:
      cluster: default
      user: default
kind: Config
users:
  - user:
      token: secret
    name: default
`, "\n", "\r\n")

	got, err := RewriteKubeconfig([]byte(alt), ContextName, "https://127.0.0.1:6443")
	if err != nil {
		t.Fatalf("RewriteKubeconfig: %v", err)
	}
	s := string(got)
	if strings.Contains(s, "\r") {
		t.Fatalf("expected normalized LF endings")
	}
	if strings.Contains(s, "default") {
		t.Fatalf("still contains 'default':\n%s", s)
	}
	if !strings.Contains(s, "current-context: ashore\n") {
		t.Fatalf("expected current-context to be appended:\n%s", s)
	}
	if !strings.Contains(s, "      server: https://127.0.0.1:6443\n") {
		t.Fatalf("expected server URL rewrite:\n%s", s)
	}
	if !strings.Contains(s, "      token: secret\n") {
		t.Fatalf("expected token preserved:\n%s", s)
	}
}

func TestRewriteKubeconfigErrors(t *testing.T) {
	if _, err := RewriteKubeconfig([]byte(realisticK3sKubeconfig), "", ""); err == nil {
		t.Fatal("expected error for empty contextName")
	}
	if _, err := RewriteKubeconfig([]byte(realisticK3sKubeconfig), "bad\nname", ""); err == nil {
		t.Fatal("expected error for newline in contextName")
	}
	if _, err := RewriteKubeconfig([]byte(realisticK3sKubeconfig), ContextName, "https://x\n"); err == nil {
		t.Fatal("expected error for newline in serverURL")
	}
	if _, err := RewriteKubeconfig([]byte("apiVersion: v1\nkind: Config\n"), ContextName, ""); err == nil {
		t.Fatal("expected error for kubeconfig missing sections")
	}
}

func stubDeps(t *testing.T, cfgPath string) {
	t.Helper()
	origLook, origRun, origEnv, origPath := lookKubectl, runKubectl, envLookup, defaultKubeconfigPath
	t.Cleanup(func() {
		lookKubectl, runKubectl, envLookup, defaultKubeconfigPath = origLook, origRun, origEnv, origPath
	})
	lookKubectl = func() (string, error) { return "/usr/local/bin/kubectl", nil }
	envLookup = func(string) string { return "" }
	defaultKubeconfigPath = func() (string, error) { return cfgPath, nil }
}

func TestInspect(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), ".kube", "config")
	stubDeps(t, cfgPath)
	envLookup = func(k string) string {
		if k == "KUBECONFIG" {
			return "/custom/kubeconfig"
		}
		return ""
	}
	runKubectl = func(extraEnv []string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasSuffix(joined, "config current-context"):
			return "ashore\n", nil
		case strings.Contains(joined, ".contexts["):
			return "ashore", nil
		case strings.Contains(joined, ".clusters["):
			return "https://127.0.0.1:6443", nil
		}
		return "", errors.New("unexpected call: " + joined)
	}

	info := Inspect()
	if !info.KubectlAvailable || info.KubectlPath != "/usr/local/bin/kubectl" {
		t.Fatalf("unexpected kubectl info: %+v", info)
	}
	if info.KubeconfigEnv != "/custom/kubeconfig" {
		t.Fatalf("KubeconfigEnv = %q", info.KubeconfigEnv)
	}
	if !info.ActiveIsAshore("https://127.0.0.1:6443") {
		t.Fatalf("expected ActiveIsAshore true, got %+v", info)
	}
}

func TestEnsureMissingKubectl(t *testing.T) {
	stubDeps(t, filepath.Join(t.TempDir(), ".kube", "config"))
	lookKubectl = func() (string, error) { return "", errors.New("not found") }

	if _, err := Ensure("/tmp/k3s.yaml", "https://127.0.0.1:6443"); !errors.Is(err, ErrNoKubectl) {
		t.Fatalf("err = %v, want ErrNoKubectl", err)
	}
}

func TestEnsureFreshConfig(t *testing.T) {
	dir := t.TempDir()
	k3sPath := filepath.Join(dir, "k3s.yaml")
	if err := os.WriteFile(k3sPath, []byte(realisticK3sKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, ".kube", "config")
	stubDeps(t, cfgPath)

	active := ""
	ashoreExists := false
	ashoreServer := ""
	var calls []string

	runKubectl = func(extraEnv []string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		switch {
		case strings.HasSuffix(joined, "config current-context"):
			if active == "" {
				return "", errors.New("no current context")
			}
			return active, nil
		case strings.Contains(joined, ".contexts["):
			if !ashoreExists {
				return "", nil
			}
			return ContextName, nil
		case strings.Contains(joined, ".clusters["):
			return ashoreServer, nil
		case strings.HasSuffix(joined, "config use-context "+ContextName):
			active = ContextName
			ashoreExists = true
			ashoreServer = "https://127.0.0.1:16443"
			return "Switched to context \"ashore\".", nil
		}
		return "", errors.New("unexpected call: " + joined)
	}

	info, err := Ensure(k3sPath, "https://127.0.0.1:16443")
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !info.ActiveIsAshore("https://127.0.0.1:16443") {
		t.Fatalf("info = %+v", info)
	}

	// Verify file permissions and rewritten content.
	st, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config perm = %o, want 0600", perm)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "server: https://127.0.0.1:16443") || !strings.Contains(string(data), "current-context: ashore") {
		t.Fatalf("unexpected written kubeconfig:\n%s", string(data))
	}
}

func TestEnsureMergesAndReplacesExisting(t *testing.T) {
	dir := t.TempDir()
	k3sPath := filepath.Join(dir, "k3s.yaml")
	if err := os.WriteFile(k3sPath, []byte(realisticK3sKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, ".kube", "config")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	existingYAML := "apiVersion: v1\nkind: Config\ncurrent-context: prod\n"
	if err := os.WriteFile(cfgPath, []byte(existingYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	stubDeps(t, cfgPath)

	active := "prod"
	ashoreExists := true
	ashoreServer := "https://127.0.0.1:6443"
	var deletedOn []string
	var flattenEnv string

	runKubectl = func(extraEnv []string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasSuffix(joined, "config current-context"):
			return active, nil
		case strings.Contains(joined, ".contexts["):
			if ashoreExists {
				return ContextName, nil
			}
			return "", nil
		case strings.Contains(joined, ".clusters["):
			return ashoreServer, nil
		case strings.Contains(joined, "delete-context") || strings.Contains(joined, "delete-cluster") || strings.Contains(joined, "delete-user"):
			// Should operate on a temp copy, not cfgPath directly.
			if args[1] == cfgPath {
				t.Errorf("delete mutated %s in place instead of temp copy", cfgPath)
			}
			deletedOn = append(deletedOn, joined)
			return "", nil
		case joined == "config view --flatten":
			if len(extraEnv) != 1 || !strings.HasPrefix(extraEnv[0], "KUBECONFIG=") {
				t.Fatalf("unexpected extraEnv for flatten: %v", extraEnv)
			}
			flattenEnv = strings.TrimPrefix(extraEnv[0], "KUBECONFIG=")
			parts := strings.Split(flattenEnv, string(os.PathListSeparator))
			if len(parts) != 2 {
				t.Fatalf("expected 2 files in KUBECONFIG, got %v", parts)
			}
			// First file must be the newly rewritten kubeconfig.
			firstBytes, err := os.ReadFile(parts[0])
			if err != nil {
				t.Fatalf("read first KUBECONFIG file: %v", err)
			}
			if !strings.Contains(string(firstBytes), "server: https://127.0.0.1:26443") {
				t.Fatalf("first KUBECONFIG file did not contain new server:\n%s", string(firstBytes))
			}
			return "apiVersion: v1\nkind: Config\n# merged\ncurrent-context: ashore\n", nil
		case strings.HasSuffix(joined, "config use-context "+ContextName):
			active = ContextName
			ashoreExists = true
			ashoreServer = "https://127.0.0.1:26443"
			return "", nil
		}
		return "", errors.New("unexpected call: " + joined)
	}

	info, err := Ensure(k3sPath, "https://127.0.0.1:26443")
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !info.ActiveIsAshore("https://127.0.0.1:26443") {
		t.Fatalf("info = %+v", info)
	}
	if len(deletedOn) != 3 {
		t.Fatalf("expected 3 delete calls on temp copy, got %v", deletedOn)
	}
	if flattenEnv == "" {
		t.Fatal("expected flatten call")
	}
	gotData, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotData), "# merged") {
		t.Fatalf("expected merged output in %s, got:\n%s", cfgPath, string(gotData))
	}
}

func TestUseAndRemove(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".kube", "config")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("apiVersion: v1\nkind: Config\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stubDeps(t, cfgPath)

	active := "prod"
	ashoreExists := true
	ashoreServer := "https://127.0.0.1:6443"
	var calls []string

	runKubectl = func(extraEnv []string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		switch {
		case strings.HasSuffix(joined, "config current-context"):
			if active == "" {
				return "", errors.New("not set")
			}
			return active, nil
		case strings.Contains(joined, ".contexts["):
			if ashoreExists {
				return ContextName, nil
			}
			return "", nil
		case strings.Contains(joined, ".clusters["):
			return ashoreServer, nil
		case strings.HasSuffix(joined, "config use-context "+ContextName):
			active = ContextName
			return "", nil
		case strings.HasSuffix(joined, "config unset current-context"):
			active = ""
			return "", nil
		case strings.HasSuffix(joined, "config delete-context "+ContextName):
			ashoreExists = false
			return "", nil
		case strings.HasSuffix(joined, "config delete-cluster "+ContextName):
			ashoreServer = ""
			return "", nil
		case strings.HasSuffix(joined, "config delete-user "+ContextName):
			return "", nil
		}
		return "", errors.New("unexpected call: " + joined)
	}

	// Use switches from prod to ashore.
	info, err := Use("https://127.0.0.1:6443")
	if err != nil {
		t.Fatalf("Use: %v", err)
	}
	if !info.ActiveIsAshore("https://127.0.0.1:6443") {
		t.Fatalf("info = %+v", info)
	}

	// Second Use is idempotent (no use-context call).
	calls = nil
	if _, err := Use("https://127.0.0.1:6443"); err != nil {
		t.Fatalf("second Use: %v", err)
	}
	if slices.ContainsFunc(calls, func(s string) bool { return strings.Contains(s, "use-context") }) {
		t.Fatalf("unexpected use-context on idempotent Use: %v", calls)
	}

	// Remove unsets current-context and deletes context, cluster, user.
	calls = nil
	if err := Remove(); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if active != "" || ashoreExists || ashoreServer != "" {
		t.Fatalf("after Remove: active=%q exists=%v server=%q", active, ashoreExists, ashoreServer)
	}
	for _, want := range []string{"unset current-context", "delete-context ashore", "delete-cluster ashore", "delete-user ashore"} {
		if !slices.ContainsFunc(calls, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("Remove missing call %q in %v", want, calls)
		}
	}

	// Second Remove is a no-op (no mutating calls).
	calls = nil
	if err := Remove(); err != nil {
		t.Fatalf("second Remove: %v", err)
	}
	for _, c := range calls {
		if strings.Contains(c, "delete-") || strings.Contains(c, "unset") {
			t.Fatalf("unexpected mutating call on no-op Remove: %v", calls)
		}
	}

	// Use when ashore doesn't exist returns an error.
	if _, err := Use("https://127.0.0.1:6443"); err == nil {
		t.Fatal("expected error from Use when ashore context does not exist")
	}
}

func TestRemoveNoOpWhenMissingFileOrKubectl(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), ".kube", "config")
	stubDeps(t, cfgPath)
	runKubectl = func(extraEnv []string, args ...string) (string, error) {
		return "", errors.New("no file")
	}
	if err := Remove(); err != nil {
		t.Fatalf("Remove with missing file: %v", err)
	}

	lookKubectl = func() (string, error) { return "", errors.New("not found") }
	if err := Remove(); err != nil {
		t.Fatalf("Remove with missing kubectl: %v", err)
	}
}

func TestWithoutEnv(t *testing.T) {
	in := []string{"PATH=/bin", "KUBECONFIG=/tmp/a", "HOME=/Users/test"}
	got := withoutEnv(in, "KUBECONFIG")
	if !slices.Equal(got, []string{"PATH=/bin", "HOME=/Users/test"}) {
		t.Fatalf("withoutEnv = %v", got)
	}
}
