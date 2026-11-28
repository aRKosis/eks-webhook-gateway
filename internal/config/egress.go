package config

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// Dev-only egress mode, which stands in for the GWLB.
const (
	EnvGWLBTargets    = "EWG_GWLB_TARGETS"     // required: gateway IPs, comma-separated
	EnvGWLBEndpointID = "EWG_GWLB_ENDPOINT_ID" // endpoint ID the gateways see
	EnvTunName        = "EWG_TUN_NAME"         // TUN device that takes the pod CIDRs
	EnvTunMTU         = "EWG_TUN_MTU"          // leaves room for GENEVE on a 1500-byte network
)

const (
	DefaultGWLBEndpointID = "0123456789abcdef0"
	DefaultTunName        = "ewg-gwlb0"
	DefaultTunMTU         = 1300
)

type Egress struct {
	PodCIDRs   []netip.Prefix
	Targets    []netip.Addr
	EndpointID uint64 // gwlbtun prints it as %017x
	TunName    string
	TunMTU     int
}

var endpointIDRe = regexp.MustCompile(`^[0-9a-f]{17}$`)

// LoadEgress is Load for the egress command.
func LoadEgress(getenv func(string) string) (Egress, error) {
	c := Egress{TunName: DefaultTunName, TunMTU: DefaultTunMTU}
	var errs []error
	fail := func(name string, err error) { errs = append(errs, fmt.Errorf("%s: %w", name, err)) }

	var err error
	if c.PodCIDRs, err = parsePrefixes(getenv(EnvPodCIDRs)); err != nil {
		fail(EnvPodCIDRs, err)
	}
	targets := strings.TrimSpace(getenv(EnvGWLBTargets))
	if targets == "" {
		fail(EnvGWLBTargets, errors.New("must not be empty"))
	} else {
		for _, s := range strings.Split(targets, ",") {
			a, err := parseAddr(s)
			if err != nil || !a.IsValid() {
				fail(EnvGWLBTargets, fmt.Errorf("%q is not an IPv4 address", strings.TrimSpace(s)))
				continue
			}
			c.Targets = append(c.Targets, a)
		}
	}
	id := strings.TrimSpace(getenv(EnvGWLBEndpointID))
	if id == "" {
		id = DefaultGWLBEndpointID
	}
	if !endpointIDRe.MatchString(id) {
		fail(EnvGWLBEndpointID, fmt.Errorf("must be 17 lowercase hex digits, got %q", id))
	} else if c.EndpointID, err = strconv.ParseUint(id, 16, 64); err != nil {
		// gwlbtun holds the ID in 64 bits, so the first of the 17 digits is always 0.
		fail(EnvGWLBEndpointID, fmt.Errorf("%q does not fit in 64 bits; it must start with 0", id))
	}
	if v := strings.TrimSpace(getenv(EnvTunName)); v != "" {
		if len(v) > 15 || strings.ContainsAny(v, "/ \t\n") {
			fail(EnvTunName, fmt.Errorf("%q is not a usable interface name", v))
		}
		c.TunName = v
	}
	if v := strings.TrimSpace(getenv(EnvTunMTU)); v != "" {
		// 68 is the smallest MTU IPv4 allows.
		if n, err := strconv.Atoi(v); err != nil || n < 68 || n > 65535 {
			fail(EnvTunMTU, fmt.Errorf("%q is not a usable MTU", v))
		} else {
			c.TunMTU = n
		}
	}

	if len(errs) > 0 {
		return Egress{}, errors.Join(errs...)
	}
	return c, nil
}
