// Package upgrade implements self-updating for the ashore binary from GitHub Releases.
package upgrade

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ashore"
)

const (
	// DefaultAPIBaseURL is the default GitHub REST API base URL.
	DefaultAPIBaseURL = "https://api.github.com"
	// DefaultRepo is the GitHub owner/repo hosting Ashore releases.
	DefaultRepo = "iwanhae/ashore"
	// AssetName is the published release binary name for darwin/arm64.
	AssetName = "ashore-darwin-arm64"
	// ChecksumsAssetName is the SHA256 manifest asset published alongside the binary.
	ChecksumsAssetName = "SHA256SUMS"

	maxMetadataBytes  = 2 << 20 // 2 MiB
	maxChecksumsBytes = 1 << 20 // 1 MiB
)

// SemVer represents a parsed semantic version (vMAJOR.MINOR.PATCH[-PRERELEASE][+BUILD]).
type SemVer struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease string
	Build      string
}

// String formats the semantic version with a leading "v".
func (v SemVer) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "v%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Prerelease != "" {
		b.WriteByte('-')
		b.WriteString(v.Prerelease)
	}
	if v.Build != "" {
		b.WriteByte('+')
		b.WriteString(v.Build)
	}
	return b.String()
}

// ParseSemVer parses a semantic version string with an optional leading "v".
func ParseSemVer(raw string) (SemVer, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return SemVer{}, fmt.Errorf("empty version")
	}
	s = strings.TrimPrefix(s, "v")

	var build string
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		build = s[idx+1:]
		if build == "" {
			return SemVer{}, fmt.Errorf("invalid version %q: empty build metadata", raw)
		}
		s = s[:idx]
	}

	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		if pre == "" {
			return SemVer{}, fmt.Errorf("invalid version %q: empty prerelease", raw)
		}
		s = s[:idx]
	}

	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return SemVer{}, fmt.Errorf("invalid version %q: expected MAJOR.MINOR.PATCH", raw)
	}

	nums := make([]int, 3)
	for i, p := range parts {
		if !isASCIIUnsignedDigits(p) {
			return SemVer{}, fmt.Errorf("invalid version %q: non-numeric component %q", raw, p)
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return SemVer{}, fmt.Errorf("invalid version %q: %w", raw, err)
		}
		nums[i] = n
	}

	return SemVer{
		Major:      nums[0],
		Minor:      nums[1],
		Patch:      nums[2],
		Prerelease: pre,
		Build:      build,
	}, nil
}

func isASCIIUnsignedDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// CompareSemVer compares two semantic versions according to SemVer 2.0.0 precedence.
// It returns -1 if a < b, 0 if a == b, and +1 if a > b. Build metadata is ignored.
func CompareSemVer(a, b SemVer) int {
	if c := cmp.Compare(a.Major, b.Major); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Minor, b.Minor); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Patch, b.Patch); c != 0 {
		return c
	}
	if a.Prerelease == b.Prerelease {
		return 0
	}
	if a.Prerelease == "" {
		return 1
	}
	if b.Prerelease == "" {
		return -1
	}
	aParts := strings.Split(a.Prerelease, ".")
	bParts := strings.Split(b.Prerelease, ".")
	for i := 0; i < len(aParts) && i < len(bParts); i++ {
		if aParts[i] == bParts[i] {
			continue
		}
		aNum := isASCIIUnsignedDigits(aParts[i])
		bNum := isASCIIUnsignedDigits(bParts[i])
		switch {
		case aNum && bNum:
			ai, _ := strconv.Atoi(aParts[i])
			bi, _ := strconv.Atoi(bParts[i])
			if c := cmp.Compare(ai, bi); c != 0 {
				return c
			}
		case aNum && !bNum:
			return -1
		case !aNum && bNum:
			return 1
		default:
			return cmp.Compare(aParts[i], bParts[i])
		}
	}
	return cmp.Compare(len(aParts), len(bParts))
}

