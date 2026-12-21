# Benchmarks

These numbers were measured on one machine so the comparison stays local and repeatable.

## Machine

| | |
| :--- | :--- |
| Host | MacBook Air, Apple M2, 8 cores, 24 GB |
| OS | macOS 26.5.2 |
| Date | 2026-12-21 |
| Docker CLI | 29.8.2 (OrbStack client) |

## Versions

| Runtime | Version | Notes |
| :--- | :--- | :--- |
| Ashore | 2.1.1 | `ashore start --no-menu --no-context` |
| OrbStack | 2.2.5 | `orb start` |
| Docker Desktop | 4.103.0 | default VM: 8 CPUs, 8192 MiB |
| Colima | 0.10.3 + Lima 2.3.1 | `colima start --vm-type vz`, default 2 CPUs / 2 GB |

## Method

- Only one engine ran at a time.
- Each product used its own defaults.
- Cold start: stop the engine fully, then time the normal start command until `docker info` succeeds. Median of 3 runs.
- Idle: no running containers, 60 s settle, then 20 s of host process samples. Memory is summed RSS of the engine's host processes.
- Warm run: `docker run --rm alpine:3.22 true` after the image is present. Median of 5.
- Compose: `nginx:alpine`, `redis:alpine`, and `postgres:17-alpine` with health checks, `docker compose up -d --wait`.
- Bind mount: `find` over 2,000 small files on a host directory. Ashore used `ashore mount add`.
- Kubernetes: time from start until `kubectl get nodes` reports `Ready`.
- Image pull time is omitted. Network variance dominates that measurement.

## Docker engine

| Measurement | Ashore | OrbStack | Docker Desktop | Colima |
| :--- | ---: | ---: | ---: | ---: |
| App / install size | 49 MB | 702 MB | 2.1 GB | 123 MB + VM disk |
| Cold start 1 / 2 / 3 | 0.750 / 0.734 / 0.849 s | 1.585 / 1.062 / 1.095 s | 3.197 / 3.170 / 3.194 s | 31.582 / 9.242 / 9.518 s |
| Cold start median | **0.75 s** | 1.10 s | 3.19 s | 9.52 s |
| Idle RSS | **372 MB** | 948 MB | 1,242 MB | 1,621 MB |
| Idle CPU | 1.45% | 0.0% | 0.1% | 0.65% |
| Idle host processes | **1** | 2 | 13 | 4 |
| Warm `docker run` median | 0.322 s | 0.218 s | 0.172 s | **0.146 s** |
| Compose up | 3.127 s | 3.285 s | 2.698 s | **2.457 s** |
| Bind-mount `find` | 0.364 s | 0.213 s | 0.349 s | **0.164 s** |

Colima's first cold start includes creating the VM. Later starts were about 9.5 s.

## Kubernetes

| Measurement | Ashore k3s | OrbStack k8s | Colima k3s |
| :--- | ---: | ---: | ---: |
| Start to node Ready | **4.9 s** | 5.3 s | 118 s |
| Idle RSS after 45 s | 2.16 GB | 2.44 GB | 3.97 GB |

Docker Desktop Kubernetes was not measured. Enabling it needs the Desktop UI/settings flow, which this run did not complete.

On this machine, Ashore's k3s sandbox stayed busy after start: host CPU remained around 40-50%, and the `kube-system` pods restarted. Treat the Ashore Kubernetes idle row as a start-plus-settle sample.

## Caveats

- Host RSS is not the same as a VM's configured memory size. Docker Desktop was configured for 8 GB; Colima for 2 GB.
- Ashore's `~/.ashore` directory still holds unrelated local images, so data-directory size is not used as an install-size comparison.
- Docker Desktop ran from a copied `Docker.app`. Gatekeeper launched that copy through App Translocation.
- These are single-machine numbers. Re-run on the target Mac before treating any row as universal.
