package config

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{
		EnvPodCIDRs:    "10.35.0.0/16",
		EnvReturnCIDRs: "10.251.0.0/16",
		EnvPodIP:       "10.35.4.17",
	}
}

func TestLoadDefaults(t *testing.T) {
	got, err := Load(env(validEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{
		PodCIDRs:       []netip.Prefix{netip.MustParsePrefix("10.35.0.0/16")},
		ReturnCIDRs:    []netip.Prefix{netip.MustParsePrefix("10.251.0.0/16")},
		PodIP:          netip.MustParseAddr("10.35.4.17"),
		Uplink:         "eth0",
		RouteTable:     100,
		PodIPRulePrio:  1000,
		ReturnRulePrio: 1110,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	m := validEnv()
	m[EnvReturnCIDRs] = "10.251.0.0/16, 10.252.0.0/24"
	m[EnvNodeIP] = "10.251.3.4"
	m[EnvUplink] = "ens5"
	m[EnvRouteTable] = "200"
	m[EnvTargetGroupARN] = "arn:aws:elasticloadbalancing:us-east-1:111122223333:targetgroup/gwlb/abc"
	got, err := Load(env(m))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.ReturnCIDRs) != 2 || got.Uplink != "ens5" || got.RouteTable != 200 ||
		got.NodeIP != netip.MustParseAddr("10.251.3.4") || got.TargetGroupARN == "" {
		t.Fatalf("overrides not applied: %+v", got)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{"missing pod cidrs", func(m map[string]string) { delete(m, EnvPodCIDRs) }, EnvPodCIDRs},
		{"missing return cidrs", func(m map[string]string) { delete(m, EnvReturnCIDRs) }, EnvReturnCIDRs},
		{"missing pod ip", func(m map[string]string) { delete(m, EnvPodIP) }, EnvPodIP},
		{"bad cidr", func(m map[string]string) { m[EnvPodCIDRs] = "10.35.0.0/33" }, EnvPodCIDRs},
		{"host bits", func(m map[string]string) { m[EnvPodCIDRs] = "10.35.1.0/16" }, "host bits"},
		{"ipv6 not yet", func(m map[string]string) { m[EnvReturnCIDRs] = "fd00::/64" }, "IPv4"},
		{"pod ip outside pod cidr", func(m map[string]string) { m[EnvPodIP] = "10.99.0.1" }, "not inside"},
		{"overlap", func(m map[string]string) { m[EnvReturnCIDRs] = "10.35.128.0/17" }, "overlaps"},
		{"reserved table", func(m map[string]string) { m[EnvRouteTable] = "254" }, EnvRouteTable},
		{"non-numeric table", func(m map[string]string) { m[EnvRouteTable] = "main" }, EnvRouteTable},
		{"tg without node ip", func(m map[string]string) { m[EnvTargetGroupARN] = "arn:x" }, EnvNodeIP},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validEnv()
			tt.mutate(m)
			_, err := Load(env(m))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
