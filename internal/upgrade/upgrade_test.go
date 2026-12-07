package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ashore"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResponse(status int, body []byte, headers map[string]string) *http.Response {
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     h,
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestEmbeddedEntitlementsMatchesDisk(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	disk, err := os.ReadFile(filepath.Join(repoRoot, "entitlements.plist"))
	if err != nil {
		t.Fatalf("read entitlements.plist: %v", err)
	}
	if !bytes.Equal(ashore.EntitlementsPlist, disk) {
		t.Fatalf("embedded ashore.EntitlementsPlist does not match entitlements.plist on disk")
	}
	if !bytes.Contains(ashore.EntitlementsPlist, []byte("com.apple.security.hypervisor")) {
		t.Fatalf("embedded entitlements.plist missing hypervisor entitlement")
	}
}

func TestParseAndCompareSemVer(t *testing.T) {
	ordered := []string{
		"v0.1.0-alpha",
		"v0.1.0-alpha.1",
		"v0.1.0-beta.2",
		"v0.1.0-beta.10",
		"v0.1.0-rc.1",
		"v0.1.0",
		"v0.1.1",
		"v0.2.0",
		"v1.0.0",
		"v1.2.3",
		"v10.0.0",
	}
	for i := 0; i < len(ordered); i++ {
		a, err := ParseSemVer(ordered[i])
		if err != nil {
			t.Fatalf("ParseSemVer(%q) error: %v", ordered[i], err)
		}
		if got := CompareSemVer(a, a); got != 0 {
			t.Fatalf("CompareSemVer(%q, %q) = %d, want 0", ordered[i], ordered[i], got)
		}
		for j := i + 1; j < len(ordered); j++ {
			b, err := ParseSemVer(ordered[j])
			if err != nil {
				t.Fatalf("ParseSemVer(%q) error: %v", ordered[j], err)
			}
			if got := CompareSemVer(a, b); got >= 0 {
				t.Fatalf("CompareSemVer(%q, %q) = %d, want < 0", ordered[i], ordered[j], got)
			}
			if got := CompareSemVer(b, a); got <= 0 {
				t.Fatalf("CompareSemVer(%q, %q) = %d, want > 0", ordered[j], ordered[i], got)
			}
		}
	}

	// Leading "v" optional and build metadata ignored in precedence.
	v1, err := ParseSemVer("0.2.0+build.1")
	if err != nil {
		t.Fatalf("ParseSemVer bare with build: %v", err)
	}
	v2, err := ParseSemVer("v0.2.0+build.2")
	if err != nil {
		t.Fatalf("ParseSemVer v-prefixed with build: %v", err)
	}
	if CompareSemVer(v1, v2) != 0 {
		t.Fatalf("build metadata affected comparison: %v vs %v", v1, v2)
	}

	for _, bad := range []string{"", "dev", "dev+abc1234", "v1.0", "v1.2.3.4", "v-1.0.0", "v1.a.0", "v1.0.0-", "v1.0.0+"} {
		if _, err := ParseSemVer(bad); err == nil {
			t.Fatalf("ParseSemVer(%q) succeeded, want error", bad)
		}
	}
}

func TestNeedsUpgrade(t *testing.T) {
	tests := []struct {
		name     string
		current  string
		target   string
		explicit bool
		want     bool
		wantErr  bool
	}{
		{name: "newer patch available", current: "v0.1.0", target: "v0.1.1", want: true},
		{name: "newer minor available", current: "v0.1.1", target: "v0.2.0", want: true},
		{name: "newer major available", current: "v0.2.0", target: "v1.0.0", want: true},
		{name: "already up to date", current: "v0.2.0", target: "v0.2.0", want: false},
		{name: "local newer than latest", current: "v0.3.0", target: "v0.2.0", want: false},
		{name: "dev build always upgradable", current: "dev", target: "v0.1.0", want: true},
		{name: "dev+sha always upgradable", current: "dev+abc1234", target: "v0.1.0", want: true},
		{name: "explicit same version skipped", current: "v0.2.0", target: "v0.2.0", explicit: true, want: false},
		{name: "explicit downgrade allowed", current: "v0.3.0", target: "v0.2.0", explicit: true, want: true},
		{name: "explicit dev to release allowed", current: "dev+abc1234", target: "v0.1.0", explicit: true, want: true},
		{name: "explicit identical non-semver skipped", current: "dev+abc1234", target: "dev+abc1234", explicit: true, want: false},
		{name: "invalid latest tag errors", current: "v0.1.0", target: "not-a-version", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NeedsUpgrade(tc.current, tc.target, tc.explicit)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NeedsUpgrade(%q, %q, %v) succeeded, want error", tc.current, tc.target, tc.explicit)
				}
				return
			}
			if err != nil {
				t.Fatalf("NeedsUpgrade(%q, %q, %v) error: %v", tc.current, tc.target, tc.explicit, err)
			}
			if got != tc.want {
				t.Fatalf("NeedsUpgrade(%q, %q, %v) = %v, want %v", tc.current, tc.target, tc.explicit, got, tc.want)
			}
		})
	}
}

