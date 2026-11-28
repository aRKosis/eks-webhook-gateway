// Package hookargs parses the positional arguments that gwlbtun passes to its
// create (-c) and destroy (-r) hook commands.
//
// gwlbtun (https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler)
// runs each hook through /bin/sh with exactly four arguments:
//
//  1. "CREATE" or "DESTROY"
//  2. the ingress interface name (gwi-<X>)
//  3. the egress interface name (gwo-<X>)
//  4. the GWLB endpoint ID as 17 hex digits, without the "vpce-" prefix
//
// Note: gwlbtun's example-scripts/create-nat.sh labels argument 4 "ENI"; the
// v3.3 source (HookScripts.cpp, GwlbtunConfig.cpp help text) confirms it is the
// endpoint ID.
package hookargs

import (
	"fmt"
	"regexp"
	"strings"
)

// Mode is the tunnel lifecycle event gwlbtun is reporting.
type Mode string

const (
	ModeCreate  Mode = "CREATE"
	ModeDestroy Mode = "DESTROY"
)

// Args is a validated set of gwlbtun hook arguments.
type Args struct {
	Mode Mode
	// Ingress is the gwi-<X> TUN device that receives decapsulated packets from GWLB.
	Ingress string
	// Egress is the gwo-<X> TUN device; packets routed into it are re-encapsulated back to GWLB.
	Egress string
	// EndpointID is the GWLB endpoint ID without the "vpce-" prefix (17 lowercase hex digits).
	EndpointID string
}

// VPCEndpointID returns the endpoint ID in its AWS form, e.g. "vpce-0123456789abcdef0".
func (a Args) VPCEndpointID() string { return "vpce-" + a.EndpointID }

// maxIfNameLen is IFNAMSIZ-1: Linux interface names are at most 15 bytes.
const maxIfNameLen = 15

var endpointIDRe = regexp.MustCompile(`^[0-9a-f]{17}$`)

// Parse validates gwlbtun hook arguments (excluding the program name, i.e. os.Args[1:]
// of the hook process, or the trailing args of the "hook" subcommand).
func Parse(argv []string) (Args, error) {
	if len(argv) != 4 {
		return Args{}, fmt.Errorf("expected 4 arguments (MODE INGRESS EGRESS ENDPOINT_ID), got %d", len(argv))
	}
	a := Args{
		Mode:       Mode(argv[0]),
		Ingress:    argv[1],
		Egress:     argv[2],
		EndpointID: strings.TrimPrefix(argv[3], "vpce-"),
	}
	switch a.Mode {
	case ModeCreate, ModeDestroy:
	default:
		return Args{}, fmt.Errorf("mode must be %q or %q, got %q", ModeCreate, ModeDestroy, argv[0])
	}
	if err := checkIfName(a.Ingress, "gwi-"); err != nil {
		return Args{}, fmt.Errorf("ingress interface: %w", err)
	}
	if err := checkIfName(a.Egress, "gwo-"); err != nil {
		return Args{}, fmt.Errorf("egress interface: %w", err)
	}
	if strings.TrimPrefix(a.Ingress, "gwi-") != strings.TrimPrefix(a.Egress, "gwo-") {
		return Args{}, fmt.Errorf("ingress %q and egress %q do not share a tunnel suffix", a.Ingress, a.Egress)
	}
	if !endpointIDRe.MatchString(a.EndpointID) {
		return Args{}, fmt.Errorf("endpoint ID must be 17 lowercase hex digits, got %q", argv[3])
	}
	return a, nil
}

func checkIfName(name, prefix string) error {
	if !strings.HasPrefix(name, prefix) || len(name) == len(prefix) {
		return fmt.Errorf("%q must start with %q followed by a tunnel suffix", name, prefix)
	}
	if len(name) > maxIfNameLen {
		return fmt.Errorf("%q exceeds the %d-byte Linux interface name limit", name, maxIfNameLen)
	}
	if strings.ContainsAny(name, "/ \t\n") {
		return fmt.Errorf("%q contains characters not allowed in interface names", name)
	}
	return nil
}
