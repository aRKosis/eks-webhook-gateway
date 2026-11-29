# Roadmap

Steps are in order. Each one ends with a check anyone can run.

## Done

- **Project setup.** Go module, CLI skeleton, container image with gwlbtun, CI.
- **Configuration and hook arguments.** `internal/config` and `internal/hookargs`, with tests.
- **Local test cluster.** `dev/` reproduces the EKS problem on one machine with `make dev-up`.
- **Dataplane.** The `hook` command programs NAT and return routing for a tunnel and removes it
  again, tested in a throwaway network namespace. `ingress` runs gwlbtun with that hook.
- **Fake GWLB.** The `egress` command plays the Gateway Load Balancer in the dev cluster.
  `make dev-verify` passes with the pod-network webhook reachable through the gateway.
- **Helm chart.** `charts/eks-webhook-gateway` deploys the gateway as a Deployment or
  DaemonSet. The dev cluster installs it, and `make chart-test` checks it.
- **Host network.** The gateway runs on its node's network, so a `TargetGroupBinding` can
  register it. The gateway no longer plans to manage target groups itself.

## Next

### 1. Several load balancer endpoints

A real deployment has one GWLB endpoint per zone, and the gateway serves only one today.
Give each tunnel its own mark and routing table.

- Done when the datapath test passes with two tunnels at once.

### 2. First run on AWS

EKS with a BYOCNI overlay (Cilium first), a Gateway Load Balancer, and a `TargetGroupBinding`
made by following [targetgroupbinding.md](targetgroupbinding.md).

- Done when the control plane reaches a webhook on the pod network, and the guide is
  corrected for whatever the run turns up.

### 3. Deployment

The Helm chart exists (`charts/eks-webhook-gateway`). Still to come: example Terraform for the
AWS side.

- Done when a fresh EKS cluster passes the same webhook checks as the dev cluster.

### 4. Two gateways

- Done when the dev cluster runs two gateways and webhook calls survive losing one.

### 5. Hardening

- Run without `privileged`: needs `/dev/net/tun` from a device plugin, and `rp_filter` set
  through netlink instead of `/proc/sys`.
- Metrics.
- IPv6.

### 6. Other CNIs

Fill in the README's CNI table: Calico, Flannel, Canal, then Istio CNI and Multus.

- Done for a CNI when the dev cluster passes `make dev-verify` with it.

## Later, maybe

- An eBPF dataplane.
- A hybrid node on its own routed network in the dev cluster.
