# Ashore

Docker on Mac, without a Linux virtual machine.

Ashore starts one [gvx](https://github.com/gfire-sigs/gvx) sandbox whose first process is `dockerd`. The Docker CLI talks to a Unix socket on the host. Images and containers stay in an ext4 volume across restarts.

This is a prototype for macOS (Apple Silicon, macOS 26+). `ashore start` launches `dockerd`, configures the `ashore` Docker context, and shows a menu bar icon with CPU, memory, and network panels. `ashore stop` shuts down both `dockerd` and the menu bar.

## Install

Apple Silicon, macOS 26 or newer, and the Docker CLI.

```sh
curl -fsSL https://raw.githubusercontent.com/iwanhae/ashore/main/scripts/install.sh | sh
```

The script downloads the release, signs it on this Mac, installs `ashore` on `PATH`, and runs `ashore start`. The first start pulls `docker:dind` and can take several minutes. An admin password is requested when `/usr/local/bin` is not writable.

```sh
docker run --rm alpine echo ok
```

## Build

Go 1.27.4 or newer. The build downloads gvx as the module `z.gfire.dev/gvx`.

```sh
./scripts/build-darwin.sh
```

On macOS the script ad-hoc signs the binary with `com.apple.security.hypervisor`. An unsigned binary cannot open a guest.

## Usage

```sh
ashore start
docker run --rm alpine echo ok
ashore stop
```

`start` waits until `dockerd` answers `/_ping`, creates/selects the `ashore` Docker context, and shows the menu bar icon (pass `--no-menu` to run headless, or `-v` to stream startup logs). `stop` shuts down both the engine and the menu bar.

### Host directory mounts

`docker run -v` paths are paths inside the sandbox. Expose a host directory with `ashore mount`:

```sh
ashore mount add . --restart
ashore mount ls
ashore mount rm . --restart
```

### Configuration

State lives in `~/.ashore`:

| Path | Contents |
| :--- | :--- |
| `docker.sock` | Docker Engine API |
| `config.json` | Engine and mount settings |
| `engine.pid`, `engine.log` | Engine process |
| `menu.pid`, `menu.log` | Menu bar process |
| `volumes/` | ext4 image for `/var/lib/docker` |
| `cache/` | OCI layers for the engine image |

Inspect or change settings via `ashore config`:

```sh
ashore config
ashore config set memory 4g --restart
ashore config set menu false --restart
ashore config edit
```

Published container ports bind on `127.0.0.1`.

## Commands

```text
Lifecycle:
  ashore start [--no-menu] [--no-context] [-v]
  ashore stop [--force] [--keep-menu]
  ashore restart [--no-menu] [--no-context] [-v]
  ashore status [--json]

Configuration:
  ashore mount [ls | add <host>[:<guest>] | rm <path>]
  ashore config [show | set <key> <val> | edit | path]
  ashore use

Diagnostics:
  ashore logs [-f] [-n 100] [--all] [--menu]
  ashore doctor
  ashore reset [--cache] [--all] [-y]
  ashore version
```
