//go:build darwin

package k8s

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	ResolverPath     = "/etc/resolver/ashore.local"
	PFAnchorPath     = "/etc/pf.anchors/dev.ashore"
	PFAnchorName     = "com.apple/ashore"
	PFTokenPath      = "/var/run/ashore-pf.token"
	LaunchDaemonPath = "/Library/LaunchDaemons/dev.ashore.net.plist"
	SetupScriptDir   = "/Library/Application Support/Ashore"
	SetupScriptPath  = "/Library/Application Support/Ashore/net-setup.sh"
)

// NetStatus reports whether macOS L4 local networking (*.ashore.local) is
// configured and active.
type NetStatus struct {
	Enabled    bool `json:"enabled"`
	ResolverOK bool `json:"resolverOk"`
	LoopbackOK bool `json:"loopbackOk"`
	PFOK       bool `json:"pfOk"`
}

// NetEnableExplanation returns a plain-language explanation of why one-time
// administrator privileges are required to enable *.ashore.local.
func NetEnableExplanation() string {
	return strings.TrimSpace(`
Enabling *.ashore.local needs your macOS administrator password once so Ashore can:
  1. Tell macOS to send *.ashore.local addresses to your local machine.
  2. Reserve local addresses (127.20.0.1-254) so every Kubernetes Service gets
     its own address — databases and apps never clash on the same port.
  3. Forward standard web ports (80 and 443) so you can open URLs without
     typing a port number.

This setup runs briefly at startup and exits — Ashore itself never runs as root.
You can turn it off and remove all system files anytime with:
  ashore k8s net disable
`) + "\n"
}

// InspectNet checks whether *.ashore.local L4 networking is configured and
// active on this Mac. It does not require root privileges.
func InspectNet() NetStatus {
	var st NetStatus
	if data, err := os.ReadFile(ResolverPath); err == nil {
		text := string(data)
		if strings.Contains(text, "127.0.0.1") && strings.Contains(text, fmt.Sprintf("%d", LocalDNSPort)) {
			st.ResolverOK = true
		}
	}
	st.LoopbackOK = loopbackHasAddress("127.20.0.1")
	if _, err1 := os.Stat(PFAnchorPath); err1 == nil {
		if _, err2 := os.Stat(LaunchDaemonPath); err2 == nil {
			st.PFOK = true
		}
	}
	st.Enabled = st.ResolverOK && st.LoopbackOK && st.PFOK
	return st
}

func loopbackHasAddress(ipStr string) bool {
	iface, err := net.InterfaceByName("lo0")
	if err != nil {
		return false
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		if ipNet.IP.String() == ipStr {
			return true
		}
	}
	return false
}

// EnableNet installs and activates *.ashore.local L4 networking on macOS.
// When called as a non-root user, it prints a plain-language explanation and
// re-execs itself via sudo.
func EnableNet(stdin io.Reader, stdout, stderr io.Writer, privileged bool) error {
	if os.Geteuid() != 0 {
		if privileged {
			return fmt.Errorf("ashore k8s net enable: must run as root")
		}
		fmt.Fprintln(stdout, NetEnableExplanation())
		return runSelfWithSudo(stdin, stdout, stderr, "k8s", "net", "enable", "--privileged")
	}
	if err := installNetFiles(); err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", SetupScriptPath)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ashore k8s net enable: activate network: %w", err)
	}
	// Register LaunchDaemon for future reboots (ignore if already bootstrapped).
	_ = exec.Command("launchctl", "bootout", "system", LaunchDaemonPath).Run()
	if out, err := exec.Command("launchctl", "bootstrap", "system", LaunchDaemonPath).CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			fmt.Fprintf(stderr, "ashore k8s net enable: launchctl bootstrap warning: %s\n", msg)
		}
	}
	fmt.Fprintln(stdout, "Enabled *.ashore.local L4 networking (127.20.0.1-254, ports 80/443).")
	fmt.Fprintln(stdout, "Services are now reachable at <service>.<namespace>.ashore.local:<port>.")
	return nil
}

