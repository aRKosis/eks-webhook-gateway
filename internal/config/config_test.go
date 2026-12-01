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
	return map[string]string{EnvPodCIDRs: "10.35.0.0/16"}
}

func TestLoadDefaults(t *testing.T) {
	got, err := Load(env(validEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{
		PodCIDRs:   []netip.Prefix{netip.MustParsePrefix("10.35.0.0/16")},
		RouteTable: 100,
		Mark:       0x40,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	m := validEnv()
	m[EnvPodCIDRs] = "10.35.0.0/16, 10.36.0.0/24"
	m[EnvRouteTable] = "200"
	m[EnvMark] = "0x100"
	m[EnvSourceCIDRs] = "10.251.0.0/24, 10.251.1.0/24"
	got, err := Load(env(m))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.PodCIDRs) != 2 || len(got.SourceCIDRs) != 2 || got.RouteTable != 200 || got.Mark != 0x100 {
		t.Fatalf("overrides not applied: %+v", got)
	}
	m[EnvMark] = "128"
	if got, err = Load(env(m)); err != nil || got.Mark != 128 {
		t.Fatalf("decimal mark: %+v, %v", got, err)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{"missing pod cidrs", func(m map[string]string) { delete(m, EnvPodCIDRs) }, EnvPodCIDRs},
		{"bad cidr", func(m map[string]string) { m[EnvPodCIDRs] = "10.35.0.0/33" }, EnvPodCIDRs},
		{"host bits", func(m map[string]string) { m[EnvPodCIDRs] = "10.35.1.0/16" }, "host bits"},
		{"ipv6 not yet", func(m map[string]string) { m[EnvPodCIDRs] = "fd00::/64" }, "IPv4"},
		{"bad source cidr", func(m map[string]string) { m[EnvSourceCIDRs] = "10.251.0.0" }, EnvSourceCIDRs},
		{"source host bits", func(m map[string]string) { m[EnvSourceCIDRs] = "10.251.0.1/16" }, EnvSourceCIDRs},
		{"reserved table", func(m map[string]string) { m[EnvRouteTable] = "254" }, EnvRouteTable},
		{"non-numeric table", func(m map[string]string) { m[EnvRouteTable] = "main" }, EnvRouteTable},
		{"zero mark", func(m map[string]string) { m[EnvMark] = "0" }, EnvMark},
		{"bad mark", func(m map[string]string) { m[EnvMark] = "0xzz" }, EnvMark},
		{"mark too big", func(m map[string]string) { m[EnvMark] = "0x100000000" }, EnvMark},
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
