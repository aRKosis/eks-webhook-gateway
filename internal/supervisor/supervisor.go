// Package supervisor runs gwlbtun as a child process and ties the target
// group lifecycle to it.
//
// Intended flow for the `run` subcommand (milestone M6):
//
//  1. Load config; fail fast on invalid environment.
//  2. Start gwlbtun with: -p <health port> -c "<self> hook" -r "<self> hook"
//     (gwlbtun runs hooks via /bin/sh, appending CREATE|DESTROY gwi gwo endpoint).
//  3. Wait for the health port to accept connections, then Register the node IP.
//  4. On SIGTERM: Deregister first (GWLB stops sending new flows), wait for the
//     deregistration delay budget, then forward SIGTERM to gwlbtun so it runs
//     DESTROY hooks and exits. Propagate gwlbtun's exit code.
//  5. If gwlbtun exits unexpectedly: Deregister and exit non-zero (let kubelet restart).
//
// Process execution must sit behind an interface so tests can use a fake
// process (or a tiny helper binary built in TestMain) instead of real gwlbtun.
//
// STATUS: stub.
package supervisor

import (
	"context"
	"errors"
)

// DefaultGwlbtunPath is where the container image installs gwlbtun.
const DefaultGwlbtunPath = "/usr/local/bin/gwlbtun"

// DefaultHealthPort matches the blog post: the GWLB target group health check
// is TCP 6081, the same number as the GENEVE UDP port.
const DefaultHealthPort = 6081

// Options configures Run.
type Options struct {
	GwlbtunPath string
	HealthPort  int
	// SelfPath is this binary's path, used to build the hook command.
	SelfPath string
	// ExtraArgs are appended verbatim to gwlbtun's command line (e.g. --logging).
	ExtraArgs []string
}

// GwlbtunArgs returns gwlbtun's argv (without argv[0]). M6: implement test-first.
func GwlbtunArgs(o Options) ([]string, error) {
	_ = o
	return nil, errors.New("not implemented")
}

// Run supervises gwlbtun until ctx is cancelled or gwlbtun exits. M6.
func Run(ctx context.Context, o Options) error {
	_ = ctx
	_ = o
	return errors.New("not implemented")
}
