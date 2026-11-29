package dataplane

import (
	"fmt"
	"os"
	"strings"

	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

// sysctl names are paths under /proc/sys.
type sysctl interface {
	Get(name string) (string, error)
	Set(name, value string) error
}

type procSys struct{}

func (procSys) Get(name string) (string, error) {
	b, err := os.ReadFile("/proc/sys/" + name) //nolint:gosec // names are fixed or built from validated interface names
	return string(b), err
}

func (procSys) Set(name, value string) error {
	return os.WriteFile("/proc/sys/"+name, []byte(value), 0o644) //nolint:gosec // as Get; sysctl files already exist, so the mode is unused
}

func rpFilter(iface string) string { return "net/ipv4/conf/" + iface + "/rp_filter" }

// applySysctls turns off reverse-path filtering on the tunnel's ingress interface only.
// gwi-<X> receives packets with VPC sources and has no address, which fails even loose
// filtering; gwo-<X> only transmits, so filtering never applies to it. The kernel uses the
// higher of "all" and the interface, so "all" must already be 0 (the CNI must leave it there).
// It is node-wide, so the gateway checks it instead of changing it.
func applySysctls(s sysctl, tun hookargs.Args) error {
	all, err := s.Get(rpFilter("all"))
	if err != nil {
		return fmt.Errorf("read %s: %w", rpFilter("all"), err)
	}
	if all = strings.TrimSpace(all); all != "0" {
		return fmt.Errorf("net.ipv4.conf.all.rp_filter is %s, want 0: it overrides %s's own setting, "+
			"and the gateway won't change it for the whole node", all, tun.Ingress)
	}
	for _, kv := range [][2]string{
		{"net/ipv4/ip_forward", "1"},
		{rpFilter(tun.Ingress), "0"},
	} {
		if err := s.Set(kv[0], kv[1]); err != nil {
			return fmt.Errorf("set sysctl %s=%s: %w", kv[0], kv[1], err)
		}
	}
	return nil
}
