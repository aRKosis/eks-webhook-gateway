package dataplane

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

type fakeSysctl struct {
	values map[string]string
	setErr error
}

func (f fakeSysctl) Set(name, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.values[name] = value
	return nil
}

func TestApplySysctls(t *testing.T) {
	tun := hookargs.Args{Ingress: "gwi-t", Egress: "gwo-t"}
	for _, all := range []string{"0", "1", "2"} {
		t.Run("all="+all, func(t *testing.T) {
			s := fakeSysctl{values: map[string]string{
				"net/ipv4/ip_forward":           "0",
				"net/ipv4/conf/all/rp_filter":   all,
				"net/ipv4/conf/gwi-t/rp_filter": "1",
				"net/ipv4/conf/gwo-t/rp_filter": "2",
				"net/ipv4/conf/eth0/rp_filter":  "1",
			}}
			if err := applySysctls(s, tun); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"net/ipv4/ip_forward":           "1",
				"net/ipv4/conf/all/rp_filter":   "0",
				"net/ipv4/conf/gwi-t/rp_filter": "0",
				"net/ipv4/conf/gwo-t/rp_filter": "0",
				"net/ipv4/conf/eth0/rp_filter":  "1",
			}
			if !reflect.DeepEqual(s.values, want) {
				t.Errorf("sysctls =\n%v\nwant\n%v", s.values, want)
			}
		})
	}
}

func TestApplySysctlsError(t *testing.T) {
	tun := hookargs.Args{Ingress: "gwi-t", Egress: "gwo-t"}
	err := applySysctls(fakeSysctl{setErr: errors.New("read-only")}, tun)
	if err == nil || !strings.Contains(err.Error(), "net/ipv4/ip_forward") || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("got %v", err)
	}
}