func TestNormalizeVersion(t *testing.T) {
	if got := NormalizeVersion("0.2.0"); got != "v0.2.0" {
		t.Fatalf("NormalizeVersion(0.2.0) = %q, want v0.2.0", got)
	}
	if got := NormalizeVersion(" v0.2.0 "); got != "v0.2.0" {
		t.Fatalf("NormalizeVersion(v0.2.0) = %q, want v0.2.0", got)
	}
	if got := NormalizeVersion(""); got != "" {
		t.Fatalf("NormalizeVersion('') = %q, want empty", got)
	}
}

func TestParseSHA256SUMS(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	upperDigest := strings.ToUpper(digest)

	t.Run("standard two-space shasum format", func(t *testing.T) {
		data := []byte("# comment\n\n" + strings.Repeat("00", 32) + "  other-file\n" + digest + "  ashore-darwin-arm64\n")
		got, err := ParseSHA256SUMS(data, AssetName)
		if err != nil {
			t.Fatalf("ParseSHA256SUMS error: %v", err)
		}
		if got != digest {
			t.Fatalf("got %q, want %q", got, digest)
		}
	})

	t.Run("binary star and dot-slash prefix with uppercase hex", func(t *testing.T) {
		data := []byte(upperDigest + " *./ashore-darwin-arm64\r\n")
		got, err := ParseSHA256SUMS(data, AssetName)
		if err != nil {
			t.Fatalf("ParseSHA256SUMS error: %v", err)
		}
		if got != digest {
			t.Fatalf("got %q, want %q", got, digest)
		}
	})

	t.Run("missing entry", func(t *testing.T) {
		data := []byte(digest + "  ashore-linux-amd64\n")
		if _, err := ParseSHA256SUMS(data, AssetName); err == nil {
			t.Fatal("expected error for missing entry")
		}
	})

	t.Run("malformed digest", func(t *testing.T) {
		data := []byte("not-a-valid-sha256  ashore-darwin-arm64\n")
		if _, err := ParseSHA256SUMS(data, AssetName); err == nil {
			t.Fatal("expected error for malformed digest")
		}
	})
}

