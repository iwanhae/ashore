package supervisor

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"ashore/internal/autostart"
	"ashore/internal/config"
	"ashore/internal/dockerctx"
	"ashore/internal/dockersock"
	"ashore/internal/k8s"
	"ashore/internal/kubectx"
)

var k8sNetInspect = k8s.InspectNet

// CheckResult is one diagnostic item emitted by Doctor.
type CheckResult struct {
	Name   string
	Status string // "ok", "warn", "fail"
	Detail string
	Fix    string
}

// Doctor checks prerequisites and environment health, printing a report to w.
// It returns true when no check has status "fail".
func Doctor(stateDir string, w io.Writer) bool {
	checks := []CheckResult{
		checkPlatform(),
		checkSigning(),
		checkConfig(stateDir),
	}
	cfg, cfgErr := config.Load(stateDir)
	checks = append(checks, checkDocker(cfg, cfgErr == nil)...)
	checks = append(checks, checkEngine(stateDir, cfg, cfgErr == nil))
	checks = append(checks, checkK8s(stateDir, cfg, cfgErr == nil)...)
	checks = append(checks, checkK8sNet())
	if c, ok := checkAutostart(); ok {
		checks = append(checks, c)
	}

	ok := true
	for _, c := range checks {
		if c.Status == "fail" {
			ok = false
		}
		fmt.Fprintf(w, "[%-4s] %-14s %s\n", c.Status, c.Name, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(w, "       fix: %s\n", c.Fix)
		}
	}
	return ok
}

func checkPlatform() CheckResult {
	if runtime.GOOS != "darwin" {
		return CheckResult{
			Name:   "platform",
			Status: "fail",
			Detail: fmt.Sprintf("%s/%s (Ashore requires macOS on Apple Silicon)", runtime.GOOS, runtime.GOARCH),
		}
	}
	if runtime.GOARCH != "arm64" {
		return CheckResult{
			Name:   "platform",
			Status: "fail",
			Detail: fmt.Sprintf("darwin/%s (Apple Silicon arm64 required)", runtime.GOARCH),
		}
	}
	out, err := exec.Command("sw_vers", "-productVersion").Output()
	if err != nil {
		return CheckResult{
			Name:   "platform",
			Status: "warn",
			Detail: "darwin/arm64 (could not read macOS version)",
		}
	}
	ver := strings.TrimSpace(string(out))
	majorStr, _, _ := strings.Cut(ver, ".")
	major, _ := strconv.Atoi(majorStr)
	if major < 26 {
		return CheckResult{
			Name:   "platform",
			Status: "fail",
			Detail: fmt.Sprintf("macOS %s arm64 (macOS 26 or newer required)", ver),
		}
	}
	return CheckResult{
		Name:   "platform",
		Status: "ok",
		Detail: fmt.Sprintf("macOS %s (arm64)", ver),
	}
}

func checkSigning() CheckResult {
	if runtime.GOOS != "darwin" {
		return CheckResult{Name: "entitlements", Status: "warn", Detail: "skipped on non-macOS"}
	}
	exe, err := os.Executable()
	if err != nil {
		return CheckResult{Name: "entitlements", Status: "warn", Detail: fmt.Sprintf("could not locate binary: %v", err)}
	}
	out, err := exec.Command("codesign", "-d", "--entitlements", "-", "--xml", exe).CombinedOutput()
	if err != nil {
		return CheckResult{
			Name:   "entitlements",
			Status: "fail",
			Detail: "binary is not signed with hypervisor entitlement",
			Fix:    "build with `./scripts/build-darwin.sh` or sign with `codesign --sign - --entitlements entitlements.plist --force " + exe + "`",
		}
	}
	if !strings.Contains(string(out), "com.apple.security.hypervisor") {
		return CheckResult{
			Name:   "entitlements",
			Status: "fail",
			Detail: "missing com.apple.security.hypervisor entitlement",
			Fix:    "build with `./scripts/build-darwin.sh`",
		}
	}
	return CheckResult{
		Name:   "entitlements",
		Status: "ok",
		Detail: "com.apple.security.hypervisor present",
	}
}

func checkConfig(stateDir string) CheckResult {
	cfg, err := config.Load(stateDir)
	if err != nil {
		return CheckResult{
			Name:   "config",
			Status: "fail",
			Detail: err.Error(),
			Fix:    "run `ashore config edit` to fix " + config.FilePath(stateDir),
		}
	}
	return CheckResult{
		Name:   "config",
		Status: "ok",
		Detail: fmt.Sprintf("%s (socket %d/103 bytes)", config.FilePath(stateDir), len(cfg.Socket)),
	}
}

