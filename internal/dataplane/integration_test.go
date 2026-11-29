//go:build integration

package dataplane

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

var (
	testCfg = config.Config{
		PodCIDRs:   []netip.Prefix{netip.MustParsePrefix("10.35.0.0/16")},
		RouteTable: 100,
		Mark:       0x40,
	}
	tunT = hookargs.Args{Mode: hookargs.ModeCreate, Ingress: "gwi-t", Egress: "gwo-t", EndpointID: "0123456789abcdef0"}
	tunU = hookargs.Args{Mode: hookargs.ModeCreate, Ingress: "gwi-u", Egress: "gwo-u", EndpointID: "0123456789abcdef1"}
)

// in runs fn on a thread moved into ns. Sockets keep the namespace they were made in.
func in(t *testing.T, ns netns.NsHandle, fn func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, err := netns.Get()
	must(t, err)
	defer orig.Close()
	must(t, netns.Set(ns))
	defer func() {
		if err := netns.Set(orig); err != nil {
			panic(err) // the thread can't be reused
		}
	}()
	fn()
}

func newNS(t *testing.T) (netns.NsHandle, *netlink.Handle) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root; run make test-integration")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, err := netns.Get()
	must(t, err)
	defer orig.Close()
	ns, err := netns.New()
	must(t, err)
	if err := netns.Set(orig); err != nil {
		panic(err)
	}
	h, err := netlink.NewHandleAt(ns)
	must(t, err)
	t.Cleanup(func() { h.Close(); ns.Close() })
	// Cilium leaves "all" at 0 on its nodes; the gateway relies on that but never sets it.
	in(t, ns, func() { must(t, os.WriteFile("/proc/sys/"+rpFilter("all"), []byte("0"), 0o644)) })
	return ns, h
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func addDummy(t *testing.T, h *netlink.Handle, names ...string) {
	t.Helper()
	for _, name := range names {
		link := &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: name}}
		must(t, h.LinkAdd(link))
		must(t, h.LinkSetUp(link))
	}
}

// state is everything Setup programs, read back from the kernel in ns.
type state struct {
	Rules   []string // policy rules that look up the table
	Routes  []string // routes in the table
	Chains  []string // our nftables chains, with rule counts
	Tables  []string // every nftables table
	Sysctls map[string]string
}

func readState(t *testing.T, ns netns.NsHandle, h *netlink.Handle, tun hookargs.Args) state {
	t.Helper()
	s := state{Sysctls: map[string]string{}}
	rules, err := h.RuleList(netlink.FAMILY_V4)
	must(t, err)
	for _, r := range rules {
		if r.Table == testCfg.RouteTable {
			mask := uint32(0)
			if r.Mask != nil {
				mask = *r.Mask
			}
			s.Rules = append(s.Rules, fmt.Sprintf("fwmark %#x/%#x lookup %d", r.Mark, mask, r.Table))
		}
	}
	routes, err := h.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Table: testCfg.RouteTable}, netlink.RT_FILTER_TABLE)
	must(t, err)
	for _, r := range routes {
		link, err := h.LinkByIndex(r.LinkIndex)
		must(t, err)
		dst := "default"
		if r.Dst != nil && !r.Dst.IP.IsUnspecified() {
			dst = r.Dst.String()
		}
		s.Routes = append(s.Routes, dst+" dev "+link.Attrs().Name)
	}
	in(t, ns, func() {
		c, err := nftables.New()
		must(t, err)
		tables, err := c.ListTables()
		must(t, err)
		for _, tbl := range tables {
			s.Tables = append(s.Tables, tbl.Name)
		}
		chains, err := c.ListChains()
		must(t, err)
		for _, ch := range chains {
			if ch.Table.Name != tableName {
				continue
			}
			rules, err := c.GetRules(ch.Table, ch)
			must(t, err)
			s.Chains = append(s.Chains, fmt.Sprintf("%s type %s hook %d priority %d rules %d",
				ch.Name, ch.Type, *ch.Hooknum, *ch.Priority, len(rules)))
		}
		for _, name := range []string{"net/ipv4/ip_forward", rpFilter("all"), rpFilter(tun.Ingress), rpFilter(tun.Egress)} {
			b, err := os.ReadFile("/proc/sys/" + name)
			must(t, err)
			s.Sysctls[name] = strings.TrimSpace(string(b))
		}
	})
	return s
}

