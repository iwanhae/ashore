# AGENTS.md

Prototype: runs `dockerd` inside one gvx sandbox on macOS (Apple Silicon, macOS 26+). Single Go module, single binary.

## Build and verify

- Build with `make build` (or `./scripts/build-darwin.sh`), never plain `go build`: on macOS the script ad-hoc codesigns with `entitlements.plist` (`com.apple.security.hypervisor`); an unsigned binary cannot open the guest.
- CI runs on `main` pushes and pull requests (`ci.yml`: `go vet ./...`, `go test -race ./...`, and `./scripts/build-darwin.sh`) and on release tags (`release.yml`: verify, build, and publish). Verify locally with `go vet ./... && go test -race ./...` (fast unit tests, no services needed).
- Single test: `go test ./internal/series -run TestRing`.

## Architecture

- One entrypoint: `cmd/ashore/main.go`. User subcommands (`start`, `stop`, `restart`, `status`, `mount`, `config`, `use`, `logs`, `doctor`, `reset`, `version`) and hidden internal subcommands (`__engine`, `__menu`, `__menu-preview`) dispatch in `run()`.
- `internal/menu` is cgo (Cocoa). Its `init` pins the goroutine to the AppKit thread; `main` unlocks it for every subcommand except `__menu` and `__menu-preview` — keep that pattern when adding subcommands.
- `internal/engine` wraps `z.gfire.dev/gvx` (the only non-stdlib dep, fetched as a module) to run the `docker:dind` image as the first guest process; the Docker socket is forwarded to `~/.ashore/docker.sock`.
- `internal/supervisor` launches `__engine` and `__menu` as detached children, and manages lifecycle, status, logs, doctor, and reset; PIDs/logs/state live under `~/.ashore`.
- `internal/dockerctx` manages the `ashore` Docker CLI context.
- `docker run -v` paths are guest paths unless added via `ashore mount add` (stored in `mounts` in `~/.ashore/config.json`).

## Release

- `make release` tags main and watches GitHub Actions publish the release. Requires: on `main`, clean tree, up to date with origin, `gh` CLI logged in.
- Tag is `vX.Y.Z`, patch auto-incremented; pass `VERSION=vX.Y.Z` to override. CI publishes darwin/arm64 only.

## Conventions

- Commit subjects: short imperative ("Add …", "Make …"), no conventional-commit prefixes.