// NormalizeVersion trims whitespace and prepends "v" when v is a bare semver (e.g. "0.2.0" -> "v0.2.0").
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if _, err := ParseSemVer(v); err == nil && !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

// NeedsUpgrade reports whether current should be replaced with target.
//
// When explicit is false (upgrading to latest):
//   - Non-semver current builds (such as "dev" or "dev+abc1234") are always upgradable.
//   - Valid semver current builds upgrade only when current < target.
//
// When explicit is true (--version was requested):
//   - Upgrade (or downgrade) proceeds unless current already matches target.
func NeedsUpgrade(current, target string, explicit bool) (bool, error) {
	targetSV, targetErr := ParseSemVer(target)
	curSV, curErr := ParseSemVer(current)

	if explicit {
		if curErr == nil && targetErr == nil {
			return CompareSemVer(curSV, targetSV) != 0, nil
		}
		return strings.TrimSpace(current) != strings.TrimSpace(target), nil
	}

	if targetErr != nil {
		return false, fmt.Errorf("release tag %q is not a valid semver: %w", target, targetErr)
	}
	if curErr != nil {
		return true, nil
	}
	return CompareSemVer(curSV, targetSV) < 0, nil
}

// ParseSHA256SUMS extracts the expected lowercase SHA256 hex digest for filename
// from a shasum/sha256sum-formatted manifest.
func ParseSHA256SUMS(data []byte, filename string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		digest := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name != filename {
			continue
		}
		raw, err := hex.DecodeString(digest)
		if err != nil || len(raw) != sha256.Size {
			return "", fmt.Errorf("invalid SHA256 digest %q for %s in %s", fields[0], filename, ChecksumsAssetName)
		}
		return digest, nil
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("parse %s: %w", ChecksumsAssetName, err)
	}
	return "", fmt.Errorf("%s does not contain an entry for %s", ChecksumsAssetName, filename)
}

// Release represents the subset of the GitHub Releases API response used by upgrade.
type Release struct {
	TagName string  `json:"tag_name"`
	HTMLURL string  `json:"html_url"`
	Assets  []Asset `json:"assets"`
}

// Asset represents a single downloadable release artifact.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// CommandRunner executes an external command (such as codesign) and returns its combined output.
type CommandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

func defaultRunCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// Options configures an upgrade check or installation.
type Options struct {
	CurrentVersion string
	TargetVersion  string // empty queries the latest release
	CheckOnly      bool
	TargetPath     string // empty defaults to os.Executable() (symlinks resolved)

	APIBaseURL   string        // defaults to DefaultAPIBaseURL
	Repo         string        // defaults to DefaultRepo
	HTTPClient   *http.Client  // defaults to a 5-minute timeout client
	RunCommand   CommandRunner // defaults to exec.CommandContext CombinedOutput
	Entitlements []byte        // defaults to ashore.EntitlementsPlist
	GOOS         string        // defaults to runtime.GOOS
	GOARCH       string        // defaults to runtime.GOARCH
	Stdout       io.Writer     // progress output; defaults to io.Discard
}

// Result describes the outcome of Run.
type Result struct {
	CurrentVersion  string
	TargetVersion   string
	ReleaseURL      string
	TargetPath      string
	UpdateAvailable bool
	Upgraded        bool
}

