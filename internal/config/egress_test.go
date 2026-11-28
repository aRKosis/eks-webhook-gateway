package config

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func validEgressEnv() map[string]string {
	return map[string]string{
		EnvPodCIDRs:    "10.35.0.0/16",
		EnvGWLBTargets: "10.251.0.3",
	}
}

func TestLoadEgressDefaults(t *testing.T) {
	got, err := LoadEgress(env(validEgressEnv()))
	if err != nil {
		t.Fatalf("LoadEgress: %v", err)
	}
	want := Egress{
		PodCIDRs:   []netip.Prefix{netip.MustParsePrefix("10.35.0.0/16")},
		Targets:    []netip.Addr{netip.MustParseAddr("10.251.0.3")},
		EndpointID: 0x123456789abcdef0,
		TunName:    "ewg-gwlb0",
		TunMTU:     1300,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadEgress() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadEgressOverrides(t *testing.T) {
	m := validEgressEnv()
	m[EnvGWLBTargets] = "10.251.0.3, 10.251.0.4"
	m[EnvGWLBEndpointID] = "000000000000000ff"
	m[EnvTunName] = "tun7"
	m[EnvTunMTU] = "1400"
	got, err := LoadEgress(env(m))
	if err != nil {
		t.Fatalf("LoadEgress: %v", err)
	}
	if len(got.Targets) != 2 || got.EndpointID != 0xff || got.TunName != "tun7" || got.TunMTU != 1400 {
		t.Fatalf("overrides not applied: %+v", got)
	}
}

func TestLoadEgressErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{"missing pod cidrs", func(m map[string]string) { delete(m, EnvPodCIDRs) }, EnvPodCIDRs},
		{"missing targets", func(m map[string]string) { delete(m, EnvGWLBTargets) }, EnvGWLBTargets},
		{"bad target", func(m map[string]string) { m[EnvGWLBTargets] = "10.251.0.3,gateway" }, EnvGWLBTargets},
		{"target with port", func(m map[string]string) { m[EnvGWLBTargets] = "10.251.0.3:6081" }, EnvGWLBTargets},
		{"ipv6 target", func(m map[string]string) { m[EnvGWLBTargets] = "fd00::1" }, "IPv4"},
		{"short endpoint id", func(m map[string]string) { m[EnvGWLBEndpointID] = "abc" }, "17 lowercase hex"},
		{"uppercase endpoint id", func(m map[string]string) { m[EnvGWLBEndpointID] = "0123456789ABCDEF0" }, "17 lowercase hex"},
		{"endpoint id over 64 bits", func(m map[string]string) { m[EnvGWLBEndpointID] = "10000000000000000" }, "64 bits"},
		{"long tun name", func(m map[string]string) { m[EnvTunName] = "ewg-gwlb-0123456" }, EnvTunName},
		{"tun name with slash", func(m map[string]string) { m[EnvTunName] = "a/b" }, EnvTunName},
		{"non-numeric mtu", func(m map[string]string) { m[EnvTunMTU] = "big" }, EnvTunMTU},
		{"tiny mtu", func(m map[string]string) { m[EnvTunMTU] = "67" }, EnvTunMTU},
		{"huge mtu", func(m map[string]string) { m[EnvTunMTU] = "65536" }, EnvTunMTU},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validEgressEnv()
			tt.mutate(m)
			_, err := LoadEgress(env(m))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("LoadEgress() error = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadEgressReportsAllErrors(t *testing.T) {
	_, err := LoadEgress(env(nil))
	if err == nil || !strings.Contains(err.Error(), EnvPodCIDRs) || !strings.Contains(err.Error(), EnvGWLBTargets) {
		t.Fatalf("LoadEgress() error = %v, want both missing variables", err)
	}
}