// DisableNet removes *.ashore.local L4 networking files and loopback aliases.
func DisableNet(stdin io.Reader, stdout, stderr io.Writer, privileged bool) error {
	if os.Geteuid() != 0 {
		if privileged {
			return fmt.Errorf("ashore k8s net disable: must run as root")
		}
		fmt.Fprintln(stdout, "Removing *.ashore.local system network configuration requires administrator privileges.")
		return runSelfWithSudo(stdin, stdout, stderr, "k8s", "net", "disable", "--privileged")
	}

	_ = exec.Command("launchctl", "bootout", "system", LaunchDaemonPath).Run()
	_ = os.Remove(LaunchDaemonPath)

	// Flush only our pf anchor and release our pfctl -E reference token.
	_ = exec.Command("pfctl", "-a", PFAnchorName, "-F", "all").Run()
	if tok, err := os.ReadFile(PFTokenPath); err == nil {
		if t := strings.TrimSpace(string(tok)); t != "" {
			_ = exec.Command("pfctl", "-X", t).Run()
		}
		_ = os.Remove(PFTokenPath)
	}
	_ = os.Remove(PFAnchorPath)
	_ = os.Remove(ResolverPath)
	_ = os.Remove(SetupScriptPath)
	_ = os.Remove(SetupScriptDir)

	// Remove 127.20.0.1..254 aliases from lo0.
	script := `i=1; while [ "$i" -le 254 ]; do ifconfig lo0 -alias "127.20.0.$i" 2>/dev/null || true; i=$((i + 1)); done`
	_ = exec.Command("/bin/sh", "-c", script).Run()

	fmt.Fprintln(stdout, "Disabled *.ashore.local L4 networking and removed system files.")
	return nil
}

func runSelfWithSudo(stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("ashore: locate binary: %w", err)
	}
	sudoArgs := append([]string{exe}, args...)
	cmd := exec.Command("sudo", sudoArgs...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func installNetFiles() error {
	if err := os.MkdirAll(filepath.Dir(ResolverPath), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(ResolverPath), err)
	}
	resolverBody := fmt.Sprintf("# Managed by Ashore (ashore k8s net disable to remove)\nnameserver 127.0.0.1\nport %d\n", LocalDNSPort)
	if err := os.WriteFile(ResolverPath, []byte(resolverBody), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", ResolverPath, err)
	}

	if err := os.MkdirAll(filepath.Dir(PFAnchorPath), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(PFAnchorPath), err)
	}
	pfBody := fmt.Sprintf(
		"# Managed by Ashore (ashore k8s net disable to remove)\n"+
			"rdr pass on lo0 inet proto tcp to 127.20.0.0/24 port 80 -> 127.20.0.0/24 port %d bitmask\n"+
			"rdr pass on lo0 inet proto tcp to 127.20.0.0/24 port 443 -> 127.20.0.0/24 port %d bitmask\n",
		LocalHTTPPort, LocalHTTPSPort,
	)
	if err := os.WriteFile(PFAnchorPath, []byte(pfBody), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", PFAnchorPath, err)
	}

	if err := os.MkdirAll(SetupScriptDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", SetupScriptDir, err)
	}
	setupScript := fmt.Sprintf(`#!/bin/sh
set -eu
addresses=$(ifconfig lo0)
echo "$addresses" | awk '
	$1 == "inet" { mask[$2] = $4 }
	END {
		for (i = 1; i <= 254; i++) {
			ip = "127.20.0." i
			if (!(ip in mask)) print ip, "add"
			else if (mask[ip] != "0xffffffff") print ip, "replace"
		}
	}' | while read -r ip action; do
	if [ "$action" = replace ]; then
		ifconfig lo0 -alias "$ip"
	fi
	ifconfig lo0 alias "$ip" netmask 255.255.255.255 up
done
pfctl -a %q -f %q 2>/dev/null || pfctl -a %q -f %q
if [ ! -f %q ]; then
	out=$(pfctl -E 2>&1 || true)
	tok=$(printf '%%s\n' "$out" | sed -n 's/^Token : //p' | head -n 1)
	if [ -n "$tok" ]; then
		printf '%%s\n' "$tok" > %q
	fi
fi
`, PFAnchorName, PFAnchorPath, PFAnchorName, PFAnchorPath, PFTokenPath, PFTokenPath)
	if err := os.WriteFile(SetupScriptPath, []byte(setupScript), 0o755); err != nil {
		return fmt.Errorf("write %s: %w", SetupScriptPath, err)
	}

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>dev.ashore.net</string>
	<key>ProgramArguments</key>
	<array>
		<string>/bin/sh</string>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
</dict>
</plist>
`, SetupScriptPath)
	if err := os.WriteFile(LaunchDaemonPath, []byte(plist), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", LaunchDaemonPath, err)
	}
	return nil
}
