// Package ingress runs gwlbtun with this binary as its hook.
package ingress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
)

const gwlbtun = "/usr/local/bin/gwlbtun"

// Command is exec.Command, or a fake in tests.
type Command func(name string, args ...string) *exec.Cmd

// Run starts gwlbtun and returns its exit status. self is this binary's path.
// When ctx is done it sends SIGTERM and waits, so gwlbtun can run its DESTROY hooks.
func Run(ctx context.Context, getenv func(string) string, self string, command Command, stdout, stderr io.Writer) (int, error) {
	// The hook would only fail later, where gwlbtun hides its output.
	if _, err := config.Load(getenv); err != nil {
		return 1, fmt.Errorf("invalid configuration:\n%w", err)
	}
	hook := self + " hook" // gwlbtun appends the arguments
	cmd := command(gwlbtun, "-p", "6081", "-c", hook, "-r", hook)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return 1, fmt.Errorf("start gwlbtun: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var err error
	select {
	case err = <-exited:
	case <-ctx.Done():
		cmd.Process.Signal(syscall.SIGTERM)
		err = <-exited
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 1, fmt.Errorf("gwlbtun: %w", err)
	}
	return 0, nil
}
