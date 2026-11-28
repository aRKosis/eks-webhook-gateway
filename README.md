# eks-webhook-gateway

Make a **Cilium overlay (tunnel-mode) pod network reachable from the EKS control plane**, so
admission webhooks (AWS Load Balancer Controller, cert-manager, Kyverno/OPA, ...) work on EC2 and
EKS Hybrid Nodes without BGP, static routes, `hostNetwork`, or per-webhook changes.

> Based on the design by **Jean-Francois Nadeau**:
> [*EKS: Cilium as the only CNI driver with simplified hybrid nodes and admission webhooks routing*](https://itnext.io/eks-cilium-as-the-only-cni-driver-with-simplified-hybrid-nodes-and-admission-webhooks-routing-1f351d11f9dd)
> (ITNEXT, 2025). See [CREDITS.md](CREDITS.md).

**Status: pre-alpha.** Traffic flows end to end in the local dev cluster ([dev/README.md](dev/README.md)); nothing has run on AWS yet. See [docs/roadmap.md](docs/roadmap.md).

## How it works (short version)

1. A route in the VPC sends the pod CIDR to a **Gateway Load Balancer endpoint**.
2. The GWLB forwards GENEVE-encapsulated packets (UDP 6081) to a **gateway pod** registered as a
   target by its node IP (the pod uses a hostPort).
3. Inside the gateway pod, [gwlbtun](https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler)
   decapsulates the packets onto `gwi-*` TUN devices. `eks-webhook-gateway` (Go) masquerades them into
   the Cilium overlay, and uses policy routing to send replies back out `gwo-*` to the GWLB.

Full packet walk: [docs/architecture.md](docs/architecture.md).

## What this repo aims to add to the original lab setup

| Original (blog) | Here |
|---|---|
| bash `tunnel-helper.sh` + `iptables`/`ip` | Go `hook` command using netlink + nftables |
| `aws-cli` init container, register only | register, deregister on shutdown, clean up stale targets |
| `privileged: true` | `NET_ADMIN` only |
| hand-built image | reproducible multi-stage image, gwlbtun pinned by tag and commit |
| — | optional AWS Load Balancer Controller `TargetGroupBinding` mode |

## Layout

```
cmd/eks-webhook-gateway/   CLI: ingress | hook | egress | version
internal/config/           environment -> validated Config
internal/hookargs/         gwlbtun hook arguments
internal/dataplane/        NAT and return routing
internal/ingress/          runs gwlbtun
internal/targets/          GWLB target registration (interface only)
test/webhook/              admission webhook used by the dev cluster
dev/                       local EKS-like cluster
docs/                      architecture and roadmap
```

## Development

```sh
make all          # format check, vet, unit tests, build
make image        # gwlbtun + this binary in one image
make dev-up       # local EKS-like cluster (dev/README.md)
make dev-verify
```

Contributors and coding agents: read [CLAUDE.md](CLAUDE.md) first.

## License

[Apache 2.0](LICENSE). The image also ships gwlbtun (MIT-0) with its license files.
