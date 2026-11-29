# eks-webhook-gateway

[![ci](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/ci.yml)
[![security](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/security.yml/badge.svg?branch=main)](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/security.yml)
[![publish](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/publish.yml/badge.svg)](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/publish.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/aRKosis/eks-webhook-gateway/badge)](https://scorecard.dev/viewer/?uri=github.com/aRKosis/eks-webhook-gateway)
[![golangci-lint](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/golangci-lint.yml/badge.svg?branch=main)](https://github.com/aRKosis/eks-webhook-gateway/actions/workflows/golangci-lint.yml)
[![Release](https://img.shields.io/github/v/release/aRKosis/eks-webhook-gateway?include_prereleases&sort=semver)](https://github.com/aRKosis/eks-webhook-gateway/releases)
[![License](https://img.shields.io/github/license/aRKosis/eks-webhook-gateway)](LICENSE)

Make a **Cilium overlay (tunnel-mode) pod network reachable from the EKS control plane**, so
admission webhooks (AWS Load Balancer Controller, cert-manager, Kyverno/OPA, ...) work on EC2 and
EKS Hybrid Nodes without BGP, static routes, `hostNetwork`, or per-webhook changes.

> Based on the design by **Jean-Francois Nadeau**:
> [*EKS: Cilium as the only CNI driver with simplified hybrid nodes and admission webhooks routing*](https://itnext.io/eks-cilium-as-the-only-cni-driver-with-simplified-hybrid-nodes-and-admission-webhooks-routing-1f351d11f9dd)
> (ITNEXT, 2025). See [CREDITS.md](CREDITS.md).

**Status: alpha.** Traffic flows end to end in the local dev cluster ([dev/README.md](dev/README.md)); nothing has run on AWS yet. See [docs/roadmap.md](docs/roadmap.md).

## How it works (short version)

1. A route in the VPC sends the pod CIDR to a **Gateway Load Balancer endpoint**.
2. The GWLB forwards GENEVE-encapsulated packets (UDP 6081) to a **gateway pod** registered as a
   target by its node IP (the pod runs on the host network).
3. Inside the gateway pod, [gwlbtun](https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler)
   decapsulates the packets onto `gwi-*` TUN devices. `eks-webhook-gateway` (Go) masquerades them into
   the Cilium overlay, and uses policy routing to send replies back out `gwo-*` to the GWLB.

Full packet walk: [docs/architecture.md](docs/architecture.md).

## What this repo aims to add to the original lab setup

| Original (blog) | Here |
|---|---|
| bash `tunnel-helper.sh` + `iptables`/`ip` | Go `hook` command using netlink + nftables |
| `aws-cli` init container, register only | a [`TargetGroupBinding`](docs/targetgroupbinding.md) keeps the target group in step |
| `privileged: true` | still privileged for now; see the roadmap |
| hand-built image | reproducible multi-stage image, gwlbtun pinned by tag and commit |

## Layout

```
cmd/eks-webhook-gateway/   CLI: ingress | hook | egress | version
internal/config/           environment -> validated Config
internal/hookargs/         gwlbtun hook arguments
internal/dataplane/        NAT and return routing
internal/ingress/          runs gwlbtun
charts/eks-webhook-gateway Helm chart
test/webhook/              admission webhook used by the dev cluster
dev/                       local EKS-like cluster
docs/                      architecture, roadmap, TargetGroupBinding guide
```

## Development

```sh
make all          # format check, vet, unit tests, build
make lint         # golangci-lint, actionlint, shellcheck
make vuln         # govulncheck
make image        # gwlbtun + this binary in one image
make dev-up       # local EKS-like cluster (dev/README.md)
make dev-verify
make chart-test   # lint and test the Helm chart
```

Releases are published to GitHub and `ghcr.io`; see [docs/releasing.md](docs/releasing.md).

Contributors and coding agents: read [CLAUDE.md](CLAUDE.md) first.

## License

[Apache 2.0](LICENSE). The image also ships gwlbtun (MIT-0) with its license files.
