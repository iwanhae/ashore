//go:build !darwin

package k8s

import (
	"fmt"
	"io"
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
	return "L4 *.ashore.local networking is only supported on macOS.\n"
}

// InspectNet always reports disabled on non-macOS platforms.
func InspectNet() NetStatus {
	return NetStatus{}
}

// EnableNet is unsupported on non-macOS platforms.
func EnableNet(stdin io.Reader, stdout, stderr io.Writer, privileged bool) error {
	return fmt.Errorf("ashore k8s net enable: only supported on macOS")
}

// DisableNet is unsupported on non-macOS platforms.
func DisableNet(stdin io.Reader, stdout, stderr io.Writer, privileged bool) error {
	return fmt.Errorf("ashore k8s net disable: only supported on macOS")
}