func setup(t *testing.T, ns netns.NsHandle, tun hookargs.Args) (err error) {
	t.Helper()
	in(t, ns, func() { err = New().Setup(t.Context(), testCfg, tun) })
	return err
}

func teardown(t *testing.T, ns netns.NsHandle, tun hookargs.Args) (err error) {
	t.Helper()
	in(t, ns, func() { err = New().Teardown(t.Context(), testCfg, tun) })
	return err
}

func TestSetupTeardownState(t *testing.T) {
	ns, h := newNS(t)
	addDummy(t, h, tunT.Ingress, tunT.Egress)
	in(t, ns, func() {
		c, err := nftables.New()
		must(t, err)
		c.AddTable(&nftables.Table{Family: nftables.TableFamilyIPv4, Name: "foreign"})
		must(t, c.Flush())
		for _, name := range []string{tunT.Ingress, tunT.Egress} {
			must(t, os.WriteFile("/proc/sys/"+rpFilter(name), []byte("1"), 0o644))
		}
		must(t, os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("0"), 0o644))
	})

	want := state{
		Rules:  []string{"fwmark 0x40/0x40 lookup 100"},
		Routes: []string{"default dev gwo-t"},
		Chains: []string{
			"prerouting type filter hook 0 priority -150 rules 2",
			"forward type filter hook 2 priority 0 rules 2",
			"postrouting type nat hook 4 priority 100 rules 1",
		},
		Tables: []string{"foreign", tableName},
		Sysctls: map[string]string{
			"net/ipv4/ip_forward":           "1",
			"net/ipv4/conf/all/rp_filter":   "0",
			"net/ipv4/conf/gwi-t/rp_filter": "0",
			"net/ipv4/conf/gwo-t/rp_filter": "1", // only transmits, so left alone
		},
	}
	for _, run := range []string{"first", "second"} {
		must(t, setup(t, ns, tunT))
		if got := readState(t, ns, h, tunT); !reflect.DeepEqual(got, want) {
			t.Fatalf("after %s Setup:\n%+v\nwant\n%+v", run, got, want)
		}
	}

	want.Rules, want.Routes, want.Chains, want.Tables = nil, nil, nil, []string{"foreign"}
	for _, run := range []string{"first", "second"} {
		must(t, teardown(t, ns, tunT))
		if got := readState(t, ns, h, tunT); !reflect.DeepEqual(got, want) {
			t.Fatalf("after %s Teardown:\n%+v\nwant\n%+v", run, got, want)
		}
	}

	// gwlbtun removes the interfaces before or after the DESTROY hook.
	must(t, setup(t, ns, tunT))
	for _, name := range []string{tunT.Ingress, tunT.Egress} {
		link, err := h.LinkByName(name)
		must(t, err)
		must(t, h.LinkDel(link))
	}
	must(t, teardown(t, ns, tunT))
	in(t, ns, func() {
		c, err := nftables.New()
		must(t, err)
		tables, err := c.ListTables()
		must(t, err)
		if len(tables) != 1 || tables[0].Name != "foreign" {
			t.Errorf("tables after Teardown without interfaces: %v", tables)
		}
	})
	rules, err := h.RuleList(netlink.FAMILY_V4)
	must(t, err)
	for _, r := range rules {
		if r.Table == testCfg.RouteTable {
			t.Errorf("rule left behind: %v", r)
		}
	}
}

