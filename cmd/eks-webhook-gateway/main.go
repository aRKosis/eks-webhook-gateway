// Command eks-webhook-gateway routes EKS control-plane traffic into an overlay
// pod network through an AWS Gateway Load Balancer. See README.md and CREDITS.md.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/dataplane"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

var version = "dev" // set with -ldflags "-X main.version=..."

const usage = `usage: eks-webhook-gateway <command>

commands:
  hook CREATE|DESTROY <gwi-X> <gwo-X> <endpoint-id>   gwlbtun hook
  version                                             print version
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var dp dataplane.Dataplane // nil until the dataplane is implemented
	os.Exit(run(ctx, os.Args[1:], os.Getenv, dp, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, dp dataplane.Dataplane, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "hook":
		if err := hook(ctx, args[1:], getenv, dp); err != nil {
			fmt.Fprintf(stderr, "hook: %v\n", err)
			return 1
		}
		return 0
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s", args[0], usage)
		return 2
	}
}

func hook(ctx context.Context, args []string, getenv func(string) string, dp dataplane.Dataplane) error {
	tun, err := hookargs.Parse(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	if dp == nil {
		return fmt.Errorf("dataplane not implemented")
	}
	if tun.Mode == hookargs.ModeDestroy {
		return dp.Teardown(ctx, cfg, tun)
	}
	return dp.Setup(ctx, cfg, tun)
}