func TestRunCheckFlow(t *testing.T) {
	rel := Release{
		TagName: "v0.2.0",
		HTMLURL: "https://github.com/iwanhae/ashore/releases/tag/v0.2.0",
		Assets: []Asset{
			{Name: AssetName, BrowserDownloadURL: "https://downloads.example/ashore-darwin-arm64"},
			{Name: ChecksumsAssetName, BrowserDownloadURL: "https://downloads.example/SHA256SUMS"},
		},
	}
	relJSON, _ := json.Marshal(rel)

	var seenPaths []string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seenPaths = append(seenPaths, r.URL.Path)
			if r.URL.Path == "/repos/iwanhae/ashore/releases/latest" {
				return httpResponse(http.StatusOK, relJSON, nil), nil
			}
			t.Fatalf("unexpected HTTP request during --check: %s", r.URL.String())
			return nil, nil
		}),
	}

	t.Run("update available", func(t *testing.T) {
		seenPaths = nil
		res, err := Run(context.Background(), Options{
			CurrentVersion: "v0.1.0",
			CheckOnly:      true,
			APIBaseURL:     "https://api.example",
			HTTPClient:     client,
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if !res.UpdateAvailable || res.Upgraded {
			t.Fatalf("got %+v, want UpdateAvailable=true Upgraded=false", res)
		}
		if res.TargetVersion != "v0.2.0" || res.ReleaseURL != rel.HTMLURL {
			t.Fatalf("unexpected release info: %+v", res)
		}
		if !slices.Equal(seenPaths, []string{"/repos/iwanhae/ashore/releases/latest"}) {
			t.Fatalf("seenPaths = %v", seenPaths)
		}
	})

	t.Run("already up to date", func(t *testing.T) {
		seenPaths = nil
		res, err := Run(context.Background(), Options{
			CurrentVersion: "v0.2.0",
			CheckOnly:      true,
			APIBaseURL:     "https://api.example",
			HTTPClient:     client,
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if res.UpdateAvailable || res.Upgraded {
			t.Fatalf("got %+v, want UpdateAvailable=false Upgraded=false", res)
		}
	})

	t.Run("dev build reports update available", func(t *testing.T) {
		res, err := Run(context.Background(), Options{
			CurrentVersion: "dev+abc1234",
			CheckOnly:      true,
			APIBaseURL:     "https://api.example",
			HTTPClient:     client,
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if !res.UpdateAvailable || res.Upgraded {
			t.Fatalf("got %+v, want UpdateAvailable=true Upgraded=false", res)
		}
	})
}

func TestRunFullUpgradeFlow(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "ashore")
	if err := os.WriteFile(targetPath, []byte("old-binary-v0.1.0"), 0o755); err != nil {
		t.Fatal(err)
	}

	newBinary := []byte("new-binary-v0.2.0-payload")
	sumsBody := []byte(sha256Hex(newBinary) + "  " + AssetName + "\n")

	rel := Release{
		TagName: "v0.2.0",
		HTMLURL: "https://github.com/iwanhae/ashore/releases/tag/v0.2.0",
		Assets: []Asset{
			{Name: AssetName, BrowserDownloadURL: "https://downloads.example/v0.2.0/ashore-darwin-arm64"},
			{Name: ChecksumsAssetName, BrowserDownloadURL: "https://downloads.example/v0.2.0/SHA256SUMS"},
		},
	}
	relJSON, _ := json.Marshal(rel)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.String() {
			case "https://api.example/repos/iwanhae/ashore/releases/tags/v0.2.0":
				if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
					t.Errorf("Accept header = %q, want application/vnd.github+json", got)
				}
				return httpResponse(http.StatusOK, relJSON, nil), nil
			case "https://downloads.example/v0.2.0/SHA256SUMS":
				return httpResponse(http.StatusOK, sumsBody, nil), nil
			case "https://downloads.example/v0.2.0/ashore-darwin-arm64":
				return httpResponse(http.StatusOK, newBinary, nil), nil
			default:
				return httpResponse(http.StatusNotFound, nil, nil), nil
			}
		}),
	}

	var calls [][]string
	var stagedEntitlements []byte
	runner := func(_ context.Context, name string, args ...string) ([]byte, error) {
		call := append([]string{name}, args...)
		calls = append(calls, call)
		if len(args) >= 4 && args[0] == "--sign" && args[2] == "--entitlements" {
			var err error
			stagedEntitlements, err = os.ReadFile(args[3])
			if err != nil {
				return nil, err
			}
			// Verify staged binary is in the same directory as targetPath and has 0755 permissions.
			stagedBin := args[len(args)-1]
			if filepath.Dir(stagedBin) != dir {
				t.Errorf("staged binary dir = %q, want %q", filepath.Dir(stagedBin), dir)
			}
			st, err := os.Stat(stagedBin)
			if err != nil {
				return nil, err
			}
			if st.Mode().Perm() != 0o755 {
				t.Errorf("staged binary perm = %o, want 0755", st.Mode().Perm())
			}
		}
		return nil, nil
	}

	var progress bytes.Buffer
	res, err := Run(context.Background(), Options{
		CurrentVersion: "v0.1.0",
		TargetVersion:  "0.2.0", // bare semver should normalize to v0.2.0
		TargetPath:     targetPath,
		APIBaseURL:     "https://api.example",
		HTTPClient:     client,
		RunCommand:     runner,
		GOOS:           "darwin",
		GOARCH:         "arm64",
		Stdout:         &progress,
	})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if !res.Upgraded || !res.UpdateAvailable {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.TargetPath != targetPath {
		t.Fatalf("TargetPath = %q, want %q", res.TargetPath, targetPath)
	}

	gotBin, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBin, newBinary) {
		t.Fatalf("replaced binary = %q, want %q", gotBin, newBinary)
	}
	st, err := os.Stat(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o755 {
		t.Fatalf("target binary perm = %o, want 0755", st.Mode().Perm())
	}

	if !bytes.Equal(stagedEntitlements, ashore.EntitlementsPlist) {
		t.Fatalf("entitlements passed to codesign did not match embedded ashore.EntitlementsPlist")
	}

	if len(calls) != 2 {
		t.Fatalf("expected 2 codesign calls, got %d: %v", len(calls), calls)
	}
	if calls[0][0] != "codesign" || calls[0][1] != "--sign" || calls[0][2] != "-" || calls[0][3] != "--entitlements" || calls[0][5] != "--force" {
		t.Fatalf("unexpected sign call: %v", calls[0])
	}
	if calls[1][0] != "codesign" || calls[1][1] != "--verify" {
		t.Fatalf("unexpected verify call: %v", calls[1])
	}

	// No leftover temporary files in target directory.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "ashore" {
		t.Fatalf("unexpected entries left in target dir: %v", entries)
	}
}

func TestRunRejectsChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "ashore")
	original := []byte("original-binary")
	if err := os.WriteFile(targetPath, original, 0o755); err != nil {
		t.Fatal(err)
	}

	rel := Release{
		TagName: "v0.2.0",
		Assets: []Asset{
			{Name: AssetName, BrowserDownloadURL: "https://downloads.example/ashore-darwin-arm64"},
			{Name: ChecksumsAssetName, BrowserDownloadURL: "https://downloads.example/SHA256SUMS"},
		},
	}
	relJSON, _ := json.Marshal(rel)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/repos/iwanhae/ashore/releases/latest":
				return httpResponse(http.StatusOK, relJSON, nil), nil
			case "/SHA256SUMS":
				return httpResponse(http.StatusOK, []byte(strings.Repeat("f", 64)+"  "+AssetName+"\n"), nil), nil
			case "/ashore-darwin-arm64":
				return httpResponse(http.StatusOK, []byte("corrupted-payload"), nil), nil
			default:
				return httpResponse(http.StatusNotFound, nil, nil), nil
			}
		}),
	}

	codesignCalled := false
	runner := func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		codesignCalled = true
		return nil, nil
	}

	_, err := Run(context.Background(), Options{
		CurrentVersion: "v0.1.0",
		TargetPath:     targetPath,
		APIBaseURL:     "https://api.example",
		HTTPClient:     client,
		RunCommand:     runner,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want checksum mismatch error", err)
	}
	if codesignCalled {
		t.Fatal("codesign must not run when checksum verification fails")
	}

	// Original binary must remain untouched and no temp files left behind.
	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("original binary was modified: got %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("leftover temp files in target dir: %v", entries)
	}
}

func TestRunCodesignFailurePreservesOriginal(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "ashore")
	original := []byte("original-binary")
	if err := os.WriteFile(targetPath, original, 0o755); err != nil {
		t.Fatal(err)
	}

	payload := []byte("new-binary")
	rel := Release{
		TagName: "v0.2.0",
		Assets: []Asset{
			{Name: AssetName, BrowserDownloadURL: "https://downloads.example/ashore-darwin-arm64"},
			{Name: ChecksumsAssetName, BrowserDownloadURL: "https://downloads.example/SHA256SUMS"},
		},
	}
	relJSON, _ := json.Marshal(rel)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/repos/iwanhae/ashore/releases/latest":
				return httpResponse(http.StatusOK, relJSON, nil), nil
			case "/SHA256SUMS":
				return httpResponse(http.StatusOK, []byte(sha256Hex(payload)+"  "+AssetName+"\n"), nil), nil
			case "/ashore-darwin-arm64":
				return httpResponse(http.StatusOK, payload, nil), nil
			default:
				return httpResponse(http.StatusNotFound, nil, nil), nil
			}
		}),
	}

	runner := func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return []byte("invalid entitlements"), errors.New("exit status 1")
	}

	_, err := Run(context.Background(), Options{
		CurrentVersion: "v0.1.0",
		TargetPath:     targetPath,
		APIBaseURL:     "https://api.example",
		HTTPClient:     client,
		RunCommand:     runner,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	})
	if err == nil || !strings.Contains(err.Error(), "codesign failed") {
		t.Fatalf("err = %v, want codesign failed", err)
	}
	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("original binary was modified on codesign failure")
	}
}

func TestRunPlatformGuard(t *testing.T) {
	for _, tc := range []struct {
		goos, goarch string
	}{
		{"linux", "amd64"},
		{"darwin", "amd64"},
		{"windows", "arm64"},
	} {
		_, err := Run(context.Background(), Options{
			CurrentVersion: "v0.1.0",
			GOOS:           tc.goos,
			GOARCH:         tc.goarch,
		})
		if err == nil || !strings.Contains(err.Error(), "darwin/arm64") {
			t.Fatalf("(%s/%s) err = %v, want darwin/arm64 platform error", tc.goos, tc.goarch, err)
		}
	}
}

func TestRunReadOnlyTargetDirGivesActionableError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("skipping permission test when running as root")
	}
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "ashore")
	if err := os.WriteFile(targetPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	rel := Release{
		TagName: "v0.2.0",
		Assets: []Asset{
			{Name: AssetName, BrowserDownloadURL: "https://downloads.example/ashore-darwin-arm64"},
			{Name: ChecksumsAssetName, BrowserDownloadURL: "https://downloads.example/SHA256SUMS"},
		},
	}
	relJSON, _ := json.Marshal(rel)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/repos/iwanhae/ashore/releases/latest" {
				return httpResponse(http.StatusOK, relJSON, nil), nil
			}
			t.Fatalf("should fail on directory permissions before downloading assets: %s", r.URL.String())
			return nil, nil
		}),
	}

	_, err := Run(context.Background(), Options{
		CurrentVersion: "v0.1.0",
		TargetPath:     targetPath,
		APIBaseURL:     "https://api.example",
		HTTPClient:     client,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	})
	if err == nil {
		t.Fatal("expected permission error")
	}
	if !strings.Contains(err.Error(), "sudo ashore upgrade") {
		t.Fatalf("err = %q, want actionable sudo suggestion", err.Error())
	}
}
