package dataplane

import (
	"fmt"
	"os"

	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

// sysctl names are paths under /proc/sys.
type sysctl interface {
	Set(name, value string) error
}

type procSys struct{}

func (procSys) Set(name, value string) error {
	return os.WriteFile("/proc/sys/"+name, []byte(value), 0o644)
}

func rpFilter(iface string) string { return "net/ipv4/conf/" + iface + "/rp_filter" }

func applySysctls(s sysctl, tun hookargs.Args) error {
	for _, kv := range [][2]string{
		{"net/ipv4/ip_forward", "1"},
		// "all" too: the higher value wins, and even loose mode drops on an interface with no address.
		{rpFilter("all"), "0"},
		{rpFilter(tun.Ingress), "0"},
		{rpFilter(tun.Egress), "0"},
	} {
		if err := s.Set(kv[0], kv[1]); err != nil {
			return fmt.Errorf("set sysctl %s=%s: %w", kv[0], kv[1], err)
		}
	}
	return nil
}
