<div align="center">

# Ashore

**Fast, ultra-lightweight Docker & Kubernetes for Mac — free and open source.**

[![Release](https://img.shields.io/github/v/release/iwanhae/ashore?style=flat-square)](https://github.com/iwanhae/ashore/releases/latest)
[![CI](https://img.shields.io/github/actions/workflow/status/iwanhae/ashore/ci.yml?branch=main&label=CI&style=flat-square)](https://github.com/iwanhae/ashore/actions/workflows/ci.yml)
[![Platform](https://img.shields.io/badge/macOS-26%2B%20%7C%20Apple%20Silicon-000000?style=flat-square&logo=apple)](#quick-start)
[![License](https://img.shields.io/github/license/iwanhae/ashore?style=flat-square)](LICENSE)

[Quick Start](#quick-start) · [Why Ashore](#why-ashore) · [Benchmarks](#benchmarks) · [Kubernetes](#built-in-kubernetes) · [Menu Bar](#native-menu-bar) · [Docs](#documentation)

<br />

<img src="assets/demo.webp" alt="Ashore running Docker containers alongside the native macOS menu bar monitor" width="880" />

</div>

---

Run `docker`, `docker compose`, and a local Kubernetes cluster on Apple Silicon without a heavy desktop app or full Linux VM. Ashore installs in **49 MB**, starts in **0.75 seconds**, and idles at **372 MB** of memory — leaving your Mac cool, quiet, and fast.

## Why Ashore?

- **🪶 Featherweight & instant** — 49 MB on disk, sub-second cold start, ~370 MB idle RAM, and a single background process.
- **🔌 Works with your existing tools** — Automatically configures your `docker` and `kubectl` contexts so `docker`, `docker compose`, and `kubectl` work out of the box. Published ports bind to `127.0.0.1` automatically.
- **🧭 Native macOS menu bar** — Built with native Cocoa (not Electron) with live CPU/memory/network sparklines, clickable ports & URLs, and right-click `Logs`, `Shell`, and `Restart`.
- **☸️ Built-in local Kubernetes** — Spin up a single-node `k3s` cluster in ~5 seconds, load local Docker images with no registry push, and reach any Service directly at `*.ashore.local`.
- **🤖 Friendly to daily workflows & AI coding agents** — Login autostart, sleep/wake handling, one-command upgrades, and structured `--json` status checks for tight local build-deploy-test loops.
- **🔓 Free & open source** — Apache 2.0 licensed, single binary, with everything stored cleanly under `~/.ashore`.

## Quick Start

**Requirements:** Apple Silicon Mac (`arm64`), **macOS 26+**, and the Docker CLI (`brew install docker`).

### Install

```sh
curl -fsSL https://raw.githubusercontent.com/iwanhae/ashore/main/scripts/install.sh | sh
```

The installer downloads, verifies, signs, and starts Ashore automatically. The first launch pulls the runtime image and may take a few minutes; every start after that takes less than a second.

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

### Try It

```sh
docker run --rm alpine echo "hello from ashore"
ashore status
ashore stop
```

> [!TIP]
> **Mounting local folders with `docker run -v`:** Expose your project folder to Ashore once so bind mounts work seamlessly:
> ```sh
> ashore mount add . --restart
> ```
> See [Configuration & Mounts](docs/configuration.md#host-directory-mounts) for custom path mappings.

### Upgrade

```sh
ashore upgrade --restart
```

## Benchmarks

Measured on a MacBook Air (Apple M2, 24 GB, macOS 26.5.2). One engine at a time, default settings, no running containers.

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

Ashore is the smallest and fastest to start, with the lowest idle memory footprint. Once containers are running, OrbStack, Docker Desktop, and Colima are slightly faster on `docker run`, Compose, and bind-mount `find`.

Full methodology, raw numbers, and Kubernetes notes: [BENCHMARKS.md](BENCHMARKS.md).

## Built-in Kubernetes

Ashore ships with an optional single-node `k3s` cluster (zero overhead when off). Build locally, stream images straight into Kubernetes without a registry, and hit Services directly over `*.ashore.local` — no `kubectl port-forward` juggling required:

```sh
# 1. Start Docker and Kubernetes together
ashore start --k8s

# 2. Enable *.ashore.local networking once (prompts for sudo once)
ashore k8s net enable

# 3. Build locally and load straight into Kubernetes
docker build -t myapp:dev .
ashore k8s load myapp:dev

# 4. Deploy and connect directly to your Services
kubectl apply -f k8s/
curl -fsS http://myapp.ashore.local/healthz          # default namespace, port 80
curl -fsS http://api.staging.ashore.local:8080/ping  # any namespace & port (>=1024)
psql -h pg.staging.ashore.local -p 5432              # raw TCP works too (Postgres, Redis, gRPC)
```

> [!TIP]
> **Using Ashore with AI coding agents:** Point your agent at `ashore --help` (and `ashore k8s --help`). It documents every workflow and caveat, and `ashore status --json`, `ashore k8s status --json`, and `ashore doctor` provide machine-readable readiness checks.

## Native Menu Bar

`ashore start` launches a lightweight native macOS menu bar monitor (run headless with `--no-menu` or `ashore config set menu false`):

- **Left-click** — Switch between **Docker** and **K8s** tabs, watch live CPU/memory/network sparklines, click port badges or `*.ashore.local` services to open them in your browser (**Option-click** to copy), and right-click any container or pod for **Logs**, **Shell**, **Restart**, or **Stop / Delete**.
- **Right-click** — **Start / Stop / Restart** Docker or Kubernetes, switch your Docker or `kubectl` context to `ashore`, open logs or config, copy `DOCKER_HOST` / `KUBECONFIG`, or **Quit Ashore**.

## Everyday Commands

```sh
ashore autostart enable                 # start automatically at macOS login
ashore config set memory 4g --restart   # adjust memory limit (default: auto)
ashore k8s start / stop / reset         # manage Kubernetes independently
ashore doctor                           # check prerequisites and engine health
ashore logs -f                          # follow live engine logs
```

## Documentation

- **[CLI Reference & Troubleshooting](docs/cli.md)** — Every command, flag, and diagnostic tool
- **[Configuration, Mounts & Completions](docs/configuration.md)** — Config keys, host mounts, autostart, and `zsh`/`bash`/`fish` completions
- **[Architecture & Building from Source](docs/architecture.md)** — How Ashore works under the hood, `~/.ashore` layout, and local build steps
- **[Benchmarks](BENCHMARKS.md)** — Full benchmark methodology and raw measurements

## License

[Apache License 2.0](LICENSE)
