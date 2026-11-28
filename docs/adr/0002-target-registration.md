# ADR-0002: Self-register GWLB targets by default; TargetGroupBinding is an optional spike

Status: Accepted (2026-11-27). The TGB part is to be revisited after spike M8.

## Context

The GWLB target group must contain the node IP of every gateway pod (target type `ip`, GENEVE 6081),
and dead targets must be removed. The blog registers from an `aws-cli` init container and never
deregisters.

The AWS Load Balancer Controller's `TargetGroupBinding` (TGB) can keep a target group in sync with a
Service's endpoints. Using it would avoid our own AWS calls, but:

1. **Bootstrap circularity.** The gateway exists so the control plane can reach webhooks, including
   LBC's own. If creating or reconciling a TGB depends on LBC's admission webhook or a running LBC,
   the gateway can't come up first. This is the chicken-and-egg problem the article describes for
   Service type LoadBalancer.
2. **Target addressing.** With target type `ip`, LBC registers *pod* IPs. In Cilium overlay mode these
   are not VPC-routable, so GWLB can't reach them. With target type `instance`, LBC registers instances
   on the Service's NodePort, while GWLB sends GENEVE to 6081. A `hostNetwork: true` gateway would make
   pod IP = node IP and could work with `ip`. But then the TUN devices, NAT and policy routing live in
   the **host** netns next to Cilium, and source-based return rules would capture other pods' traffic.
   That forces fwmark-based routing (architecture.md) and a much larger blast radius.
3. It's unverified whether LBC supports TGBs on GENEVE/GWLB target groups at all.

## Decision

- Default: the `run` supervisor registers its own node IP, deregisters on shutdown, and a leader-elected
  reconciler GCs stale targets (M6, M7). Only ELBv2 API calls, no admission webhooks in the path.
- TGB integration is roadmap M8: a time-boxed spike that answers points 1-3 above. Ship it only as
  an opt-in mode.

## Consequences

- The gateway needs an IAM role (Pod Identity or IRSA) with Register, Deregister and DescribeTargetHealth on one TG.
- We own the AWS error handling and retries.
