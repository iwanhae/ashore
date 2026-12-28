# Architecture & Building from Source

## How It Works

Ashore runs `dockerd` and an optional single-node `k3s` Kubernetes cluster inside [gvx](https://github.com/gfire-sigs/gvx) sandboxes on macOS (Apple Silicon, macOS 26+). It exposes the standard Docker Engine API over a host Unix socket, configures the `ashore` Docker and `kubectl` contexts automatically, routes Kubernetes Services directly at L4 via `*.ashore.local`, and ships a native macOS menu bar monitor — all in one Go binary with a single non-stdlib dependency (`z.gfire.dev/gvx`).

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
- `ashore k8s start` boots an unmodified `rancher/k3s` node in its own `gvx` sandbox (zero overhead when unused) and activates the `ashore` `kubectl` context.
- `ashore stop` cleanly shuts down `dockerd`, `k3s` (if running), and the menu bar.

## State Directory Layout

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

## Building from Source

Requires **Go 1.27.4+**, **Xcode Command Line Tools** (for cgo/Cocoa & `codesign`), and Apple Silicon macOS.

```sh
git clone https://github.com/iwanhae/ashore.git
cd ashore
make build
```

> [!IMPORTANT]
> Always build with `make build` (or `./scripts/build-darwin.sh`) rather than plain `go build`. The script ad-hoc signs the binary with [entitlements.plist](../entitlements.plist) (`com.apple.security.hypervisor`); an unsigned binary cannot boot the sandbox.

Run verification checks locally:

```sh
go vet ./... && go test -race ./...
```
