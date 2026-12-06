# Ashore

Docker on Mac, without a Linux virtual machine.

Ashore starts one [gvx](https://github.com/gfire-sigs/gvx) sandbox whose first process is `dockerd`. The Docker CLI talks to a Unix socket on the host. Images and containers stay in an ext4 volume across restarts.

This is a prototype. macOS is the first platform. `ashore menu` puts an icon in the menu bar; the panel behind it shows CPU, memory, and network. Quit Menu closes that item and leaves dockerd running.

## Build

Go 1.27.4 or newer, and a sibling checkout of gvx at `../gvx` (see the `replace` line in `go.mod`).

```sh
./scripts/build-darwin.sh
```

On macOS the script ad-hoc signs the binary with `com.apple.security.hypervisor`. An unsigned binary cannot open a guest.

## Run

```sh
./ashore start
docker context create ashore --docker "host=unix://$HOME/.ashore/docker.sock"
docker context use ashore
docker run --rm alpine echo ok
./ashore stop
```

`start` returns when `dockerd` answers `/_ping`. The first start pulls `docker:dind` and can take several minutes. The engine keeps running after `start` exits. `stop` sends it SIGTERM.

State lives in `~/.ashore`:

| Path | Contents |
| :--- | :--- |
| `docker.sock` | Docker Engine API |
| `config.json` | Written on first start |
| `engine.pid`, `engine.log` | Engine process |
| `menu.pid`, `menu.log` | Menu bar process |
| `volumes/` | ext4 image for `/var/lib/docker` |
| `cache/` | OCI layers for the engine image |

`docker run -v` paths are paths inside the sandbox. To use a host directory at the same path, add it to `config.json` and restart:

```json
{
  "mounts": [
    {"host": "/Users/me/src", "guest": "/Users/me/src"}
  ]
}
```

Published container ports bind on `127.0.0.1`.

## Commands

```text
ashore start
ashore stop
ashore status
ashore menu
ashore logs [-f]
```

`ashore engine` is the child that runs dockerd. `ashore menu` is a separate child that draws the status item. `start` launches both, detached. `stop` stops dockerd and leaves the menu running.
