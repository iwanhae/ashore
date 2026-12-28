# CLI Reference

Run `ashore <command> --help` for full flag details. Flags may appear before or after positional arguments.

## Lifecycle

| Command | Description |
| :--- | :--- |
| `ashore start [--no-menu] [--no-context] [--k8s] [-v]` | Start the engine, activate the `ashore` Docker context, and launch the menu bar (`--k8s` also starts Kubernetes). |
| `ashore stop [--force] [--keep-menu]` | Stop the engine, Kubernetes (if running), and close the menu bar. |
| `ashore restart [--no-menu] [--no-context] [--k8s] [-v]` | Restart the engine cleanly. |
| `ashore status [--json]` | Show engine, Docker API, active context, mount, and Kubernetes status. |
| `ashore k8s <start\|stop\|restart\|status\|logs\|load\|use\|kubeconfig\|net\|reset>` | Manage the built-in single-node `k3s` Kubernetes cluster and `*.ashore.local` L4 networking. |

## Configuration

| Command | Description |
| :--- | :--- |
| `ashore mount [ls \| add <host>[:<guest>] \| rm <path>]` | Manage host directories exposed inside the sandbox (`--restart` supported). |
| `ashore config [show \| set <key> <val> \| edit \| path]` | View, update, or edit `~/.ashore/config.json`. |
| `ashore use` | Switch the active Docker CLI context to `ashore`. |
| `ashore autostart [status \| enable \| disable]` | Manage automatic startup at macOS login via LaunchAgent. |
| `ashore completion <zsh\|bash\|fish>` | Print shell completion script to stdout. |

## Diagnostics & Maintenance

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
ashore logs --k8s -f   # stream live Kubernetes logs
ashore logs --menu     # inspect menu bar logs
ashore reset --all     # clean slate (removes volumes, cache, config, and context)
```
