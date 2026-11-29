# Architecture

The design is Jean-Francois Nadeau's; see [CREDITS.md](../CREDITS.md). This page describes it
in this project's terms.

## The problem

When EKS runs a CNI other than the Amazon VPC CNI in overlay mode, pod IPs come from a range
the VPC doesn't know about. The EKS
control plane lives in the VPC, so it can't reach a webhook at its pod IP. Every admission
webhook on the pod network times out.

## The fix

Send pod-bound traffic from the VPC to a Gateway Load Balancer (GWLB), and let a gateway pod
carry it into the overlay.

```mermaid
flowchart LR
    CP[EKS control plane] -->|route: pod CIDR| EP[GWLB endpoint]
    EP --> GWLB[Gateway Load Balancer]
    GWLB -->|GENEVE, UDP 6081| GW[gateway pod]
    GW -->|CNI overlay| WH[webhook pod]
```

1. A VPC route sends the pod CIDR to a GWLB endpoint.
2. The GWLB wraps each packet in GENEVE and sends it to a gateway pod, addressed by its node's IP.
3. In the gateway pod, gwlbtun unwraps the packet onto a `gwi-*` interface.
4. The gateway NATs the packet to its node's overlay address and forwards it into the overlay.
5. The webhook replies to the gateway's node. The gateway undoes the NAT and routes the reply out
   the matching `gwo-*` interface, where gwlbtun wraps it and returns it to the GWLB.

## Inside the gateway pod

Two programs share one container:

- **gwlbtun** (AWS, unmodified) speaks GENEVE with the GWLB. It creates a `gwi-*`/`gwo-*`
  interface pair per GWLB endpoint and calls a hook when a pair appears or goes away.
- **eks-webhook-gateway** (this repo) starts gwlbtun (`ingress`) and is that hook (`hook`).
  The pod runs on the node's network (`hostNetwork`), so its IP is the node's and a
  `TargetGroupBinding` can register it. For a pair the hook sets up, on the node:

| Setting | Why |
|---|---|
| `ip_forward=1` | the node routes between the tunnel and the overlay |
| `rp_filter=0` on `gwi-*` only | its packets have VPC source addresses, and an interface with no address fails even the loose check. `gwo-*` only transmits, so the check never applies to it |
| checks `all.rp_filter` is 0, never sets it | the kernel applies the higher of `all` and the interface. The CNI must leave `all` at 0 |
| nftables: connections from `gwi-*` get a connection mark | identifies their replies |
| nftables: replies of marked connections get the packet mark | so they can be routed |
| nftables: drop packets from `gwi-*` not bound for the pod CIDRs, or not from the source CIDRs if any are set | the gateway is not an open router |
| nftables: lower the MSS of TCP SYNs through the tunnel to its MTU less 40 | the load balancer drops packets over its MTU (8500) without telling the sender, so large requests would stall on jumbo-frame nodes |
| nftables: masquerade packets from `gwi-*` | so replies come back to this node |
| rule: marked packets use a private routing table | catches webhook replies; the node's main table is never touched |
| route in that table: default via `gwo-*` | sends replies back to the GWLB |

Pods see the gateway node's address, not the caller's, so network policy can't tell tunnel
traffic from the node's own. Set the source CIDRs to the control plane's subnets to keep
other VPC hosts out.

The nftables rules live in one table, `eks_webhook_gateway`, replaced whole on each setup.
Only one GWLB endpoint per gateway is supported; the hook refuses a second.

The gateway does not manage the GWLB target group. A `TargetGroupBinding` does; see
[targetgroupbinding.md](targetgroupbinding.md).

## Configuration

| Variable | Required | Meaning |
|---|---|---|
| `EWG_POD_CIDRS` | yes | overlay pod CIDRs, the only destinations tunnel traffic may reach |
| `EWG_SOURCE_CIDRS` | no | sources tunnel traffic may come from; empty allows any source the VPC routes to the gateway |
| `EWG_ROUTE_TABLE` | no | routing table for replies (default `100`) |
| `EWG_FWMARK` | no | mark on tunnel connections and their replies, decimal or hex (default `0x40`) |

gwlbtun itself is configured by a file the gateway requires at `/etc/gwlbtun/gwlbtun.yaml`,
which the Helm chart mounts from a ConfigMap (`gwlbtun.config` in its values). The gateway
refuses to start without it. Before gwlbtun reads the file it removes the options the gateway
owns (`cmdnew`, `cmddel`, `interface`) and the command-line-only ones, then passes its own
hook on the command line, which gwlbtun lets override the file.

The dev-only `egress` command stands in for the GWLB on a local cluster. It exchanges GENEVE
with the gateways for whatever is routed into its TUN device. It adds no routes itself;
`dev/route.sh` does that. It reads:

| Variable | Required | Meaning |
|---|---|---|
| `EWG_GWLB_TARGETS` | yes | gateway IPv4 addresses, comma-separated |
| `EWG_GWLB_ENDPOINT_ID` | no | endpoint ID the gateways see, 17 hex digits starting with 0 (default `0123456789abcdef0`) |
| `EWG_TUN_NAME` | no | TUN device name (default `ewg-gwlb0`) |
| `EWG_TUN_MTU` | no | TUN MTU, low enough for GENEVE to fit in 1500 bytes (default `1300`) |

## What AWS needs

- A GWLB in the worker subnets with cross-zone load balancing on.
- A target group: GENEVE, port 6081, target type `ip`, health check on TCP 6081.
- A GWLB endpoint per zone, and a route for the pod CIDR to it from the control plane's subnets.
- Security groups that allow UDP and TCP 6081 from the GWLB to the nodes.
- An overlay CNI that doesn't use UDP 6081, so not GENEVE. For Cilium: `routingMode=tunnel`
  and `tunnelProtocol=vxlan`. See the CNI table in the [README](../README.md#cni-compatibility).
- The AWS Load Balancer Controller and a `TargetGroupBinding` to register the gateways.
- Gateway pods on EC2 nodes only, at least two, on different nodes.

## Decisions so far

- **NAT with nftables and netlink, from Go.** No shelling out to `iptables` or `ip`, so the image
  needs no extra tools. eBPF can come later behind the same `Dataplane` interface.
- **Replies are routed by connection mark,** not by source address. It is exact and does not
  depend on addresses.
- **A `TargetGroupBinding` owns target group membership,** not the gateway. The controller
  registers pod IPs, so the gateway runs on the host network, and the controller must too, or
  its own webhook is unreachable before the first gateway is registered.
- **The gateway shares the node's network with the CNI.** Its rules sit in their own nftables
  table and use one mark bit. Rules left by a crash are replaced on the next start.
- **The gateway never changes how the node or the VPC routes.** Its one rule and one route live
  in a private table that only its own marked replies use. Routing traffic to the gateway is
  the VPC's job on AWS and `dev/route.sh`'s in the dev cluster.
- **The image is built from scratch.** It holds the two programs, gwlbtun's shared libraries,
  their licenses, and `dash` as `/bin/sh`, which gwlbtun needs to run its hooks. dash is a plain
  shell with no built-in tools. gwlbtun is built from a pinned commit, and the build checks
  both programs start from the finished image's files alone.

## Open questions

- How to serve several GWLB endpoints from one gateway.
- Can the pod run without `privileged`? It needs `/dev/net/tun`, which the runtime only gives
  privileged pods, and a writable `/proc/sys`. A device plugin and setting `rp_filter` through
  netlink would cover both.
- Does it work with eBPF dataplanes (Cilium host routing, Calico eBPF), which can bypass
  nftables? The dev cluster uses Cilium with legacy host routing.
