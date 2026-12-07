// Package ashore embeds shared repository assets for internal packages.
package ashore

import _ "embed"

// EntitlementsPlist is the macOS entitlements plist required to ad-hoc sign
// the ashore binary with Hypervisor.framework access.
//
//go:embed entitlements.plist
var EntitlementsPlist []byte
