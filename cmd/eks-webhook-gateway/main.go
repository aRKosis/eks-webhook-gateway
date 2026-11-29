// Command eks-webhook-gateway routes EKS control-plane traffic into an overlay
// pod network through an AWS Gateway Load Balancer. See README.md and CREDITS.md.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/dataplane"
	"github.com/aRKosis/eks-webhook-gateway/internal/egress"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
	"github.com/aRKosis/eks-webhook-gateway/internal/ingress"
)

var version = "dev" // set with -ldflags "-X main.version=..."

const usage = `usage: eks-webhook-gateway <command>

commands:
  ingress                                             run gwlbtun with this binary as its hook
  hook CREATE|DESTROY <gwi-X> <gwo-X> <endpoint-id>   gwlbtun hook
  egress                                              stand in for the GWLB (dev only)
  version                                             print version
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, dataplane.New(), egress.Run, runIngress, os.Stdout, os.Stderr))
}

type egressFunc func(context.Context, config.Egress, *slog.Logger) error

// ingressFunc returns gwlbtun's exit status.
type ingressFunc func(ctx context.Context, getenv func(string) string, stdout, stderr io.Writer) (int, error)

func runIngress(ctx context.Context, getenv func(string) string, stdout, stderr io.Writer) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 1, err
	}
	return ingress.Run(ctx, getenv, self, ingress.ConfigPath, exec.Command, stdout, stderr)
}

func run(ctx context.Context, args []string, getenv func(string) string, dp dataplane.Dataplane, eg egressFunc, ing ingressFunc, stdout, stderr io.Writer) int {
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
	case "ingress":
		code, err := ing(ctx, getenv, stdout, stderr)
		if err != nil {
			fmt.Fprintf(stderr, "ingress: %v\n", err)
		}
		return code
	case "egress":
		if err := runEgress(ctx, getenv, eg, stderr); err != nil {
			fmt.Fprintf(stderr, "egress: %v\n", err)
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
	if tun.Mode == hookargs.ModeDestroy {
		return dp.Teardown(ctx, cfg, tun)
	}
	return dp.Setup(ctx, cfg, tun)
}

func runEgress(ctx context.Context, getenv func(string) string, eg egressFunc, stderr io.Writer) error {
	cfg, err := config.LoadEgress(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	return eg(ctx, cfg, slog.New(slog.NewJSONHandler(stderr, nil)))
}
