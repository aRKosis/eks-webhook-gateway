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
	EnvPodCIDRs       = "EWG_POD_CIDRS"        // required: overlay pod CIDRs, comma-separated
	EnvReturnCIDRs    = "EWG_RETURN_CIDRS"     // required: CIDRs whose replies go back through GWLB
	EnvPodIP          = "EWG_POD_IP"           // required: this pod's IP
	EnvNodeIP         = "EWG_NODE_IP"          // node IP to register as the GWLB target
	EnvUplink         = "EWG_UPLINK_INTERFACE" // interface toward the overlay
	EnvRouteTable     = "EWG_ROUTE_TABLE"      // routing table for return traffic
	EnvTargetGroupARN = "EWG_TARGET_GROUP_ARN" // empty disables self-registration
)

const (
	DefaultUplink     = "eth0"
	DefaultRouteTable = 100
)

type Config struct {
	PodCIDRs       []netip.Prefix
	ReturnCIDRs    []netip.Prefix
	PodIP          netip.Addr
	NodeIP         netip.Addr // zero when unset
	Uplink         string
	RouteTable     int
	TargetGroupARN string
}

// Load reads and validates configuration, reporting every problem at once.
// Pass os.Getenv, or a fake in tests.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Uplink:         DefaultUplink,
		RouteTable:     DefaultRouteTable,
		TargetGroupARN: strings.TrimSpace(getenv(EnvTargetGroupARN)),
	}
	var errs []error
	fail := func(name string, err error) { errs = append(errs, fmt.Errorf("%s: %w", name, err)) }

	var err error
	if c.PodCIDRs, err = parsePrefixes(getenv(EnvPodCIDRs)); err != nil {
		fail(EnvPodCIDRs, err)
	}
	if c.ReturnCIDRs, err = parsePrefixes(getenv(EnvReturnCIDRs)); err != nil {
		fail(EnvReturnCIDRs, err)
	}
	if c.PodIP, err = parseAddr(getenv(EnvPodIP)); err != nil {
		fail(EnvPodIP, err)
	} else if !c.PodIP.IsValid() {
		fail(EnvPodIP, errors.New("must not be empty"))
	}
	if c.NodeIP, err = parseAddr(getenv(EnvNodeIP)); err != nil {
		fail(EnvNodeIP, err)
	}
	if v := strings.TrimSpace(getenv(EnvUplink)); v != "" {
		c.Uplink = v
	}
	if v := strings.TrimSpace(getenv(EnvRouteTable)); v != "" {
		// 0 and 253-255 are reserved by the kernel.
		if n, err := strconv.Atoi(v); err != nil || n <= 0 || (n >= 253 && n <= 255) {
			fail(EnvRouteTable, fmt.Errorf("%q is not a usable routing table id", v))
		} else {
			c.RouteTable = n
		}
	}

	if c.PodIP.IsValid() && len(c.PodCIDRs) > 0 && !contains(c.PodCIDRs, c.PodIP) {
		errs = append(errs, fmt.Errorf("%s %s is not inside %s", EnvPodIP, c.PodIP, EnvPodCIDRs))
	}
	for _, r := range c.ReturnCIDRs {
		for _, p := range c.PodCIDRs {
			if r.Overlaps(p) {
				errs = append(errs, fmt.Errorf("return CIDR %s overlaps pod CIDR %s", r, p))
			}
		}
	}
	if c.TargetGroupARN != "" && !c.NodeIP.IsValid() {
		errs = append(errs, fmt.Errorf("%s is required when %s is set", EnvNodeIP, EnvTargetGroupARN))
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}

func parsePrefixes(v string) ([]netip.Prefix, error) {
	if strings.TrimSpace(v) == "" {
		return nil, errors.New("must not be empty")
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

func contains(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
