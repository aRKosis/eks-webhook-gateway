package dataplane

import (
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

type fakeSysctl struct {
	values map[string]string
	setErr error
}

func (f fakeSysctl) Get(name string) (string, error) {
	v, ok := f.values[name]
	if !ok {
		return "", errors.New("no such sysctl")
	}
	return v + "\n", nil
}

func (f fakeSysctl) Set(name, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.values[name] = value
	return nil
}

var tun1 = hookargs.Args{Ingress: "gwi-t", Egress: "gwo-t"}

func node(all string) map[string]string {
	return map[string]string{
		"net/ipv4/ip_forward":           "0",
		"net/ipv4/conf/all/rp_filter":   all,
		"net/ipv4/conf/gwi-t/rp_filter": "1",
		"net/ipv4/conf/gwo-t/rp_filter": "1",
		"net/ipv4/conf/eth0/rp_filter":  "2",
	}
}

// Only gwi-<X> receives packets with VPC sources; gwo-<X> only transmits.
func TestApplySysctlsTouchesOnlyIngress(t *testing.T) {
	s := fakeSysctl{values: node("0")}
	if err := applySysctls(s, tun1); err != nil {
		t.Fatal(err)
	}
	want := node("0")
	want["net/ipv4/ip_forward"] = "1"
	want["net/ipv4/conf/gwi-t/rp_filter"] = "0"
	if !reflect.DeepEqual(s.values, want) {
		t.Errorf("sysctls =\n%v\nwant\n%v", s.values, want)
	}
}

// The kernel applies the higher of "all" and the interface, so gwi-<X>=0 only works if "all" is 0.
// The gateway won't change a node-wide setting, so it refuses and changes nothing.
func TestApplySysctlsNeedsAllZero(t *testing.T) {
	for _, all := range []string{"1", "2"} {
		t.Run("all="+all, func(t *testing.T) {
			s := fakeSysctl{values: node(all)}
			err := applySysctls(s, tun1)
			if err == nil || !strings.Contains(err.Error(), "net.ipv4.conf.all.rp_filter is "+all) {
				t.Fatalf("applySysctls = %v, want an error about net.ipv4.conf.all.rp_filter", err)
			}
			if !maps.Equal(s.values, node(all)) {
				t.Errorf("sysctls changed despite the error:\n%v", s.values)
			}
		})
	}
}

func TestApplySysctlsErrors(t *testing.T) {
	err := applySysctls(fakeSysctl{values: node("0"), setErr: errors.New("read-only")}, tun1)
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("set error: got %v", err)
	}
	err = applySysctls(fakeSysctl{values: map[string]string{}}, tun1)
	if err == nil || !strings.Contains(err.Error(), "net/ipv4/conf/all/rp_filter") {
		t.Errorf("unreadable all: got %v", err)
	}
}
