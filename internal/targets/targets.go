// Package targets registers and garbage-collects this gateway's node IP in the
// GWLB target group.
//
// The original blog post registers the node IP from an aws-cli init container
// and never deregisters (left as a TODO). This package owns the full lifecycle:
//
//   - Register on startup (M6), once gwlbtun's health port is listening.
//   - Deregister on SIGTERM / preStop (M6), so GWLB drains this target.
//   - Reconcile (M7): deregister targets whose IP no longer hosts a ready
//     gateway pod (node rotation, rescheduling).
//
// GWLB target groups use GENEVE on port 6081; the port is not configurable.
// See docs/adr/0002-target-registration.md for why this package exists alongside
// the optional aws-load-balancer-controller TargetGroupBinding integration.
//
// STATUS: interfaces only.
package targets

import (
	"context"
	"net/netip"
)

// GENEVEPort is the only port GWLB sends to.
const GENEVEPort = 6081

// ELBv2API is the narrow slice of the AWS SDK v2 elasticloadbalancingv2 client
// this package needs. Define the method set to match
// github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2.Client so that
// the real client satisfies it, and use a hand-written fake in tests.
//
// M6: replace this placeholder with the real SDK signatures
// (RegisterTargets, DeregisterTargets, DescribeTargetHealth).
type ELBv2API interface{}

// Target is one GWLB target-group member (target type "ip").
type Target struct {
	IP               netip.Addr
	AvailabilityZone string // optional; only needed for IPs outside the target group's VPC
}

// Registrar manages this process's own target.
type Registrar interface {
	Register(ctx context.Context, t Target) error
	Deregister(ctx context.Context, t Target) error
}

// Reconciler removes stale targets. live is the set of node IPs that currently
// host a ready gateway pod; anything else registered in the group is stale.
type Reconciler interface {
	Reconcile(ctx context.Context, live []netip.Addr) (removed []netip.Addr, err error)
}
