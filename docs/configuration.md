# Configuration

Inspect or update settings with `ashore config`:

```sh
ashore config                           # show effective configuration
ashore config set memory 4g --restart   # set guest memory limit (e.g. auto, 2048m, 4g)
ashore config set menu false --restart  # run headless by default
ashore config set k8s true              # auto-start Kubernetes with `ashore start`
ashore config edit                      # open config.json in $VISUAL / $EDITOR with validation
```

## Configuration Keys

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

## Host Directory Mounts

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

## Start Automatically at Login

Install a user LaunchAgent (`~/Library/LaunchAgents`) so Ashore starts when you log in to macOS:

```sh
ashore autostart enable
ashore autostart status
ashore autostart disable
```

## Shell Completions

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
