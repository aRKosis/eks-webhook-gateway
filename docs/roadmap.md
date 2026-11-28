# Roadmap

Steps are in order. Each one ends with a check anyone can run.

## Done

- **Project setup.** Go module, CLI skeleton, container image with gwlbtun, CI.
- **Configuration and hook arguments.** `internal/config` and `internal/hookargs`, with tests.
- **Local test cluster.** `dev/` reproduces the EKS problem on one machine: `make dev-up`, then
  `make dev-verify` shows the pod-network webhook failing.

## Next

### 1. Dataplane

Make the `hook` command program NAT and return routing for a tunnel, and remove it again.

- Decide how replies are routed first (see the open questions in [architecture.md](architecture.md)).
- Done when tests that run in a throwaway network namespace show the rules appear, survive a
  second run unchanged, and disappear on teardown.

### 2. Fake GWLB

A small test program that plays the Gateway Load Balancer in the dev cluster: it takes
pod-bound packets from the control plane, wraps them in GENEVE and sends them to the gateway.

- gwlbtun ships a Python GENEVE sender for its own tests that we can port.
- Done when `EXPECT_PODNET=reachable make dev-verify` passes, and the webhook reports the
  gateway pod's IP as the caller.

### 3. Target registration

Add a `run` command that starts gwlbtun, registers the node's IP with the target group once
gwlbtun is healthy, and deregisters before shutting down.

- Done when the dev cluster's fake GWLB finds its targets through a local stand-in for the
  AWS API, and a deleted gateway pod stops receiving traffic.

### 4. Stale target cleanup

Remove targets whose node no longer runs a gateway, for example after node replacement.

- Done when killing a node in the dev cluster leaves no dead target behind.

### 5. Deployment

Kubernetes manifests for the gateway and example Terraform for the AWS side.

- Done when a fresh EKS cluster with Cilium passes the same webhook checks as the dev cluster.

### 6. Hardening

- Run without `privileged`.
- Metrics.
- IPv6.

## Later, maybe

- `TargetGroupBinding` mode with the AWS Load Balancer Controller.
- An eBPF dataplane.
- A hybrid node on its own routed network in the dev cluster.
