// Package dataplane programs NAT and return routing for gwlbtun tunnels.
package dataplane

import (
	"context"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

// Dataplane manages the kernel state for one tunnel.
// Both methods must be idempotent: gwlbtun may repeat CREATE after a restart.
type Dataplane interface {
	Setup(ctx context.Context, cfg config.Config, tun hookargs.Args) error
	Teardown(ctx context.Context, cfg config.Config, tun hookargs.Args) error
}