func checkDocker(cfg config.Config, hasCfg bool) []CheckResult {
	info := dockerctx.Inspect()
	if !info.DockerAvailable {
		return []CheckResult{{
			Name:   "docker CLI",
			Status: "fail",
			Detail: "docker not found on PATH",
			Fix:    "install the Docker CLI (e.g. `brew install docker`)",
		}}
	}
	res := []CheckResult{{
		Name:   "docker CLI",
		Status: "ok",
		Detail: info.DockerPath,
	}}

	socket := ""
	if hasCfg {
		socket = cfg.Socket
	}
	switch {
	case info.DockerHostEnv != "" && (!hasCfg || info.DockerHostEnv != config.DockerHost(socket)):
		res = append(res, CheckResult{
			Name:   "docker context",
			Status: "warn",
			Detail: fmt.Sprintf("DOCKER_HOST=%s overrides active context %q", info.DockerHostEnv, info.ActiveContext),
			Fix:    "run `unset DOCKER_HOST` in your shell",
		})
	case info.ActiveIsAshore(socket):
		res = append(res, CheckResult{
			Name:   "docker context",
			Status: "ok",
			Detail: fmt.Sprintf("%s (%s)", dockerctx.ContextName, info.AshoreHost),
		})
	case info.ActiveContext == dockerctx.ContextName && hasCfg && info.AshoreHost != config.DockerHost(socket):
		res = append(res, CheckResult{
			Name:   "docker context",
			Status: "warn",
			Detail: fmt.Sprintf("%s points to %s (expected %s)", dockerctx.ContextName, info.AshoreHost, config.DockerHost(socket)),
			Fix:    "run `ashore use`",
		})
	default:
		res = append(res, CheckResult{
			Name:   "docker context",
			Status: "warn",
			Detail: fmt.Sprintf("active context is %q (not %q)", info.ActiveContext, dockerctx.ContextName),
			Fix:    "run `ashore use`",
		})
	}
	return res
}

func checkEngine(stateDir string, cfg config.Config, hasCfg bool) CheckResult {
	pid, running := enginePID(stateDir)
	if !running {
		return CheckResult{
			Name:   "engine",
			Status: "warn",
			Detail: "stopped",
			Fix:    "run `ashore start`",
		}
	}
	if hasCfg && dockersock.Ping(cfg.Socket) {
		return CheckResult{
			Name:   "engine",
			Status: "ok",
			Detail: fmt.Sprintf("running (pid %d), API ready", pid),
		}
	}
	return CheckResult{
		Name:   "engine",
		Status: "warn",
		Detail: fmt.Sprintf("running (pid %d), API not ready", pid),
		Fix:    "inspect logs with `ashore logs`",
	}
}

func checkK8s(stateDir string, cfg config.Config, hasCfg bool) []CheckResult {
	pid, running := k8sPID(stateDir)
	kinfo := kubectx.Inspect()
	if !running && (!hasCfg || !cfg.K8s.Enabled) && !kinfo.AshoreExists {
		return []CheckResult{{
			Name:   "kubernetes",
			Status: "ok",
			Detail: "disabled (run `ashore k8s start` to start)",
		}}
	}

	var res []CheckResult
	if !kinfo.KubectlAvailable {
		res = append(res, CheckResult{
			Name:   "kubectl CLI",
			Status: "warn",
			Detail: "kubectl not found on PATH",
			Fix:    "install kubectl (e.g. `brew install kubectl`)",
		})
	} else {
		res = append(res, CheckResult{
			Name:   "kubectl CLI",
			Status: "ok",
			Detail: kinfo.KubectlPath,
		})
		server := ""
		if hasCfg {
			server = config.K8sAPIServerURL(cfg.K8s.Port)
		}
		switch {
		case kubeconfigEnvOverrides(kinfo.KubeconfigEnv, config.K8sKubeconfigPath(stateDir)):
			res = append(res, CheckResult{
				Name:   "kube context",
				Status: "warn",
				Detail: fmt.Sprintf("KUBECONFIG=%s may override %q context", kinfo.KubeconfigEnv, kubectx.ContextName),
				Fix:    "run `unset KUBECONFIG` or `export KUBECONFIG=" + config.K8sKubeconfigPath(stateDir) + "`",
			})
		case kinfo.ActiveIsAshore(server):
			res = append(res, CheckResult{
				Name:   "kube context",
				Status: "ok",
				Detail: fmt.Sprintf("%s (%s)", kubectx.ContextName, kinfo.AshoreServer),
			})
		default:
			res = append(res, CheckResult{
				Name:   "kube context",
				Status: "warn",
				Detail: fmt.Sprintf("active context is %q (not %q)", kinfo.ActiveContext, kubectx.ContextName),
				Fix:    "run `ashore k8s use`",
			})
		}
	}

	if !running {
		if hasCfg && k8sPortInUse(cfg.K8s.Port) {
			res = append(res, CheckResult{
				Name:   "kubernetes",
				Status: "warn",
				Detail: fmt.Sprintf("stopped, and port %d is already in use on 127.0.0.1", cfg.K8s.Port),
				Fix:    "change port with `ashore config set k8s.port <port>`",
			})
		} else {
			res = append(res, CheckResult{
				Name:   "kubernetes",
				Status: "warn",
				Detail: "stopped",
				Fix:    "run `ashore k8s start`",
			})
		}
		return res
	}

	if hasCfg && k8sReadyCheck(config.K8sKubeconfigPath(stateDir), cfg.K8s.Port) {
		res = append(res, CheckResult{
			Name:   "kubernetes",
			Status: "ok",
			Detail: fmt.Sprintf("running (pid %d), API ready (%s)", pid, config.K8sAPIServerURL(cfg.K8s.Port)),
		})
	} else {
		res = append(res, CheckResult{
			Name:   "kubernetes",
			Status: "warn",
			Detail: fmt.Sprintf("running (pid %d), API not ready", pid),
			Fix:    "inspect logs with `ashore logs --k8s`",
		})
	}
	return res
}

