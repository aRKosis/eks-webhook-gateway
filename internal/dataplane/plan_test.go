package dataplane

import (
	"net/netip"
	"reflect"
	"testing"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

// TestBuildPlan_Spec is the executable specification for milestone M2.
// It encodes the behaviour of the original blog post's tunnel-helper.sh
// (Jean-Francois Nadeau, ITNEXT, 2025), re-expressed as declarative state:
//
//   - rp_filter disabled on gwi-<X> and gwo-<X> (packets arrive from GWLB with VPC source IPs)
//   - the gateway pod's own IP keeps using the main table (GENEVE + health check replies)
//   - anything sourced from the pod CIDR (i.e. de-NATed webhook replies) uses a dedicated
//     table whose routes send the return CIDRs back out gwo-<X> to GWLB
//   - decapsulated traffic is masqueraded on the uplink so replies come back to this pod
//
// Remove the t.Skip when starting M2; do not weaken the expectations without an ADR.
func TestBuildPlan_Spec(t *testing.T) {
	t.Skip("M2: BuildPlan not implemented yet (docs/roadmap.md)")

	cfg := config.Config{
		PodCIDRs:       []netip.Prefix{netip.MustParsePrefix("10.35.0.0/16")},
		ReturnCIDRs:    []netip.Prefix{netip.MustParsePrefix("10.251.0.0/16"), netip.MustParsePrefix("10.252.0.0/24")},
		PodIP:          netip.MustParseAddr("10.35.4.17"),
		Uplink:         "eth0",
		RouteTable:     100,
		PodIPRulePrio:  1000,
		ReturnRulePrio: 1110,
	}
	tun := hookargs.Args{Mode: hookargs.ModeCreate, Ingress: "gwi-abc", Egress: "gwo-abc", EndpointID: "0123456789abcdef0"}

	got, err := BuildPlan(cfg, tun)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	want := Plan{
		Sysctls: map[string]string{
			"net/ipv4/conf/gwi-abc/rp_filter": "0",
			"net/ipv4/conf/gwo-abc/rp_filter": "0",
		},
		Rules: []Rule{
			{Src: netip.MustParsePrefix("10.35.4.17/32"), Table: MainTable, Priority: 1000},
			{Src: netip.MustParsePrefix("10.35.0.0/16"), Table: 100, Priority: 1110},
		},
		Routes: []Route{
			{Dst: netip.MustParsePrefix("10.251.0.0/16"), Dev: "gwo-abc", Table: 100},
			{Dst: netip.MustParsePrefix("10.252.0.0/24"), Dev: "gwo-abc", Table: 100},
		},
		NAT: NAT{TableName: NFTTableName, IngressIfaces: []string{"gwi-abc"}, Uplink: "eth0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildPlan() =\n%+v\nwant\n%+v", got, want)
	}
}

// Further M2 cases to add (test first):
//   - multiple pod CIDRs => one ReturnRulePrio rule per CIDR (stable order)
//   - two tunnels (two GWLB endpoints, e.g. one per AZ) => routes for each gwo-<X>
//     must not collide in one table: decide per-tunnel tables vs. ECMP and record it in an ADR
//   - DESTROY mode produces the same Plan (Remove consumes it)
