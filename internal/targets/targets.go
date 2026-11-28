// Package targets manages this gateway's membership in the GWLB target group.
package targets

import (
	"context"
	"net/netip"
)

// Registrar adds and removes a node IP as a GWLB target.
type Registrar interface {
	Register(ctx context.Context, nodeIP netip.Addr) error
	Deregister(ctx context.Context, nodeIP netip.Addr) error
}