func TestSecondTunnelRejected(t *testing.T) {
	ns, h := newNS(t)
	addDummy(t, h, tunT.Ingress, tunT.Egress, tunU.Ingress, tunU.Egress)
	must(t, setup(t, ns, tunT))
	want := readState(t, ns, h, tunT)
	rpU := func() (v string) {
		in(t, ns, func() {
			b, err := os.ReadFile("/proc/sys/" + rpFilter(tunU.Ingress))
			must(t, err)
			v = string(b)
		})
		return v
	}
	wantRP := rpU()

	err := setup(t, ns, tunU)
	if err == nil || !strings.Contains(err.Error(), "multiple GWLB endpoints are not supported yet") {
		t.Fatalf("second tunnel: err = %v, want a \"not supported\" error", err)
	}
	// gwlbtun runs DESTROY for the rejected tunnel too.
	must(t, teardown(t, ns, tunU))
	if got := readState(t, ns, h, tunT); !reflect.DeepEqual(got, want) {
		t.Errorf("first tunnel changed:\n%+v\nwant\n%+v", got, want)
	}
	if got := rpU(); got != wantRP {
		t.Errorf("rejected tunnel's rp_filter = %q, want it left at %q", got, wantRP)
	}
}

func TestStaleTableReplaced(t *testing.T) {
	ns, h := newNS(t)
	addDummy(t, h, tunT.Ingress, tunT.Egress, tunU.Ingress, tunU.Egress)
	must(t, setup(t, ns, tunT))
	// gwlbtun died without running DESTROY.
	for _, name := range []string{tunT.Ingress, tunT.Egress} {
		link, err := h.LinkByName(name)
		must(t, err)
		must(t, h.LinkDel(link))
	}
	must(t, setup(t, ns, tunU))
	got := readState(t, ns, h, tunU)
	if want := []string{"default dev gwo-u"}; !reflect.DeepEqual(got.Routes, want) {
		t.Errorf("routes = %v, want %v", got.Routes, want)
	}
	if len(got.Rules) != 1 || len(got.Chains) != 3 {
		t.Errorf("rules = %v, chains = %v", got.Rules, got.Chains)
	}
	in(t, ns, func() {
		c, err := nftables.New()
		must(t, err)
		served, err := servedInterface(c)
		must(t, err)
		if served != tunU.Ingress {
			t.Errorf("table serves %q, want %q", served, tunU.Ingress)
		}
	})
}

func openTUN(t *testing.T, ns netns.NsHandle, h *netlink.Handle, name string) *os.File {
	t.Helper()
	var f *os.File
	in(t, ns, func() {
		ifr, err := unix.NewIfreq(name)
		must(t, err)
		fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		must(t, err)
		ifr.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
		must(t, unix.IoctlIfreq(fd, unix.TUNSETIFF, ifr))
		f = os.NewFile(uintptr(fd), "/dev/net/tun")
	})
	t.Cleanup(func() { f.Close() })
	link, err := h.LinkByName(name)
	must(t, err)
	must(t, h.LinkSetUp(link))
	return f
}

// udp4 builds an IPv4/UDP packet with no UDP checksum.
func udp4(src, dst string, sport, dport uint16, payload string) []byte {
	p := make([]byte, 28, 28+len(payload))
	p[0], p[8], p[9] = 0x45, 64, unix.IPPROTO_UDP
	binary.BigEndian.PutUint16(p[2:], uint16(28+len(payload)))
	copy(p[12:], netip.MustParseAddr(src).AsSlice())
	copy(p[16:], netip.MustParseAddr(dst).AsSlice())
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(p[i:]))
	}
	binary.BigEndian.PutUint16(p[10:], ^uint16(sum>>16+sum&0xffff))
	binary.BigEndian.PutUint16(p[20:], sport)
	binary.BigEndian.PutUint16(p[22:], dport)
	binary.BigEndian.PutUint16(p[24:], uint16(8+len(payload)))
	return append(p, payload...)
}

