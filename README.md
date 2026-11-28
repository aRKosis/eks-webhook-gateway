# eks-webhook-gateway

Make a **Cilium overlay (tunnel-mode) pod network reachable from the EKS control plane**, so
admission webhooks (AWS Load Balancer Controller, cert-manager, Kyverno/OPA, ...) work on EC2 and
EKS Hybrid Nodes without BGP, static routes, `hostNetwork`, or per-webhook changes.

> Based on the design by **Jean-Francois Nadeau**:
> [*EKS: Cilium as the only CNI driver with simplified hybrid nodes and admission webhooks routing*](https://itnext.io/eks-cilium-as-the-only-cni-driver-with-simplified-hybrid-nodes-and-admission-webhooks-routing-1f351d11f9dd)
> (ITNEXT, 2025). See [CREDITS.md](CREDITS.md).

**Status: pre-alpha scaffolding.** Nothing here routes packets yet. See [docs/roadmap.md](docs/roadmap.md).

## How it works (short version)

1. A route in the VPC sends the pod CIDR to a **Gateway Load Balancer endpoint**.
2. The GWLB forwards GENEVE-encapsulated packets (UDP 6081) to a **gateway pod** registered as a
   target by its node IP (the pod uses a hostPort).
3. Inside the gateway pod, [gwlbtun](https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler)
   decapsulates the packets onto `gwi-*` TUN devices. `eks-webhook-gateway` (Go) masquerades them into
   the Cilium overlay, and uses policy routing to send replies back out `gwo-*` to the GWLB.

Full packet walk: [docs/architecture.md](docs/architecture.md).

## What this repo adds to the original lab setup

| Original (blog) | Here |
|---|---|
| bash `tunnel-helper.sh` + `iptables`/`ip` | Go `hook` subcommand using netlink + nftables, idempotent, unit and netns tested |
| `aws-cli` init container, register only | `run` supervisor: register, deregister on shutdown, GC stale targets |
| `privileged: true` | goal: `NET_ADMIN` only (see roadmap M10) |
| hand-built image | reproducible multi-stage image, gwlbtun pinned by tag and commit |
| — | optional AWS Load Balancer Controller `TargetGroupBinding` mode (spike, M8) |

## Layout

```
cmd/eks-webhook-gateway/   CLI: run | hook | version
internal/config/           env -> validated Config            (implemented, tested)
internal/hookargs/         gwlbtun hook argv parsing          (implemented, tested)
internal/dataplane/        Plan (pure) + Applier (nft/netlink) (M2, M3)
internal/supervisor/       runs gwlbtun, target lifecycle     (M6)
internal/targets/          ELBv2 register/deregister/GC       (M6, M7)
test/e2e/                  local netns + fake GWLB harness    (M5)
docs/                      architecture, roadmap, ADRs
```

## Development

```sh
make test              # unit tests (no root, no AWS)
make test-integration  # netns tests, needs sudo
make image             # builds gwlbtun + this binary into one image
```

Contributors and coding agents: read [CLAUDE.md](CLAUDE.md) first.

## License

TBD. gwlbtun is MIT-0 (Amazon). Its license is shipped in the image.