// Run checks for an Ashore release and, unless opts.CheckOnly is true, downloads,
// verifies its SHA256 checksum, ad-hoc signs it with the embedded entitlements,
// and atomically replaces the target binary.
func Run(ctx context.Context, opts Options) (Result, error) {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	if goos != "darwin" || goarch != "arm64" {
		return Result{}, fmt.Errorf("ashore upgrade: prebuilt releases are only available for darwin/arm64 (this system is %s/%s)", goos, goarch)
	}

	apiBase := strings.TrimRight(opts.APIBaseURL, "/")
	if apiBase == "" {
		apiBase = DefaultAPIBaseURL
	}
	repo := opts.Repo
	if repo == "" {
		repo = DefaultRepo
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	runner := opts.RunCommand
	if runner == nil {
		runner = defaultRunCommand
	}
	entitlements := opts.Entitlements
	if entitlements == nil {
		entitlements = ashore.EntitlementsPlist
	}
	out := opts.Stdout
	if out == nil {
		out = io.Discard
	}

	currentVer := strings.TrimSpace(opts.CurrentVersion)
	if currentVer == "" {
		currentVer = "dev"
	}
	targetVer := NormalizeVersion(opts.TargetVersion)
	if strings.ContainsAny(targetVer, "/\\") {
		return Result{}, fmt.Errorf("ashore upgrade: invalid version %q", opts.TargetVersion)
	}

	rel, err := fetchRelease(ctx, client, apiBase, repo, targetVer, currentVer)
	if err != nil {
		return Result{}, err
	}

	needsUpgrade, err := NeedsUpgrade(currentVer, rel.TagName, targetVer != "")
	if err != nil {
		return Result{}, fmt.Errorf("ashore upgrade: %w", err)
	}

	res := Result{
		CurrentVersion:  currentVer,
		TargetVersion:   rel.TagName,
		ReleaseURL:      rel.HTMLURL,
		UpdateAvailable: needsUpgrade,
	}

	if opts.CheckOnly || !needsUpgrade {
		return res, nil
	}

	targetPath, err := resolveTargetPath(opts.TargetPath)
	if err != nil {
		return res, fmt.Errorf("ashore upgrade: resolve executable path: %w", err)
	}
	res.TargetPath = targetPath

	binAsset, ok := findAsset(rel.Assets, AssetName)
	if !ok {
		return res, fmt.Errorf("ashore upgrade: release %s does not include %s", rel.TagName, AssetName)
	}
	sumsAsset, ok := findAsset(rel.Assets, ChecksumsAssetName)
	if !ok {
		return res, fmt.Errorf("ashore upgrade: release %s does not include %s", rel.TagName, ChecksumsAssetName)
	}

	targetDir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(targetDir, ".ashore-upgrade-*")
	if err != nil {
		return res, wrapWriteError(targetDir, targetVer, err)
	}
	tmpPath := tmpFile.Name()
	replaced := false
	defer func() {
		if !replaced {
			_ = os.Remove(tmpPath)
		}
	}()

	fmt.Fprintf(out, "Downloading %s for %s...\n", ChecksumsAssetName, rel.TagName)
	sumsData, err := downloadBytes(ctx, client, sumsAsset.BrowserDownloadURL, currentVer, maxChecksumsBytes)
	if err != nil {
		_ = tmpFile.Close()
		return res, fmt.Errorf("ashore upgrade: download %s: %w", ChecksumsAssetName, err)
	}
	expectedHash, err := ParseSHA256SUMS(sumsData, AssetName)
	if err != nil {
		_ = tmpFile.Close()
		return res, fmt.Errorf("ashore upgrade: %w", err)
	}

	fmt.Fprintf(out, "Downloading ashore %s...\n", rel.TagName)
	gotHash, err := downloadAndHash(ctx, client, binAsset.BrowserDownloadURL, currentVer, tmpFile)
	closeErr := tmpFile.Close()
	if err != nil {
		return res, fmt.Errorf("ashore upgrade: download %s: %w", AssetName, err)
	}
	if closeErr != nil {
		return res, fmt.Errorf("ashore upgrade: write temporary binary: %w", closeErr)
	}

	if gotHash != expectedHash {
		return res, fmt.Errorf("ashore upgrade: checksum mismatch for %s (got %s, want %s)", AssetName, gotHash, expectedHash)
	}

	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return res, fmt.Errorf("ashore upgrade: chmod temporary binary: %w", err)
	}

	if err := signAndVerify(ctx, runner, entitlements, tmpPath); err != nil {
		return res, fmt.Errorf("ashore upgrade: %w", err)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return res, wrapWriteError(targetDir, targetVer, err)
	}
	replaced = true
	res.Upgraded = true
	return res, nil
}

