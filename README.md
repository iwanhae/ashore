<div align="center">

# Ashore

**Docker Engine on macOS, without a Linux virtual machine.**

[![Release](https://img.shields.io/github/v/release/iwanhae/ashore?style=flat-square)](https://github.com/iwanhae/ashore/releases/latest)
[![CI](https://img.shields.io/github/actions/workflow/status/iwanhae/ashore/ci.yml?branch=main&label=CI&style=flat-square)](https://github.com/iwanhae/ashore/actions/workflows/ci.yml)
[![Platform](https://img.shields.io/badge/macOS-26%2B%20%7C%20Apple%20Silicon-000000?style=flat-square&logo=apple)](https://github.com/iwanhae/ashore#requirements)
[![Go](https://img.shields.io/badge/Go-1.27.4%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/github/license/iwanhae/ashore?style=flat-square)](LICENSE)

[Quick Start](#quick-start) · [How It Works](#how-it-works) · [Menu Bar](#native-menu-bar) · [Configuration](#configuration) · [CLI Reference](#cli-reference) · [Build from Source](#building-from-source)

</div>

---

Ashore runs `dockerd` directly inside a single [gvx](https://github.com/gfire-sigs/gvx) sandbox on macOS. It exposes the standard Docker Engine API over a host Unix socket, configures the `ashore` Docker CLI context automatically, and ships a native macOS menu bar monitor — all in one Go binary.

## Highlights

- **No Linux VM overhead** — Boots `docker:dind` (and optionally `rancher/k3s` for Kubernetes) inside `gvx` sandboxes; images, containers, and cluster state persist across restarts in ext4 volumes.
- **Built-in single-node Kubernetes (`k3s`)** — Opt-in `ashore k8s start` boots an unmodified `rancher/k3s` node, merges and activates the `ashore` `kubectl` context automatically, and streams local Docker images into `k3s` with `ashore k8s load <image>`.
- **Drop-in Docker CLI integration** — Automatically creates and activates the `ashore` Docker context (`unix://~/.ashore/docker.sock`) so `docker` and `docker compose` work out of the box.
- **Native macOS menu bar** — Live CPU, memory, and network sparklines per container, clickable forwarded port badges, right-click container actions, Docker context switching, and in-panel error diagnostics.
- **macOS daily-driver ready** — Login autostart via LaunchAgent (`ashore autostart`), sleep/wake handling, automatic log rotation, shell completions (`zsh`/`bash`/`fish`), and verified self-upgrades (`ashore upgrade`).
- **Self-contained & transparent** — Single binary with one non-stdlib dependency (`z.gfire.dev/gvx`). All state, sockets, logs, and volumes live cleanly inside `~/.ashore`.

## How It Works

```mermaid
flowchart LR
    CLI["docker / docker compose"] -->|"ashore context"| Sock["~/.ashore/docker.sock"]
    Menu["Native macOS Menu Bar (Cocoa)"] -->|"stats, actions, lifecycle"| Sock

    subgraph Sandbox["gvx Sandbox (Apple Silicon Hypervisor)"]
        Sock <-->|"Unix socket forward"| Dockerd["dockerd (PID 1)"]
        Dockerd --> Vol["/var/lib/docker (ext4 volume)"]
        Dockerd --> Bind["Host Bind Mounts (ashore mount)"]
        Dockerd -->|"auto-publish"| Ports["127.0.0.1:port"]
    end
```

- `ashore start` launches a detached engine process (`dockerd` inside `gvx`) and the native Cocoa menu bar process, waits until `/_ping` succeeds, and selects the `ashore` Docker context.
- Container images, volumes, and layers are stored in an ext4 volume under `~/.ashore/volumes/`.
- Published container ports bind on `127.0.0.1` automatically (`autoPublish: true`).
- `ashore stop` cleanly shuts down both `dockerd` and the menu bar.

## Quick Start

### Requirements

- **Apple Silicon Mac** (`arm64`)
- **macOS 26** or newer
- **Docker CLI** (`docker` installed on `PATH`, e.g. `brew install docker`)

### Install

```sh
curl -fsSL https://raw.githubusercontent.com/iwanhae/ashore/main/scripts/install.sh | sh
```

The first start pulls `docker:dind` and can take a few minutes. Subsequent starts reuse the cached image layers and ext4 volume.

<details>
<summary>What the installer does (security &amp; options)</summary>

1. Verifies macOS 26+, Apple Silicon (`arm64`), `docker`, and `codesign`.
2. Downloads `ashore-darwin-arm64` and `SHA256SUMS` from the [latest GitHub release](https://github.com/iwanhae/ashore/releases/latest) and checks the SHA-256 digest.
3. Strips `com.apple.quarantine` and ad-hoc signs the binary locally with `com.apple.security.hypervisor` and `com.apple.security.cs.allow-jit`.
4. Installs to `/usr/local/bin/ashore` (falling back to `~/.local/bin/ashore` if admin privileges are declined) and runs `ashore start`.

Optional environment variables:
- `ASHORE_INSTALL_DIR=/custom/bin` — override install destination.
- `ASHORE_SKIP_START=1` — install and sign without starting the engine.

</details>

### Verify & Use

```sh
docker run --rm alpine echo "hello from ashore"
ashore status
ashore stop
```

### Upgrade

Check for or install newer releases directly from GitHub Releases (with SHA-256 verification and automatic local re-signing):

```sh
ashore upgrade --check
ashore upgrade --restart
```

## Native Menu Bar

`ashore start` launches a lightweight native Cocoa menu bar item (pass `--no-menu` or `ashore config set menu false` to run headless).

| Interaction | Actions |
| :--- | :--- |
| **Left-click status icon** | Opens the live panel with total & per-container CPU, memory, Rx/Tx sparklines, container status, and an inline error banner if startup or the engine fails. |
| **Click a port badge** | Opens `http://127.0.0.1:<port>` in your default browser; **Option-click** copies the URL; `+N` reveals overflow ports. |
| **Right-click a container row** | **Copy Name**, **Copy Container ID**, **Open Logs in Terminal**, **Open Shell in Terminal**, **Restart Container**, **Stop Container**. |
| **Right-click status icon** | **Start / Stop / Restart Engine**, Docker context status & one-click switch to `ashore`, **Start / Stop / Restart Kubernetes** & `kubectl` context switch, **Open Engine / Kubernetes Log**, **Open Config**, **Reveal State Folder**, **Copy DOCKER_HOST / KUBECONFIG**, **Quit Ashore**. |

## Daily Workflows

### Built-in Kubernetes (`k3s`)

Ashore includes an optional single-node `rancher/k3s` cluster that runs in its own `gvx` sandbox (zero overhead when unused):

```sh
# Start k3s and automatically configure the "ashore" kubectl context
ashore k8s start

# Verify the cluster
kubectl get nodes

# Load a locally built Docker image directly into k3s (no registry push needed)
docker build -t myapp:dev .
ashore k8s load myapp:dev

# Optional L4 service networking (*.ashore.local + ports 80/443, one-time admin password):
#   - Dedicated local IP per Service (127.20.0.1-254) — zero port conflicts for any TCP protocol
#   - Standard ports 80/443 work without typing a port number; LoadBalancer Services get EXTERNAL-IP automatically
ashore k8s net enable
curl http://web.default.ashore.local
psql -h pg.staging.ashore.local -p 5432

# Auto-start Kubernetes whenever `ashore start` runs (optional)
ashore config set k8s true

# Stop or reset only Kubernetes (leaves Docker images/containers intact)
ashore k8s stop
ashore k8s reset
```

### Host Directory Mounts

> [!NOTE]
> Paths passed to `docker run -v` resolve **inside the sandbox**, not directly on macOS. Expose host directories first with `ashore mount`.

```sh
# Expose the current directory at the same path inside the sandbox and restart
ashore mount add . --restart

# Or map a host path to a custom guest path
ashore mount add ~/projects:/workspace --restart

# Inspect or remove mounts
ashore mount ls
ashore mount rm . --restart
```

### Start Automatically at Login

Install a user LaunchAgent (`~/Library/LaunchAgents`) so Ashore starts when you log in to macOS:

```sh
ashore autostart enable
ashore autostart status
ashore autostart disable
```

### Shell Completions

```sh
# zsh
source <(ashore completion zsh)
# or install to fpath:
ashore completion zsh > "${fpath[1]}/_ashore"

# bash
source <(ashore completion bash)

# fish
ashore completion fish > ~/.config/fish/completions/ashore.fish
```

## Configuration

Inspect or update settings with `ashore config`:

```sh
ashore config                           # show effective configuration
ashore config set memory 4g --restart   # set guest memory limit (e.g. auto, 2048m, 4g)
ashore config set menu false --restart  # run headless by default
ashore config edit                      # open config.json in $VISUAL / $EDITOR with validation
```

### Configuration Keys

| Key | Default | Description |
| :--- | :--- | :--- |
| `memory` | `auto` (`0`) | Sandbox memory limit (e.g. `auto`, `2048`, `4g`). |
| `image` | `docker:dind` | OCI image executed inside the `gvx` sandbox. |
| `volume` | `docker` | ext4 volume name mounted at `/var/lib/docker`. |
| `auto-publish` | `true` | Automatically forward published container ports to `127.0.0.1`. |
| `menu` | `true` | Launch the native macOS menu bar item on `ashore start`. |
| `socket` | `~/.ashore/docker.sock` | Host Unix socket path exposed to the Docker CLI. |
| `volume-dir` | `~/.ashore/volumes` | Directory storing ext4 volume images. |
| `cache-dir` | `~/.ashore/cache` | Directory caching pulled engine OCI layers. |
| `k8s` | `false` | Automatically start Kubernetes (`k3s`) with `ashore start`. |
| `k8s.image` | `rancher/k3s:v1.37.4-k3s1` | OCI image executed inside the Kubernetes `gvx` sandbox. |
| `k8s.volume` | `k3s` | ext4 volume name mounted at `/var/lib/rancher`. |
| `k8s.port` | `6443` | Host loopback (`127.0.0.1`) port for the Kubernetes API server. |
| `k8s.memory` | `auto` (`0`) | Memory limit for the Kubernetes sandbox (e.g. `auto`, `4g`). |
| `k8s.auto-publish` | `true` | Automatically forward listening TCP ports in the `k3s` sandbox to `127.0.0.1`. |

### State Directory Layout

All runtime files live under `~/.ashore` (overridable via `ASHORE_STATE_DIR`):

| Path | Contents |
| :--- | :--- |
| `docker.sock` | Forwarded Docker Engine Unix socket |
| `config.json` | Engine, menu bar, and host mount settings |
| `engine.pid`, `engine.log` | Detached engine PID and rotated log (`.1` backup at 10 MiB) |
| `menu.pid`, `menu.log` | Detached menu bar PID and rotated log |
| `volumes/` | Persistent ext4 image for `/var/lib/docker` |
| `cache/` | Cached OCI layers for the engine image |

## CLI Reference

Run `ashore <command> --help` for full flag details. Flags may appear before or after positional arguments.

### Lifecycle

| Command | Description |
| :--- | :--- |
| `ashore start [--no-menu] [--no-context] [--k8s] [-v]` | Start the engine, activate the `ashore` Docker context, and launch the menu bar (`--k8s` also starts Kubernetes). |
| `ashore stop [--force] [--keep-menu]` | Stop the engine, Kubernetes (if running), and close the menu bar. |
| `ashore restart [--no-menu] [--no-context] [--k8s] [-v]` | Restart the engine cleanly. |
| `ashore status [--json]` | Show engine, Docker API, active context, mount, and Kubernetes status. |
| `ashore k8s <start\|stop\|restart\|status\|logs\|load\|use\|kubeconfig\|reset>` | Manage the built-in single-node `k3s` Kubernetes cluster. |

### Configuration

| Command | Description |
| :--- | :--- |
| `ashore mount [ls \| add <host>[:<guest>] \| rm <path>]` | Manage host directories exposed inside the sandbox (`--restart` supported). |
| `ashore config [show \| set <key> <val> \| edit \| path]` | View, update, or edit `~/.ashore/config.json`. |
| `ashore use` | Switch the active Docker CLI context to `ashore`. |
| `ashore autostart [status \| enable \| disable]` | Manage automatic startup at macOS login via LaunchAgent. |
| `ashore completion <zsh\|bash\|fish>` | Print shell completion script to stdout. |

### Diagnostics & Maintenance

| Command | Description |
| :--- | :--- |
| `ashore logs [-f] [-n 100] [--all] [--k8s] [--menu]` | View or follow engine, Kubernetes, or menu bar logs. |
| `ashore doctor` | Verify macOS prerequisites, codesigning, config, LaunchAgent, Docker context, and health. |
| `ashore reset [--cache] [--all] [-y]` | Stop Ashore and wipe stored volumes (`--cache` also clears OCI cache, `--all` removes `~/.ashore` and the Docker context). |
| `ashore upgrade [--check] [--version vX.Y.Z] [--restart]` | Check for or install a release from GitHub with SHA-256 verification. |
| `ashore version` | Print version and target platform. |

## Troubleshooting

```sh
ashore doctor          # run full environment & health checks
ashore logs -f         # stream live engine logs
ashore logs --menu     # inspect menu bar logs
ashore reset --all     # clean slate (removes volumes, cache, config, and context)
```

## Building from Source

Requires **Go 1.27.4+**, **Xcode Command Line Tools** (for cgo/Cocoa & `codesign`), and Apple Silicon macOS.

```sh
git clone https://github.com/iwanhae/ashore.git
cd ashore
make build
```

> [!IMPORTANT]
> Always build with `make build` (or `./scripts/build-darwin.sh`) rather than plain `go build`. The script ad-hoc signs the binary with [entitlements.plist](entitlements.plist) (`com.apple.security.hypervisor`); an unsigned binary cannot boot the sandbox.

Run verification checks locally:

```sh
go vet ./... && go test -race ./...
```

## License

[Apache License 2.0](LICENSE)
