#!/bin/sh
# Build the ashore binary and, on macOS, sign it so Hypervisor.framework can start.
set -eu
cd "$(dirname "$0")/.."
go build -o ashore ./cmd/ashore
if [ "$(uname -s)" = "Darwin" ]; then
	codesign --sign - --entitlements entitlements.plist --force ./ashore
fi
