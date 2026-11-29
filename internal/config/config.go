// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

const (
	EnvPodCIDRs    = "EWG_POD_CIDRS"    // required: overlay pod CIDRs, comma-separated
	EnvSourceCIDRs = "EWG_SOURCE_CIDRS" // sources tunnel traffic may come from; empty allows any
	EnvRouteTable  = "EWG_ROUTE_TABLE"  // routing table for return traffic
	EnvMark        = "EWG_FWMARK"       // mark on tunnel connections and their replies
)

const (
	DefaultRouteTable = 100
	DefaultMark       = 0x40
)

type Config struct {
	PodCIDRs    []netip.Prefix
	SourceCIDRs []netip.Prefix
	RouteTable  int
	Mark        uint32
}

// Load reads and validates configuration, reporting every problem at once.
// Pass os.Getenv, or a fake in tests.
func Load(getenv func(string) string) (Config, error) {
	c := Config{RouteTable: DefaultRouteTable, Mark: DefaultMark}
	var errs []error
	fail := func(name string, err error) { errs = append(errs, fmt.Errorf("%s: %w", name, err)) }

	var err error
	if c.PodCIDRs, err = parsePrefixes(getenv(EnvPodCIDRs)); err != nil {
		fail(EnvPodCIDRs, err)
	} else if len(c.PodCIDRs) == 0 {
		fail(EnvPodCIDRs, errors.New("must not be empty"))
	}
	if c.SourceCIDRs, err = parsePrefixes(getenv(EnvSourceCIDRs)); err != nil {
		fail(EnvSourceCIDRs, err)
	}
	if v := strings.TrimSpace(getenv(EnvRouteTable)); v != "" {
		// 0 and 253-255 are reserved by the kernel.
		if n, err := strconv.Atoi(v); err != nil || n <= 0 || (n >= 253 && n <= 255) {
			fail(EnvRouteTable, fmt.Errorf("%q is not a usable routing table id", v))
		} else {
			c.RouteTable = n
		}
	}
	if v := strings.TrimSpace(getenv(EnvMark)); v != "" {
		if n, err := strconv.ParseUint(v, 0, 32); err != nil || n == 0 {
			fail(EnvMark, fmt.Errorf("%q is not a non-zero 32-bit mark", v))
		} else {
			c.Mark = uint32(n)
		}
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}

// parsePrefixes returns nil for an empty value.
func parsePrefixes(v string) ([]netip.Prefix, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	var out []netip.Prefix
	for _, s := range strings.Split(v, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(s))
		if err != nil {
			return nil, err
		}
		if !p.Addr().Is4() {
			return nil, fmt.Errorf("%s: only IPv4 is supported", p)
		}
		if p != p.Masked() {
			return nil, fmt.Errorf("%s has host bits set (did you mean %s?)", p, p.Masked())
		}
		out = append(out, p)
	}
	return out, nil
}

// parseAddr returns the zero Addr for an empty value.
func parseAddr(v string) (netip.Addr, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return netip.Addr{}, nil
	}
	a, err := netip.ParseAddr(v)
	if err != nil {
		return netip.Addr{}, err
	}
	if !a.Is4() {
		return netip.Addr{}, fmt.Errorf("%s: only IPv4 is supported", a)
	}
	return a, nil
}
