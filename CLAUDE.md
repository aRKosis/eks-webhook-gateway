# Agent & contributor guide

Read this first, then `docs/architecture.md` and `docs/roadmap.md`.

## What this is

A Go reimplementation of Jean-Francois Nadeau's GWLB + gwlbtun approach for making a Cilium
overlay pod network reachable from the EKS control plane (admission webhooks). One container
image ships two binaries: `gwlbtun` (AWS, C++, unmodified) and `eks-webhook-gateway` (this repo).

## How to pick up work

1. Open `docs/roadmap.md`. Take the **lowest-numbered milestone that is not done** unless told otherwise.
   Each milestone card lists: goal, tests to write first, acceptance criteria, and open questions.
2. If a milestone needs a design decision not already in `docs/adr/`, write a short ADR
   (`docs/adr/NNNN-title.md`, status "Proposed") and **stop for human review** before implementing.
3. When done: tick the milestone's checkboxes in the roadmap, and note anything you learned
   under "Findings" in that card.

## Test-driven development: non-negotiable

- Write or un-skip the failing test **first**, run it, and watch it fail for the right reason. Then implement.
- Spec tests that encode intended behaviour (e.g. `internal/dataplane/plan_test.go`) must not be
  weakened to make code pass. Changing them needs an ADR.
- Test tiers (keep them separate):
  - **unit** (`go test ./...`): pure logic, fakes for every side effect. No root, network, AWS, or
    sleeps. Must run in under 10s total.
  - **integration** (`//go:build integration`, `make test-integration`): real netlink/nftables
    inside a **throwaway network namespace** created by the test (`runtime.LockOSThread` +
    `netns.New`). Skip with a clear message if not root. Never touch the host namespace.
  - **e2e** (`//go:build e2e`, `test/e2e/`): real gwlbtun + fake GWLB sender across namespaces.
  - **local cluster** (`dev/`, see `dev/README.md`): kind + Cilium overlay that reproduces the EKS
    control-plane-cannot-reach-pods condition. `dev/verify.sh` is the acceptance test for the whole
    system (`EXPECT_PODNET=reachable` once the gateway works). Don't change what it expects to make
    something pass.
- Side effects go behind small interfaces defined by the consumer (`dataplane.Applier`,
  `targets.ELBv2API`, process runner). Fakes are hand-written in `_test.go` files. No mocking frameworks.
- Prefer table-driven tests. Use `t.Helper()`, `t.Cleanup()` and `t.Context()`.

## Conventions

- Go version is whatever `go.mod` says. Stdlib first. Each new dependency needs a reason in the PR
  or commit message. Expected dependencies:
  - `github.com/vishvananda/netlink`, `github.com/vishvananda/netns` (rules, routes, link sysctls)
  - `github.com/google/nftables` (NAT; **no** shelling out to `iptables`/`nft`/`ip`)
  - `github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2` (targets)
  - `sigs.k8s.io/controller-runtime` only if/when M7/M8 need a K8s client
- Logging: `log/slog`, JSON handler, to stderr. gwlbtun only logs non-zero hook exits, so the
  `hook` command must log every action and failure itself.
- Configuration: env vars only (`internal/config`, prefix `EWG_`). Add new vars there with tests
  and document them in `docs/architecture.md`.
- Errors: wrap with `%w` and context. No panics outside `main`.
- IPv4 only until the IPv6 milestone. Reject IPv6 config explicitly (already done in config).
- Everything the `hook` does must be **idempotent** (gwlbtun can re-run CREATE after a restart).

## Credits & licensing rules

- Credit Jean-Francois Nadeau as the originator wherever the design is described (README, docs, image).
- Do **not** copy text, diagrams or scripts verbatim from the article (it is All Rights Reserved).
  Link to it and describe behaviour in your own words.
- Code ported from gwlbtun (MIT-0) keeps a header naming the source file and "Copyright Amazon.com, Inc.
  or its affiliates. SPDX-License-Identifier: MIT-0".

## Commands

```sh
make fmt vet test          # before every commit
make test-integration      # if you touched internal/dataplane apply code
make image                 # if you touched Dockerfile or the binary's runtime deps
```

## Constraints to remember

- The gateway must **not depend on any admission webhook** to start (that is the problem it solves).
  Example: it cannot require an AWS Load Balancer Controller `TargetGroupBinding` to exist first.
- GWLB always uses GENEVE on UDP 6081, and its health check port is set on the target group.
  Cilium must use VXLAN, not GENEVE, or it collides with UDP 6081 on the node.
- gwlbtun runs hooks via `/bin/sh -c "<cmd> \"$@\"" sh MODE gwi-X gwo-X ENDPOINT_ID`. The runtime image
  needs `/bin/sh`.
- Gateway pods run on EC2 nodes only (not on `eks.amazonaws.com/compute-type=hybrid`).
