// Command eks-webhook-gateway makes an overlay (Cilium tunnel mode) pod network
// reachable from the EKS control plane through an AWS Gateway Load Balancer, so
// admission webhooks work without hostNetwork or per-webhook changes.
//
// Subcommands:
//
//	run      supervise gwlbtun and manage GWLB target registration (M6)
//	hook     gwlbtun -c/-r hook: CREATE|DESTROY gwi-<X> gwo-<X> <endpoint-id> (M4)
//	version  print version
//
// Based on the approach described by Jean-Francois Nadeau; see CREDITS.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/dataplane"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

// version is set at build time: -ldflags "-X main.version=..."
var version = "dev"

const usage = `usage: eks-webhook-gateway <command> [args]

commands:
  run       supervise gwlbtun and manage GWLB target registration
  hook      gwlbtun hook entrypoint: CREATE|DESTROY <gwi-X> <gwo-X> <endpoint-id>
  version   print version
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(realMain(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

// realMain is main without process globals, so it can be tested directly.
func realMain(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "hook":
		return runHook(ctx, args[1:], getenv, stdout, stderr)
	case "run":
		fmt.Fprintln(stderr, "run: not implemented yet (roadmap M6)")
		return 1
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s", args[0], usage)
		return 2
	}
}

func runHook(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	_ = ctx
	tun, err := hookargs.Parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "hook: %v\n", err)
		return 2
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintf(stderr, "hook: invalid configuration:\n%v\n", err)
		return 2
	}
	plan, err := dataplane.BuildPlan(cfg, tun)
	if err != nil {
		if errors.Is(err, dataplane.ErrNotImplemented) {
			fmt.Fprintf(stderr, "hook: %s %s/%s (%s): dataplane not implemented yet (roadmap M2-M4)\n",
				tun.Mode, tun.Ingress, tun.Egress, tun.VPCEndpointID())
			return 1
		}
		fmt.Fprintf(stderr, "hook: %v\n", err)
		return 1
	}
	// M4: select the Applier (nftables+netlink) and Apply/Remove based on tun.Mode.
	_ = plan
	fmt.Fprintf(stdout, "hook: %s %s/%s planned\n", tun.Mode, tun.Ingress, tun.Egress)
	return 0
}
