// Package hookargs parses the arguments gwlbtun passes to its -c/-r hooks:
//
//	CREATE|DESTROY gwi-<X> gwo-<X> <endpoint-id>
package hookargs

import (
	"fmt"
	"regexp"
	"strings"
)

type Mode string

const (
	ModeCreate  Mode = "CREATE"
	ModeDestroy Mode = "DESTROY"
)

type Args struct {
	Mode       Mode
	Ingress    string // gwi-<X>: decapsulated packets from GWLB arrive here
	Egress     string // gwo-<X>: packets routed here return to GWLB
	EndpointID string // GWLB endpoint ID without the "vpce-" prefix
}

func (a Args) VPCEndpointID() string { return "vpce-" + a.EndpointID }

const maxIfNameLen = 15 // IFNAMSIZ-1

var endpointIDRe = regexp.MustCompile(`^[0-9a-f]{17}$`)

// Parse validates hook arguments, excluding the program name.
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
	if a.Mode != ModeCreate && a.Mode != ModeDestroy {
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
