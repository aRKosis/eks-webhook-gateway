# ADR-0001: NAT and routing via netlink + nftables; eBPF deferred

Status: Accepted (2026-11-27)

## Context

Inside the gateway pod netns we need: masquerade of decapsulated traffic leaving toward the overlay,
policy-routing rules and routes, and per-interface sysctls. The original blog does this with a bash
hook calling `iptables` and `ip`. Requirements here: native Go, testable, idempotent, minimal image.

Options:
1. **Exec `iptables`/`ip`**: simple, but needs binaries in the image, has iptables-legacy vs nft
   backend ambiguity, parses text output, and is hard to make idempotent.
2. **netlink + nftables in Go** (`vishvananda/netlink`, `google/nftables`): pure Go over netlink, no
   runtime binaries, atomic nft batches, and we own one table we can flush or delete as a unit.
3. **eBPF** (`cilium/ebpf`, tc on `gwi-*`/`eth0` in the pod netns): no netfilter, but SNAT needs our
   own connection tracking and port allocation (or kernel helpers whose availability varies). Much
   larger surface for a path that carries only webhook traffic.

## Decision

Option 2. Hide it behind `dataplane.Applier` so an eBPF implementation can be added later without
touching `BuildPlan` or the CLI.

## Consequences

- Nodes need `nf_tables` and masquerade support in the kernel (expected on AL2023 and Bottlerocket;
  verify in M3/M9).
- Cilium does not manage netfilter inside our pod netns, so our table cannot conflict with it.
- Integration tests need root plus a netns. CI uses GitHub runners with sudo.