func TestDatapath(t *testing.T) {
	const (
		client  = "10.251.0.3" // the control plane, in the VPC
		gateway = "10.35.1.17"
		pod     = "10.35.1.20"
		outside = "10.99.0.20" // also on the pod's interface, but not in the pod CIDR
	)
	gwNS, gw := newNS(t)
	podNS, podH := newNS(t)
	must(t, gw.LinkAdd(&netlink.Veth{
		LinkAttrs:     netlink.LinkAttrs{Name: "eth0"},
		PeerName:      "eth0",
		PeerNamespace: netlink.NsFd(podNS),
	}))
	for _, a := range []struct {
		h    *netlink.Handle
		addr string
	}{{gw, gateway + "/24"}, {podH, pod + "/24"}, {podH, outside + "/32"}} {
		link, err := a.h.LinkByName("eth0")
		must(t, err)
		addr, err := netlink.ParseAddr(a.addr)
		must(t, err)
		must(t, a.h.AddrAdd(link, addr))
		must(t, a.h.LinkSetUp(link))
	}
	// Like a real pod, the gateway has a default route, so only the filter stops "outside".
	must(t, gw.RouteAdd(&netlink.Route{Gw: net.ParseIP(pod)}))
	gwi := openTUN(t, gwNS, gw, tunT.Ingress)
	gwo := openTUN(t, gwNS, gw, tunT.Egress)

	var server net.PacketConn
	in(t, podNS, func() {
		var err error
		server, err = net.ListenPacket("udp4", ":8080")
		must(t, err)
	})
	defer server.Close()
	type datagram struct{ payload, from string }
	seen := make(chan datagram, 10)
	go func() {
		buf := make([]byte, 2000)
		for {
			n, from, err := server.ReadFrom(buf)
			if err != nil {
				return
			}
			seen <- datagram{string(buf[:n]), from.(*net.UDPAddr).IP.String()}
			_, _ = server.WriteTo(buf[:n], from) // a lost echo fails the test by timing out
		}
	}()

	must(t, setup(t, gwNS, tunT))

	// Written first, so it would reach the server first if it were forwarded.
	_, err := gwi.Write(udp4(client, outside, 40000, 8080, "outside"))
	must(t, err)
	_, err = gwi.Write(udp4(client, pod, 40000, 8080, "ping"))
	must(t, err)

	select {
	case got := <-seen:
		if want := (datagram{"ping", gateway}); got != want {
			t.Errorf("server saw %+v, want %+v", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the packet did not reach the pod")
	}

	must(t, gwo.SetReadDeadline(time.Now().Add(5*time.Second)))
	want := udp4(pod, client, 8080, 40000, "ping")
	buf := make([]byte, 2000)
	for {
		n, err := gwo.Read(buf)
		if err != nil {
			t.Fatalf("no reply on %s: %v", tunT.Egress, err)
		}
		got := buf[:n]
		if got[0]>>4 != 4 || got[9] != unix.IPPROTO_UDP {
			continue // the kernel's own IPv6 chatter
		}
		// The kernel picks the IP ID, DF, TTL and checksums; everything else must match.
		for _, field := range [][2]int{{4, 12}, {26, 28}} {
			if len(got) == len(want) {
				copy(got[field[0]:field[1]], want[field[0]:field[1]])
			}
		}
		if string(got) != string(want) {
			t.Errorf("reply on %s =\n%x\nwant, apart from ID, DF, TTL and checksums,\n%x", tunT.Egress, got, want)
		}
		break
	}

	select {
	case got := <-seen:
		t.Errorf("server saw an unexpected %+v", got)
	default:
	}
}

func TestSetupRefusesNonZeroAll(t *testing.T) {
	ns, h := newNS(t)
	addDummy(t, h, tunT.Ingress, tunT.Egress)
	in(t, ns, func() { must(t, os.WriteFile("/proc/sys/"+rpFilter("all"), []byte("2"), 0o644)) })
	err := setup(t, ns, tunT)
	if err == nil || !strings.Contains(err.Error(), "net.ipv4.conf.all.rp_filter is 2") {
		t.Fatalf("Setup = %v, want an error about net.ipv4.conf.all.rp_filter", err)
	}
	got := readState(t, ns, h, tunT)
	if len(got.Rules)+len(got.Routes)+len(got.Chains) != 0 || got.Sysctls[rpFilter("all")] != "2" {
		t.Errorf("Setup changed state despite the error: %+v", got)
	}
}

func TestSetupNeedsIngressLink(t *testing.T) {
	ns, h := newNS(t)
	addDummy(t, h, tunT.Egress)
	if err := setup(t, ns, tunT); err == nil || !strings.Contains(err.Error(), tunT.Ingress) {
		t.Fatalf("Setup = %v, want an error naming %s", err, tunT.Ingress)
	}
}
