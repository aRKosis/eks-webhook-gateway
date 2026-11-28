# Architecture

The design is Jean-Francois Nadeau's; see [CREDITS.md](../CREDITS.md). This page describes it
in this project's terms.

## The problem

With Cilium in tunnel mode, pod IPs come from a range the VPC doesn't know about. The EKS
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
    GW -->|Cilium VXLAN| WH[webhook pod]
```

1. A VPC route sends the pod CIDR to a GWLB endpoint.
2. The GWLB wraps each packet in GENEVE and sends it to a gateway pod, addressed by its node's IP.
3. In the gateway pod, gwlbtun unwraps the packet onto a `gwi-*` interface.
4. The gateway NATs the packet to its own pod IP and forwards it into the overlay.
5. The webhook replies to the gateway pod. The gateway undoes the NAT and routes the reply out
   the matching `gwo-*` interface, where gwlbtun wraps it and returns it to the GWLB.

## Inside the gateway pod

Two programs share one container:

- **gwlbtun** (AWS, unmodified) speaks GENEVE with the GWLB. It creates a `gwi-*`/`gwo-*`
  interface pair per GWLB endpoint and calls a hook when a pair appears or goes away.
- **eks-webhook-gateway** (this repo) is that hook. For each pair it sets up:

| Setting | Why |
|---|---|
| `rp_filter=0` on both interfaces | packets arrive with VPC source addresses |
| masquerade from `gwi-*` to `eth0` | so replies come back to this pod |
| rule: traffic from the pod's own IP uses the main table | keeps GENEVE and health checks working |
| rule: traffic from the pod CIDR uses a separate table | catches webhook replies |
| route in that table: return CIDRs via `gwo-*` | sends replies back to the GWLB |

It will also register the node's IP in the GWLB target group and remove it on shutdown.

## Configuration

| Variable | Required | Meaning |
|---|---|---|
| `EWG_POD_CIDRS` | yes | overlay pod CIDRs |
| `EWG_RETURN_CIDRS` | yes | CIDRs whose replies go back through the GWLB (the VPC) |
| `EWG_POD_IP` | yes | the gateway pod's IP |
| `EWG_NODE_IP` | with a target group | node IP to register |
| `EWG_TARGET_GROUP_ARN` | no | GWLB target group; empty disables registration |
| `EWG_UPLINK_INTERFACE` | no | interface toward the overlay (default `eth0`) |
| `EWG_ROUTE_TABLE` | no | routing table for replies (default `100`) |

## What AWS needs

- A GWLB in the worker subnets with cross-zone load balancing on.
- A target group: GENEVE, port 6081, target type `ip`, health check on TCP 6081.
- A GWLB endpoint per zone, and a route for the pod CIDR to it from the control plane's subnets.
- Security groups that allow UDP and TCP 6081 from the GWLB to the nodes.
- Cilium with `routingMode=tunnel` and `tunnelProtocol=vxlan`. GENEVE would clash on port 6081.
- An IAM role that lets the gateway register and deregister targets.
- Gateway pods on EC2 nodes only, at least two, on different nodes.

## Decisions so far

- **NAT with nftables and netlink, from Go.** No shelling out to `iptables` or `ip`, so the image
  needs no extra tools. eBPF can come later behind the same `Dataplane` interface.
- **The gateway registers itself with the GWLB.** A `TargetGroupBinding` from the AWS Load
  Balancer Controller would likely need that controller's own webhook, which is exactly what
  doesn't work until the gateway is up. It stays an optional mode to investigate.
- **gwlbtun is built from a pinned commit** into a Debian-slim image. It needs `/bin/sh` to run
  hooks, which rules out shell-less base images.

## Open questions

- Route replies by source address (as the blog does) or by connection mark? Marks are more
  precise and cope better with several GWLB endpoints.
- Can `rp_filter` be set with only `NET_ADMIN`? If so, the pod doesn't need to be privileged.
- The blog's manifest exposes hostPort 6081 without a protocol, which means TCP. GENEVE is UDP.
  Check how it reached the pod; we plan to declare both.
- Does a pod on EKS with Cilium already have IP forwarding on?