func checkK8sNet() CheckResult {
	if runtime.GOOS != "darwin" {
		return CheckResult{
			Name:   "k8s network",
			Status: "warn",
			Detail: "skipped on non-macOS",
		}
	}
	st := k8sNetInspect()
	if st.Enabled {
		return CheckResult{
			Name:   "k8s network",
			Status: "ok",
			Detail: "enabled (*.ashore.local -> 127.20.0.1-254)",
		}
	}
	if st.ResolverOK || st.LoopbackOK || st.PFOK {
		return CheckResult{
			Name:   "k8s network",
			Status: "fail",
			Detail: "incomplete (*.ashore.local setup is partially configured)",
			Fix:    "run `ashore k8s net enable` to repair, or `ashore k8s net disable` to clean up",
		}
	}
	return CheckResult{
		Name:   "k8s network",
		Status: "fail",
		Detail: "disabled (*.ashore.local direct service access is off)",
		Fix:    "run `ashore k8s net enable` (asks for your macOS admin password once to set up *.ashore.local; Ashore itself never runs as root)",
	}
}

func checkAutostart() (CheckResult, bool) {
	plistPath, err := autostart.DefaultPlistPath()
	if err != nil {
		return CheckResult{}, false
	}
	exe, _ := autostart.ExecutablePath()
	return checkAutostartAt(plistPath, exe)
}

func checkAutostartAt(plistPath, exe string) (CheckResult, bool) {
	if plistPath == "" {
		return CheckResult{}, false
	}
	info, err := autostart.Status(plistPath, exe)
	if err != nil {
		if !info.Enabled {
			return CheckResult{}, false
		}
		return CheckResult{
			Name:   "autostart",
			Status: "warn",
			Detail: fmt.Sprintf("invalid plist %s: %v", plistPath, err),
			Fix:    "run `ashore autostart enable`",
		}, true
	}
	if !info.Enabled {
		return CheckResult{}, false
	}
	if info.BinaryPath == "" {
		return CheckResult{
			Name:   "autostart",
			Status: "warn",
			Detail: fmt.Sprintf("enabled (%s), missing binary path", info.PlistPath),
			Fix:    "run `ashore autostart enable`",
		}, true
	}
	if !info.BinaryExists {
		return CheckResult{
			Name:   "autostart",
			Status: "warn",
			Detail: fmt.Sprintf("enabled, but binary %s does not exist", info.BinaryPath),
			Fix:    "run `ashore autostart enable`",
		}, true
	}
	if exe != "" && !info.BinaryMatches {
		return CheckResult{
			Name:   "autostart",
			Status: "warn",
			Detail: fmt.Sprintf("enabled, points to %s (current binary is %s)", info.BinaryPath, exe),
			Fix:    "run `ashore autostart enable`",
		}, true
	}
	return CheckResult{
		Name:   "autostart",
		Status: "ok",
		Detail: fmt.Sprintf("enabled (%s)", info.BinaryPath),
	}, true
}
