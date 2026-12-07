#!/bin/sh
# Build the ashore binary and, on macOS, sign it so Hypervisor.framework can start.
set -eu
cd "$(dirname "$0")/.."
ver="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
go build -ldflags "-X main.version=${ver}" -o ashore ./cmd/ashore
if [ "$(uname -s)" = "Darwin" ]; then
	codesign --sign - --entitlements entitlements.plist --force ./ashore
fi
