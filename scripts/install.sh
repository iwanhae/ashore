#!/bin/sh
# Download the Ashore release, sign it on this Mac, and start dockerd.
# ASHORE_INSTALL_DIR overrides the install directory.
# ASHORE_SKIP_START=1 installs and signs without starting the engine.
set -eu

repo="iwanhae/ashore"
asset="ashore-darwin-arm64"
dest_dir="${ASHORE_INSTALL_DIR:-/usr/local/bin}"
base="https://github.com/${repo}/releases/latest/download"

die() {
	printf 'ashore: %s\n' "$1" >&2
	exit 1
}

if [ "$(uname -s)" != "Darwin" ]; then
	die "this installer runs on macOS"
fi
if [ "$(uname -m)" != "arm64" ]; then
	die "this release is Apple Silicon (arm64) only"
fi
major=$(sw_vers -productVersion | cut -d. -f1)
if [ "$major" -lt 26 ]; then
	die "needs macOS 26 or newer (this Mac is $(sw_vers -productVersion))"
fi
if ! command -v docker >/dev/null 2>&1; then
	die "Docker CLI is not installed. Install it, then run this script again"
fi
if ! command -v codesign >/dev/null 2>&1; then
	die "codesign is missing"
fi

workdir=$(mktemp -d)
trap 'rm -rf "$workdir"' EXIT

printf 'Downloading Ashore\n'
curl -fL --retry 3 -o "$workdir/$asset" "$base/$asset" || die "could not download $base/$asset"
curl -fL --retry 3 -o "$workdir/SHA256SUMS" "$base/SHA256SUMS" || die "could not download $base/SHA256SUMS"
(
	cd "$workdir"
	shasum -a 256 -c SHA256SUMS
) || die "checksum did not match"

xattr -d com.apple.quarantine "$workdir/$asset" 2>/dev/null || true
chmod 755 "$workdir/$asset"

cat >"$workdir/entitlements.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.hypervisor</key>
	<true/>
	<key>com.apple.security.cs.allow-jit</key>
	<true/>
</dict>
</plist>
EOF

codesign --sign - --entitlements "$workdir/entitlements.plist" --force "$workdir/$asset"
codesign --verify "$workdir/$asset"

place() {
	src=$1
	dst_dir=$2
	mkdir -p "$dst_dir"
	cp -f "$src" "$dst_dir/ashore"
	chmod 755 "$dst_dir/ashore"
}

requested="$dest_dir"
if { [ -d "$dest_dir" ] && [ -w "$dest_dir" ]; } || { mkdir -p "$dest_dir" 2>/dev/null && [ -w "$dest_dir" ]; }; then
	place "$workdir/$asset" "$dest_dir"
else
	printf 'Installing into %s needs an admin password.\n' "$dest_dir"
	if sudo mkdir -p "$dest_dir" && sudo cp -f "$workdir/$asset" "$dest_dir/ashore" && sudo chmod 755 "$dest_dir/ashore"; then
		:
	else
		dest_dir="${HOME}/.local/bin"
		printf 'Could not write %s. Installing into %s.\n' "$requested" "$dest_dir"
		place "$workdir/$asset" "$dest_dir"
		case ":$PATH:" in
		*":$dest_dir:"*) ;;
		*)
			printf 'This directory is not on PATH. Open a new terminal after:\n'
			printf '  export PATH="%s:$PATH"\n' "$dest_dir"
			;;
		esac
	fi
fi
if [ -w "$dest_dir/ashore" ]; then
	xattr -d com.apple.quarantine "$dest_dir/ashore" 2>/dev/null || true
else
	sudo xattr -d com.apple.quarantine "$dest_dir/ashore" 2>/dev/null || true
fi
codesign --verify "$dest_dir/ashore"

printf 'Installed %s\n' "$dest_dir/ashore"

if [ "${ASHORE_SKIP_START:-}" = "1" ]; then
	exit 0
fi

state="${ASHORE_STATE_DIR:-$HOME/.ashore}"
docker_host="unix://${state}/docker.sock"
printf 'Starting dockerd. The first launch pulls docker:dind and can take several minutes.\n'
"$dest_dir/ashore" start

if ! docker context inspect ashore >/dev/null 2>&1; then
	docker context create ashore --docker "host=${docker_host}"
fi
docker context use ashore
printf '\nDocker context: ashore\n'
printf 'Try: docker run --rm alpine echo ok\n'
