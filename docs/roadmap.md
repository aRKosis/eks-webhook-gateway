# Roadmap

Steps are in order. Each one ends with a check anyone can run.

## Done

- **Project setup.** Go module, CLI skeleton, container image with gwlbtun, CI.
- **Configuration and hook arguments.** `internal/config` and `internal/hookargs`, with tests.
- **Local test cluster.** `dev/` reproduces the EKS problem on one machine with `make dev-up`.
- **Dataplane.** The `hook` command programs NAT and return routing for a tunnel and removes it
  again, tested in a throwaway network namespace. `ingress` runs gwlbtun with that hook.
- **Fake GWLB.** The `egress` command plays the Gateway Load Balancer in the dev cluster.
  `make dev-verify` passes with the pod-network webhook reachable, and the webhook reports the
  gateway pod's IP as the caller.

## Next

### 1. Target registration

Add a `run` command that starts gwlbtun, registers the node's IP with the target group once
gwlbtun is healthy, and deregisters before shutting down.

- Done when the dev cluster's fake GWLB finds its targets through a local stand-in for the
  AWS API, and a deleted gateway pod stops receiving traffic.

### 2. Stale target cleanup

Remove targets whose node no longer runs a gateway, for example after node replacement.

- Done when killing a node in the dev cluster leaves no dead target behind.

### 3. Deployment

Kubernetes manifests for the gateway and example Terraform for the AWS side.

- Done when a fresh EKS cluster with Cilium passes the same webhook checks as the dev cluster.

### 4. Hardening

- Run without `privileged`.
- Metrics.
- IPv6.

## Later, maybe

- `TargetGroupBinding` mode with the AWS Load Balancer Controller.
- An eBPF dataplane.
- A hybrid node on its own routed network in the dev cluster.
