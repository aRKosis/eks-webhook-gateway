# Roadmap

Each milestone is sized for a single agent session. Work them in order unless dependencies say
otherwise. **Tests first** (see CLAUDE.md). Tick boxes and add "Findings" as you go.

Status legend: ☐ todo · ◐ in progress · ☑ done

---

## M0: Repository scaffolding ☑

- [x] Go module, CLI skeleton (`run | hook | version`), package layout
- [x] Makefile (`test`, `test-integration`, `test-e2e`, `image`), CI workflow, Dockerfile
- [x] CREDITS, README, CLAUDE.md, architecture, ADRs 0001-0003

## M1: Config & hook arguments ☑

- [x] `internal/config`: env → validated `Config` (IPv4 only, overlap checks, defaults from the blog)
- [x] `internal/hookargs`: gwlbtun hook argv (`CREATE|DESTROY gwi-X gwo-X <17-hex endpoint id>`)

Findings: gwlbtun v3.3 argument 4 is the **endpoint ID**, despite `create-nat.sh` labelling it "ENI".

---

## M2: Dataplane plan (pure) ☐

**Goal:** `dataplane.BuildPlan(cfg, tun)` returns the full declarative state for one tunnel.

Tests first:
- [ ] Remove `t.Skip` from `TestBuildPlan_Spec` and watch it fail
- [ ] Multiple pod CIDRs → one return rule per CIDR, deterministic order
- [ ] Multiple return CIDRs → one route each
- [ ] DESTROY produces the same Plan as CREATE

Decide (ADR-0004, stop for review): **source-based vs connmark/fwmark return routing**, and
**multi-tunnel table layout** (one GWLBE per AZ means several `gwo-*` in one pod). See
architecture.md "Open design question". If fwmark wins, update the spec test **through the ADR**.

Acceptance: `go test ./internal/dataplane/` passes. 100% statement coverage of plan.go.

## M3: Dataplane applier (netlink + nftables) ☐

**Goal:** `Applier` that makes the kernel match a Plan. Idempotent Apply and Remove.

Tests first (`//go:build integration`, each test in a fresh netns with dummy/tun links named `gwi-t`, `gwo-t`):
- [ ] Apply on empty netns → rules, routes, nft table and sysctls exist (assert by reading back via netlink/nftables, not by shelling out)
- [ ] Apply twice → no duplicates, no error
- [ ] Remove → state gone. Remove again → no error
- [ ] Apply with a link missing → clear error, no partial state left (or documented partial state)
- [ ] nftables table is owned: Apply never touches other tables (create a foreign table and assert it survives)

Notes:
- `github.com/google/nftables` for NAT (own table, atomic flush). `vishvananda/netlink` for rules/routes.
- Investigate setting `rp_filter` via netlink `IFLA_INET_CONF` (architecture open question 3). Fall
  back to writing `/proc/sys` behind a small interface.
- Check whether `ip_forward` must be set (open question 2).

Acceptance: `make test-integration` green locally and in CI.

## M4: Wire the `hook` subcommand ☐

- [ ] Inject `Applier` into `realMain` (fake in unit tests). CREATE → Apply, DESTROY → Remove
- [ ] Flip `main_test.go` "hook not implemented" case to success with the fake
- [ ] `slog` JSON logs for every action; non-zero exit on failure
- [ ] Integration test: run the built binary as a hook inside a netns

## M5: Local end-to-end harness (no AWS) ☐

**Goal:** prove the full datapath with real gwlbtun on one Linux box.

- [ ] Port gwlbtun `tests/lib/geneve.py` (GENEVE + GWLB TLV class 0x0108: endpoint ID, attachment ID,
  flow cookie) to Go in `test/e2e/fakegwlb/`, with an MIT-0 attribution header. Unit test the encoder
  against byte fixtures captured from the Python sender.
- [ ] Topology: `ns-vpc` (fake CP client + fake GWLB) ⇄ `ns-gw` (gwlbtun + our hook, `eth0` uplink) ⇄
  `ns-pod` (HTTP server standing in for a webhook, in the "pod CIDR")
- [ ] Assert: HTTP request from the fake CP IP reaches the webhook with src = gateway pod IP. The reply
  re-enters GENEVE toward the fake GWLB with the original flow cookie
- [ ] Runs from `make test-e2e` (uses the built image or a locally built gwlbtun)

## M6: `run` supervisor + self-registration ☐

- [ ] `supervisor.GwlbtunArgs` (pure, table tests)
- [ ] Process runner interface. Tests with a fake process (helper binary built in `TestMain`)
- [ ] `targets.ELBv2API` → real SDK v2 method set. Hand-written fake records calls
- [ ] Register after health port accepts. Deregister on SIGTERM **before** stopping gwlbtun
- [ ] Error policy: AWS throttling/backoff, and what happens if register fails (exit vs retry; decide and document)
- [ ] Least-privilege IAM policy JSON in `deploy/iam/`
- [ ] Readiness: expose a probe that fails until registered and at least gwlbtun healthy

## M7: Stale target garbage collection ☐

The blog leaves deregistration as a TODO (dead targets pile up after node rotation).
- [ ] `targets.Reconciler`: DescribeTargetHealth, then deregister IPs not in the live set (ready gateway pods' hostIPs)
- [ ] Leader election (K8s Lease) so only one replica reconciles. Needs a K8s client: justify the dependency
- [ ] Safety: never deregister the last healthy target. Rate-limit deregistrations

## M8: Optional `TargetGroupBinding` mode (spike) ☐

See ADR-0002 for why this is optional and risky. Time-boxed spike that delivers a go/no-go write-up:
- [ ] Does AWS LBC accept a TGB pointing at a GENEVE (GWLB) target group?
- [ ] Which target type works: `ip` needs VPC-routable target IPs (hostNetwork pod), `instance` uses NodePorts (not 6081)?
- [ ] Bootstrap: does creating/updating the TGB depend on LBC's own admission webhook, which needs this gateway?
- [ ] If go: generate the TGB from `run` (or Helm), and keep self-registration as the default

## M9: Deployment artifacts ☐

- [ ] Kustomize base (or Helm chart): Deployment, ServiceAccount, PodDisruptionBudget, anti-affinity,
  EC2-only node affinity, **UDP+TCP** hostPort 6081, downward-API env
- [ ] Example Terraform: GWLB, GENEVE TG (ip), endpoint service, per-AZ endpoints, routes, SG rules, Pod Identity
- [ ] Required Cilium Helm values documented and tested in a lab

## M10: Hardening ☐

- [ ] Drop `privileged`: `NET_ADMIN` only (depends on M3 rp_filter finding). Pod `securityContext.sysctls` as fallback
- [ ] Image runs as root only where needed. Consider static-linking gwlbtun to slim the base
- [ ] Metrics (Prometheus): tunnels, hook results, registration state, gwlbtun health scrape
- [ ] NetworkPolicy guidance: restrict which pods the gateway may reach
- [ ] IPv6 / dual-stack
- [ ] Evaluate an eBPF dataplane (ADR-0001 revisit)