func fetchRelease(ctx context.Context, client *http.Client, apiBase, repo, targetVer, currentVer string) (Release, error) {
	var endpoint string
	if targetVer == "" {
		endpoint = fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, repo)
	} else {
		endpoint = fmt.Sprintf("%s/repos/%s/releases/tags/%s", apiBase, repo, url.PathEscape(targetVer))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, fmt.Errorf("ashore upgrade: build release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent(currentVer))

	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("ashore upgrade: fetch release metadata: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Release{}, formatGitHubHTTPError(resp, targetVer)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes))
	if err != nil {
		return Release{}, fmt.Errorf("ashore upgrade: read release metadata: %w", err)
	}

	var rel Release
	if err := json.Unmarshal(body, &rel); err != nil {
		return Release{}, fmt.Errorf("ashore upgrade: decode release metadata: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return Release{}, fmt.Errorf("ashore upgrade: release metadata missing tag_name")
	}
	return rel, nil
}

func formatGitHubHTTPError(resp *http.Response, targetVer string) error {
	switch resp.StatusCode {
	case http.StatusNotFound:
		if targetVer != "" {
			return fmt.Errorf("ashore upgrade: release %q not found", targetVer)
		}
		return fmt.Errorf("ashore upgrade: no published releases found")
	case http.StatusForbidden, http.StatusTooManyRequests:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return fmt.Errorf("ashore upgrade: GitHub API rate limit exceeded (HTTP %d); try again later", resp.StatusCode)
		}
	}
	return fmt.Errorf("ashore upgrade: GitHub API returned HTTP %d (%s)", resp.StatusCode, resp.Status)
}

func findAsset(assets []Asset, name string) (Asset, bool) {
	for _, a := range assets {
		if a.Name == name && strings.TrimSpace(a.BrowserDownloadURL) != "" {
			return a, true
		}
	}
	return Asset{}, false
}

func downloadBytes(ctx context.Context, client *http.Client, rawURL, currentVer string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent(currentVer))

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d (%s)", resp.StatusCode, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func downloadAndHash(ctx context.Context, client *http.Client, rawURL, currentVer string, dst io.Writer) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent(currentVer))

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, resp.Status)
	}

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, hasher), resp.Body); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func signAndVerify(ctx context.Context, runner CommandRunner, entitlements []byte, binPath string) error {
	if len(entitlements) == 0 {
		return fmt.Errorf("embedded entitlements.plist is empty")
	}

	entDir, err := os.MkdirTemp("", "ashore-entitlements-*")
	if err != nil {
		return fmt.Errorf("create temp entitlements dir: %w", err)
	}
	defer os.RemoveAll(entDir)

	entPath := filepath.Join(entDir, "entitlements.plist")
	if err := os.WriteFile(entPath, entitlements, 0o600); err != nil {
		return fmt.Errorf("write temp entitlements.plist: %w", err)
	}

	if out, err := runner(ctx, "codesign", "--sign", "-", "--entitlements", entPath, "--force", binPath); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("codesign failed: %w: %s", err, msg)
		}
		return fmt.Errorf("codesign failed: %w", err)
	}

	if out, err := runner(ctx, "codesign", "--verify", binPath); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("codesign verification failed: %w: %s", err, msg)
		}
		return fmt.Errorf("codesign verification failed: %w", err)
	}
	return nil
}

func resolveTargetPath(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved, nil
	}
	return exe, nil
}

func isPermissionError(err error) bool {
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.EROFS)
}

func wrapWriteError(targetDir, targetVer string, err error) error {
	if isPermissionError(err) {
		cmd := "ashore upgrade"
		if targetVer != "" {
			cmd += " --version " + targetVer
		}
		return fmt.Errorf("ashore upgrade: cannot write to %s (%w)\nRun with sudo:\n  sudo %s\nor reinstall into a user-writable directory (e.g. ASHORE_INSTALL_DIR=~/.local/bin)", targetDir, err, cmd)
	}
	return fmt.Errorf("ashore upgrade: cannot stage binary in %s: %w", targetDir, err)
}

func userAgent(currentVer string) string {
	return "ashore/" + currentVer
}
