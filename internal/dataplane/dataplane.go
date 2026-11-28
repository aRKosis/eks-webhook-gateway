// Package dataplane turns a tunnel event into kernel state inside the gateway
// pod's network namespace: sysctls, policy-routing rules/routes, and NAT.
//
// Design (see docs/adr/0001-nat-nftables-first.md):
//
//   - Plan is a PURE function from (config, tunnel) to a declarative Plan. It is
//     where the routing logic lives and is exhaustively unit tested.
//   - Applier applies/removes a Plan idempotently. The production implementation
//     uses github.com/vishvananda/netlink (rules, routes) and
//     github.com/google/nftables (NAT). Its tests run in a throwaway network
//     namespace behind the `integration` build tag (root / CAP_NET_ADMIN).
//   - An eBPF Applier may come later behind the same interface.
//
// STATUS: types only. Plan and the netlink/nftables Applier are roadmap
// milestones M2 and M3 (docs/roadmap.md). The specification test in
// plan_test.go is skipped until M2 is implemented.
package dataplane

import (
	"context"
	"errors"
	"net/netip"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

// ErrNotImplemented is returned by stubs that a roadmap milestone will fill in.
var ErrNotImplemented = errors.New("not implemented")

// Plan is the desired kernel state for one gwlbtun tunnel (one GWLB endpoint).
type Plan struct {
	// Sysctls maps a /proc/sys path suffix (e.g. "net/ipv4/conf/gwi-abc/rp_filter") to its value.
	Sysctls map[string]string
	Rules   []Rule
	Routes  []Route
	NAT     NAT
}

// Rule is an `ip rule` entry.
type Rule struct {
	Src      netip.Prefix
	Table    int // 254 == main
	Priority int
}

// Route is an `ip route` entry in a specific table.
type Route struct {
	Dst   netip.Prefix
	Dev   string
	Table int
}

// NAT describes the masquerade applied to decapsulated traffic leaving toward the overlay.
type NAT struct {
	// TableName is the nftables table this component owns exclusively (created/flushed/deleted as a unit).
	TableName string
	// IngressIfaces are matched with `iifname`; scoping masquerade to tunnel traffic is a deliberate
	// tightening of the original blog script, which masqueraded everything leaving eth0.
	IngressIfaces []string
	// Uplink is matched with `oifname`.
	Uplink string
}

// MainTable is the kernel's main routing table id.
const MainTable = 254

// NFTTableName is the nftables table owned by eks-webhook-gateway.
const NFTTableName = "eks_webhook_gateway"

// BuildPlan computes the desired state for a tunnel. M2: implement to make plan_test.go pass.
func BuildPlan(cfg config.Config, tun hookargs.Args) (Plan, error) {
	_ = cfg
	_ = tun
	return Plan{}, ErrNotImplemented
}

// Applier makes the kernel match a Plan. Implementations MUST be idempotent:
// Apply twice == Apply once; Remove of absent state is not an error. gwlbtun can
// restart and re-run CREATE for an existing tunnel, and DESTROY runs on shutdown.
type Applier interface {
	Apply(ctx context.Context, p Plan) error
	Remove(ctx context.Context, p Plan) error
}
