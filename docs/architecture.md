# Architecture

Credit: the topology below is Jean-Francois Nadeau's design
([article](https://itnext.io/eks-cilium-as-the-only-cni-driver-with-simplified-hybrid-nodes-and-admission-webhooks-routing-1f351d11f9dd)).
This document describes it in our terms, plus the parts this repo adds.

## Problem

With Cilium in tunnel (VXLAN) mode as the only CNI, pod IPs come from a Cilium cluster-pool CIDR
that VPC route tables know nothing about. The EKS control plane reaches webhooks through ENIs in
the cluster's subnets, so it has no route to `webhook-pod-ip:port`. EKS has no Konnectivity
support. The usual workarounds (`hostNetwork` webhooks, NodePort shims) change every webhook's
deployment, and the AWS Load Balancer Controller can't front its own webhook (chicken and egg).

## Solution topology

```mermaid
sequenceDiagram
    participant CP as EKS control-plane ENI (VPC subnet)
    participant RT as VPC route table
    participant GWLBE as GWLB endpoint
    participant GWLB as Gateway Load Balancer
    participant GW as gateway pod (EC2 node, hostPort 6081)
    participant WH as webhook pod (any node, incl. hybrid)

    CP->>RT: dst = webhook pod IP (pod CIDR)
    RT->>GWLBE: pod CIDR -> vpce-...
    GWLBE->>GWLB: PrivateLink
    GWLB->>GW: GENEVE UDP 6081 to node IP (target)
    Note over GW: gwlbtun decaps -> gwi-X<br/>forward -> eth0, masquerade to gateway pod IP
    GW->>WH: Cilium VXLAN overlay
    WH-->>GW: reply to gateway pod IP
    Note over GW: conntrack un-NAT -> dst = CP ENI, src = webhook pod IP<br/>ip rule "from pod CIDR" -> table 100 -> route return CIDR dev gwo-X
    GW-->>GWLB: gwlbtun re-encaps (GENEVE)
    GWLB-->>CP: reply
```

## Kernel state inside the gateway pod netns (per tunnel)

Produced by `dataplane.BuildPlan` (M2) and applied by `dataplane.Applier` (M3):

| What | Why |
|---|---|
| `rp_filter=0` on `gwi-X`, `gwo-X` | decapsulated packets carry VPC source IPs that would fail reverse-path checks |
| nftables table `eks_webhook_gateway`: `iifname gwi-* oifname eth0 masquerade` | replies must return to this pod. The blog masquerades all of eth0; we scope it to tunnel traffic |
| `ip rule from <pod IP>/32 lookup main prio 1000` | keep the gateway's own traffic (GENEVE replies, health checks) on the main table |
| `ip rule from <pod CIDR> lookup 100 prio 1110` | de-NATed webhook replies (src = webhook pod) take the return table |
| `ip route <return CIDR> dev gwo-X table 100` | sends replies to GWLB via gwlbtun |

Open design question (decide in M2): source-based return routing (blog) vs **connmark/fwmark**
(gwlbtun's `create-nat.sh` pattern: mark conns entering on `gwi-X`, restore on reply, `ip rule fwmark`).
Fwmark is more precise, supports one table per tunnel/endpoint (multi-AZ), and is **required** if we
ever run in the host netns (the hostNetwork/TargetGroupBinding variant, ADR-0002).

## Processes in the container

```
eks-webhook-gateway run            (PID 1, supervisor, M6)
 ├─ registers node IP in GWLB target group once gwlbtun health port is up
 ├─ execs: gwlbtun -p 6081 -c "eks-webhook-gateway hook" -r "eks-webhook-gateway hook"
 │         └─ /bin/sh -c 'eks-webhook-gateway hook "$@"' sh CREATE gwi-X gwo-X <endpoint-id>
 └─ on SIGTERM: deregister -> wait -> SIGTERM gwlbtun (runs DESTROY hooks) -> exit
```

## Configuration (env)

| Var | Required | Source | Meaning |
|---|---|---|---|
| `EWG_POD_CIDRS` | yes | literal | Cilium cluster-pool CIDR(s) |
| `EWG_RETURN_CIDRS` | yes | literal | CIDRs whose traffic must return via GWLB (VPC / control-plane ENI subnets). The blog calls this `NODE_CIDR` |
| `EWG_POD_IP` | yes | `status.podIP` | gateway pod IP |
| `EWG_NODE_IP` | with TG ARN | `status.hostIP` | GWLB target IP |
| `EWG_TARGET_GROUP_ARN` | no | literal | enables self-registration |
| `EWG_UPLINK_INTERFACE` | no | default `eth0` | pod interface toward the overlay |
| `EWG_ROUTE_TABLE` | no | default `100` | return routing table |

## AWS / cluster prerequisites (to be codified in M9 examples)

- GWLB in the EC2 worker subnets, **cross-zone load balancing enabled**.
- Target group: protocol GENEVE, port 6081, **target type `ip`** (node IPs), health check TCP 6081.
- VPC endpoint service for the GWLB and a GWLB endpoint per AZ. Then, in the route table(s) of the
  subnets holding the EKS control-plane ENIs, add a route for the pod CIDR to the GWLB endpoint.
- Node security group allows UDP 6081 and TCP 6081 from the GWLB subnets.
- Cilium: `routingMode=tunnel`, `tunnelProtocol=vxlan` (GENEVE would clash with UDP 6081),
  `ipam.mode=cluster-pool`, kube-proxy replacement with hostPort support.
- EKS: `remote_pod_networks` includes the pod CIDR (hybrid nodes).
- Pod Identity (or IRSA) role for the gateway SA: `elasticloadbalancing:RegisterTargets`,
  `DeregisterTargets`, `DescribeTargetHealth` on the target group.
- Gateway pods: EC2 nodes only, spread across nodes/AZs, ≥2 replicas.

## Open questions (track answers in roadmap "Findings")

1. The blog's StatefulSet declares `containerPort/hostPort 6081` with no protocol (defaults to TCP).
   GENEVE is UDP. We will declare UDP **and** TCP hostPorts explicitly. Verify how UDP reached the
   pod in the original setup.
2. Is `net.ipv4.ip_forward` already 1 in pod netns on EKS + Cilium? If not, the Plan must set it.
3. Can `rp_filter` be set through rtnetlink (`IFLA_AF_SPEC`/`IFLA_INET_CONF`) with only `CAP_NET_ADMIN`?
   That would avoid needing a writable `/proc/sys` (the blog's reason for `privileged`).
4. Multi-endpoint (one GWLBE per AZ = multiple tunnels per gateway pod): one table per tunnel, or shared?
5. Deployment vs StatefulSet vs DaemonSet-with-nodeSelector: the blog uses StatefulSet, but no
   stable identity is needed.
