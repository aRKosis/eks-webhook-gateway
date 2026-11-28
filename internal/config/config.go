// Package config loads runtime configuration from environment variables.
//
// Every value is injected through the pod spec (literal values or the downward API),
// so the binary behaves the same whether it runs as the gwlbtun hook, the
// supervisor, or in tests.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// Environment variable names. Keep these in sync with deploy manifests and docs/architecture.md.
const (
	EnvPodCIDRs       = "EWG_POD_CIDRS"        // required: overlay pod CIDR(s), comma-separated (Cilium cluster-pool)
	EnvReturnCIDRs    = "EWG_RETURN_CIDRS"     // required: CIDR(s) whose replies must go back through GWLB (VPC / control-plane ENI subnets)
	EnvPodIP          = "EWG_POD_IP"           // required: this gateway pod's IP (downward API status.podIP)
	EnvNodeIP         = "EWG_NODE_IP"          // optional: node IP registered as the GWLB target (downward API status.hostIP)
	EnvUplink         = "EWG_UPLINK_INTERFACE" // optional: pod interface toward the Cilium overlay (default eth0)
	EnvRouteTable     = "EWG_ROUTE_TABLE"      // optional: policy routing table for return traffic (default 100)
	EnvTargetGroupARN = "EWG_TARGET_GROUP_ARN" // optional: GWLB target group; empty disables self-registration
)

// Defaults that mirror the original blog post's tunnel-helper.sh.
const (
	DefaultUplink         = "eth0"
	DefaultRouteTable     = 100
	DefaultPodIPRulePrio  = 1000 // "from <pod IP> lookup main": keep the gateway's own traffic (GENEVE, health checks) on main
	DefaultReturnRulePrio = 1110 // "from <pod CIDR> lookup <table>": send webhook replies back into gwo-<X>
)

// Config is the validated runtime configuration.
type Config struct {
	PodCIDRs       []netip.Prefix
	ReturnCIDRs    []netip.Prefix
	PodIP          netip.Addr
	NodeIP         netip.Addr // zero value when unset
	Uplink         string
	RouteTable     int
	PodIPRulePrio  int
	ReturnRulePrio int
	TargetGroupARN string
}

// Load builds a Config from a getenv-style lookup (pass os.Getenv in production,
// a map-backed func in tests). All validation errors are returned together.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Uplink:         DefaultUplink,
		RouteTable:     DefaultRouteTable,
		PodIPRulePrio:  DefaultPodIPRulePrio,
		ReturnRulePrio: DefaultReturnRulePrio,
		TargetGroupARN: strings.TrimSpace(getenv(EnvTargetGroupARN)),
	}
	var errs []error

	var err error
	if c.PodCIDRs, err = parsePrefixes(getenv(EnvPodCIDRs)); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvPodCIDRs, err))
	}
	if c.ReturnCIDRs, err = parsePrefixes(getenv(EnvReturnCIDRs)); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvReturnCIDRs, err))
	}
	if c.PodIP, err = parseAddr(getenv(EnvPodIP), true); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvPodIP, err))
	}
	if c.NodeIP, err = parseAddr(getenv(EnvNodeIP), false); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", EnvNodeIP, err))
	}
	if v := strings.TrimSpace(getenv(EnvUplink)); v != "" {
		c.Uplink = v
	}
	if v := strings.TrimSpace(getenv(EnvRouteTable)); v != "" {
		n, err := strconv.Atoi(v)
		// 0 (unspec), 253 (default), 254 (main), 255 (local) are reserved.
		if err != nil || n <= 0 || n >= 253 && n <= 255 {
			errs = append(errs, fmt.Errorf("%s: %q is not a usable routing table id", EnvRouteTable, v))
		} else {
			c.RouteTable = n
		}
	}

	if c.PodIP.IsValid() && len(c.PodCIDRs) > 0 && !containsAddr(c.PodCIDRs, c.PodIP) {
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
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, errors.New("must not be empty")
	}
	var out []netip.Prefix
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, err
		}
		if !p.Addr().Is4() {
			return nil, fmt.Errorf("%s: only IPv4 is supported for now", p)
		}
		if p != p.Masked() {
			return nil, fmt.Errorf("%s has host bits set (did you mean %s?)", p, p.Masked())
		}
		out = append(out, p)
	}
	return out, nil
}

func parseAddr(v string, required bool) (netip.Addr, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			return netip.Addr{}, errors.New("must not be empty")
		}
		return netip.Addr{}, nil
	}
	a, err := netip.ParseAddr(v)
	if err != nil {
		return netip.Addr{}, err
	}
	if !a.Is4() {
		return netip.Addr{}, fmt.Errorf("%s: only IPv4 is supported for now", a)
	}
	return a, nil
}

func containsAddr(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
