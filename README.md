<div align="center">

# Ashore

**Docker Engine & single-node Kubernetes (`k3s`) on macOS, without a Linux virtual machine.**

[![Release](https://img.shields.io/github/v/release/iwanhae/ashore?style=flat-square)](https://github.com/iwanhae/ashore/releases/latest)
[![CI](https://img.shields.io/github/actions/workflow/status/iwanhae/ashore/ci.yml?branch=main&label=CI&style=flat-square)](https://github.com/iwanhae/ashore/actions/workflows/ci.yml)
[![Platform](https://img.shields.io/badge/macOS-26%2B%20%7C%20Apple%20Silicon-000000?style=flat-square&logo=apple)](https://github.com/iwanhae/ashore#requirements)
[![Go](https://img.shields.io/badge/Go-1.27.4%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/github/license/iwanhae/ashore?style=flat-square)](LICENSE)

[Quick Start](#quick-start) · [Benchmarks](#benchmarks) · [How It Works](#how-it-works) · [Menu Bar](#native-menu-bar) · [Configuration](#configuration) · [CLI Reference](#cli-reference) · [Build from Source](#building-from-source)

</div>

---

Ashore runs `dockerd` and an optional single-node `k3s` Kubernetes cluster inside [gvx](https://github.com/gfire-sigs/gvx) sandboxes on macOS. It exposes the standard Docker Engine API over a host Unix socket, configures the `ashore` Docker and `kubectl` contexts automatically, routes Kubernetes Services directly at L4 via `*.ashore.local`, and ships a native macOS menu bar monitor — all in one Go binary.

## Highlights

- **No Linux VM overhead** — Boots `docker:dind` (and optionally `rancher/k3s` for Kubernetes) inside `gvx` sandboxes; images, containers, and cluster state persist across restarts in ext4 volumes.
- **Built-in single-node Kubernetes (`k3s`) + L4 `*.ashore.local` networking** — `ashore k8s start` boots an unmodified `rancher/k3s` node, activates the `ashore` `kubectl` context, streams local Docker images directly into `k3s` (`ashore k8s load <image>`), and with one-time `ashore k8s net enable` gives every Service its own local IP (`127.20.0.1-254`) reachable via `<svc>.ashore.local` / `<svc>.<ns>.ashore.local` on ports `80`, `443`, and `1024+` (HTTP, gRPC, Postgres, Redis, Gateway API).
- **Local dev & AI coding agent friendly** — Build an image in Docker, load it into `k3s` with no registry push, deploy manifests, and immediately curl or connect to the exposed Service in one tight local loop. `ashore --help` documents complete workflows and `ashore status --json` / `ashore k8s status --json` / `ashore doctor` provide machine-readable readiness checks.
- **Drop-in Docker CLI integration** — Automatically creates and activates the `ashore` Docker context (`unix://~/.ashore/docker.sock`) so `docker` and `docker compose` work out of the box.
- **Native macOS menu bar** — Unified **Docker** and **K8s** tabs with live CPU/memory/network sparklines, clickable `*.ashore.local` Service rows and forwarded port badges, Pod & container right-click actions (`Logs`, `Shell`, `Delete`/`Restart`), and in-panel error diagnostics.
- **macOS daily-driver ready** — Login autostart via LaunchAgent (`ashore autostart`), sleep/wake handling, automatic log rotation, shell completions (`zsh`/`bash`/`fish`), and verified self-upgrades (`ashore upgrade`).
- **Self-contained & transparent** — Single binary with one non-stdlib dependency (`z.gfire.dev/gvx`). All state, sockets, logs, and volumes live cleanly inside `~/.ashore`.

## Benchmarks

Measured on a MacBook Air (Apple M2, 24 GB, macOS 26.5.2). One engine at a time, product defaults, no running containers. Cold start is the median of 3 runs from a fully stopped engine to a ready Docker API. Idle memory is host RSS after 60 seconds of settle.

| | Ashore 2.1.1 | OrbStack 2.2.5 | Docker Desktop 4.103.0 | Colima 0.10.3 |
| :--- | ---: | ---: | ---: | ---: |
| App / install size | **49 MB** | 702 MB | 2.1 GB | 123 MB + VM disk |
| Cold start to `docker info` | **0.75 s** | 1.10 s | 3.19 s | 9.52 s |
| Idle memory | **372 MB** | 948 MB | 1.24 GB | 1.62 GB |
| Idle host processes | **1** | 2 | 13 | 4 |
| Warm `docker run --rm alpine true` | 0.32 s | 0.22 s | 0.17 s | **0.15 s** |
| Compose up, 3 services | 3.13 s | 3.29 s | 2.70 s | **2.46 s** |
| Bind-mount `find` over 2,000 files | 0.36 s | 0.21 s | 0.35 s | **0.16 s** |
| Kubernetes ready | **4.9 s** | 5.3 s | not measured | 118 s |

Ashore is smallest and fastest to boot, and uses the least idle memory. After containers are already running, OrbStack, Docker Desktop, and Colima are a bit quicker on `docker run`, Compose, and bind-mount `find`. Image pull times are omitted because the network dominates that measurement.

Full method, raw numbers, and Kubernetes notes: [BENCHMARKS.md](BENCHMARKS.md).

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
| **Left-click status icon** | Opens the live panel with a **Docker / K8s** tab switcher, aggregate & per-container/pod sparklines, and inline error banners. |
| **Docker tab** | Click a port badge to open `http://127.0.0.1:<port>` (**Option-click** copies URL); right-click a container for **Logs**, **Shell**, **Restart**, **Stop**, **Copy Name / ID**. |
| **K8s tab** | Shows exposed **Services** (`*.ashore.local` — click to open in browser, right-click to copy address/URL), workload **Pods** with CPU/Memory sparklines, and a collapsible `kube-system` section. Right-click a pod for **Logs**, **Shell**, **Delete Pod**, **Copy Pod Name**. |
| **Right-click status icon** | **Start / Stop / Restart** Docker or Kubernetes, switch Docker / `kubectl` context to `ashore`, open logs or config, copy `DOCKER_HOST` / `KUBECONFIG`, or **Quit Ashore**. |

## Daily Workflows

### Local Docker -> Kubernetes -> Service Test Loop (Dev & AI Agents)

Ashore is designed so both developers and AI coding agents can run a full build-deploy-verify loop locally with zero external registries or port-forwarding boilerplate:

```sh
# 1. Start Docker and Kubernetes (k3s) together
ashore start --k8s

# 2. Enable *.ashore.local L4 service routing once (prompts for sudo once)
ashore k8s net enable

# 3. Build locally in Docker and stream directly into k3s (no registry push)
docker build -t myapp:dev .
ashore k8s load myapp:dev

# 4. Deploy to k3s (use imagePullPolicy: IfNotPresent or Never for local tags)
kubectl apply -f k8s/
kubectl rollout status deploy/myapp

# 5. Hit the exposed Kubernetes Service directly over *.ashore.local
curl -fsS http://myapp.ashore.local/healthz          # default namespace, port 80
curl -fsS http://api.staging.ashore.local:8080/ping  # any namespace & TCP port (>=1024)
psql -h pg.staging.ashore.local -p 5432              # raw TCP works too (Postgres, Redis, gRPC)
```

> [!TIP]
> **Using Ashore with AI coding agents:** Point your agent at `ashore --help` (and `ashore k8s --help`). It documents every workflow, domain rule, and caveat (`ashore mount` for `-v`, `imagePullPolicy` for local images), and `ashore doctor` / `ashore status --json` / `ashore k8s status --json` give structured readiness checks.

### Built-in Kubernetes (`k3s`)

Ashore includes an optional single-node `rancher/k3s` cluster that runs in its own `gvx` sandbox (zero overhead when unused):

```sh
# Start k3s and automatically configure the "ashore" kubectl context
ashore k8s start
kubectl get nodes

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
| `engine.pid`, `engine.log` | Detached Docker engine PID and rotated log (`.1` backup at 10 MiB) |
| `k8s.pid`, `k8s.log`, `k3s.yaml` | Detached `k3s` PID, rotated log, and cluster kubeconfig |
| `menu.pid`, `menu.log` | Detached menu bar PID and rotated log |
| `volumes/` | Persistent ext4 images for `/var/lib/docker` and `/var/lib/rancher` |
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
| `ashore k8s <start\|stop\|restart\|status\|logs\|load\|use\|kubeconfig\|net\|reset>` | Manage the built-in single-node `k3s` Kubernetes cluster and `*.ashore.local` L4 networking. |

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
