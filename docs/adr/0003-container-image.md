# ADR-0003: Container image, with gwlbtun built from a pinned source commit

Status: Accepted (2026-11-27)

## Context

The image must contain gwlbtun and `eks-webhook-gateway`. Facts from gwlbtun v3.3:
- It runs hooks via `posix_spawn("/bin/sh", ...)` (HookScripts.cpp), so **the runtime needs `/bin/sh`**.
- It is a dynamically linked C++17 binary (glibc and libstdc++). Boost, libyaml and nlohmann/json are
  vendored, so the build needs only `cmake`, `make` and `g++`. (The blog's Dockerfile downloaded Boost.
  That is no longer needed.)
- Upstream publishes prebuilt `gwlbtun-linux-{x86_64,aarch64}` built on AL2023, and a Dockerfile that
  copies a prebuilt binary rather than compiling.

## Decision

- Multi-stage build: compile gwlbtun from a **tag plus verified commit** (`GWLBTUN_REF`, `GWLBTUN_COMMIT`).
  Compile Go statically (`CGO_ENABLED=0`).
- Runtime base: `debian:<release>-slim` plus `libstdc++6`. This gives a shell and a matching glibc
  because it is the same distro as the build stage. `distroless/static` is ruled out by `/bin/sh`.
- A `debug` target adds `iproute2`, `nftables`, `tcpdump`, `curl`. It is never the default.
- Ship gwlbtun's LICENSE, NOTICE and vendored licenses in `/usr/share/doc/gwlbtun/`, and our CREDITS.md.

## Consequences

- Building from source enables multi-arch via `docker buildx` without trusting release binaries.
- Bumping gwlbtun means changing two ARGs. The build fails if the tag moves.
- Revisit (M10): static-link gwlbtun and use a busybox-style minimal base.
