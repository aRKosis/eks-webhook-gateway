//go:build integration

package egress

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/geneve"
)

// in runs fn on a thread moved into ns. Sockets keep the namespace they were made in.
func in(t *testing.T, ns netns.NsHandle, fn func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	defer orig.Close()
	if err := netns.Set(ns); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := netns.Set(orig); err != nil {
			panic(err) // the thread can't be reused
		}
	}()
	fn()
}

// newNS returns a namespace holding one end of a veth pair, and a handle to configure it.
func newNS(t *testing.T) (netns.NsHandle, *netlink.Handle) {
	t.Helper()
	var ns netns.NsHandle
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	defer orig.Close()
	if ns, err = netns.New(); err != nil {
		t.Fatal(err)
	}
	if err := netns.Set(orig); err != nil {
		panic(err)
	}
	h, err := netlink.NewHandleAt(ns)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(); ns.Close() })
	return ns, h
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestEgressThroughKernel(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root; run make test-integration")
	}
	const (
		addrA, addrB = "10.251.0.1", "10.251.0.2"
		pod          = "10.35.1.9"
		tunName      = "ewg-test0"
	)
	podCIDR := netip.MustParsePrefix("10.35.0.0/16")

	nsA, hA := newNS(t)
	nsB, hB := newNS(t)
	must(t, hA.LinkAdd(&netlink.Veth{
		LinkAttrs:     netlink.LinkAttrs{Name: "veth0"},
		PeerName:      "veth0",
		PeerNamespace: netlink.NsFd(nsB),
	}))
	for h, addr := range map[*netlink.Handle]string{hA: addrA, hB: addrB} {
		link, err := h.LinkByName("veth0")
		must(t, err)
		a, err := netlink.ParseAddr(addr + "/24")
		must(t, err)
		must(t, h.AddrAdd(link, a))
		must(t, h.LinkSetUp(link))
	}

	var gateway, client net.PacketConn
	in(t, nsB, func() {
		var err error
		gateway, err = net.ListenPacket("udp4", addrB+":6081")
		must(t, err)
	})
	defer gateway.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // never unlocked, so the thread dies in nsA
		if err := netns.Set(nsA); err != nil {
			done <- err
			return
		}
		done <- Run(ctx, config.Egress{
			Targets:    []netip.Addr{netip.MustParseAddr(addrB)},
			EndpointID: testEndpointID,
			TunName:    tunName,
			TunMTU:     1300,
		}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	}()

	routed := func() bool {
		routes, err := hA.RouteGet(net.ParseIP(pod))
		if err != nil || len(routes) == 0 {
			return false
		}
		link, err := hA.LinkByIndex(routes[0].LinkIndex)
		return err == nil && link.Attrs().Name == tunName
	}
	var tun netlink.Link
	waitFor(t, "the TUN device", done, func() bool {
		var err error
		tun, err = hA.LinkByName(tunName)
		return err == nil && tun.Attrs().Flags&net.FlagUp != 0
	})
	if routed() {
		t.Fatal("egress added a route; routing is the dev scripts' job")
	}
	must(t, hA.RouteAdd(&netlink.Route{LinkIndex: tun.Attrs().Index, Scope: netlink.SCOPE_LINK, Dst: &net.IPNet{
		IP: podCIDR.Addr().AsSlice(), Mask: net.CIDRMask(podCIDR.Bits(), 32),
	}}))

	in(t, nsA, func() {
		var err error
		client, err = net.ListenPacket("udp4", addrA+":40000")
		must(t, err)
	})
	defer client.Close()
	deadline := time.Now().Add(5 * time.Second)
	must(t, gateway.SetReadDeadline(deadline))
	must(t, client.SetReadDeadline(deadline))

	_, err := client.WriteTo([]byte("ping"), &net.UDPAddr{IP: net.ParseIP(pod), Port: 8080})
	must(t, err)
	buf := make([]byte, 2000)
	n, from, err := gateway.ReadFrom(buf)
	must(t, err)
	if got := from.String(); got != addrA+":6081" {
		t.Errorf("GENEVE came from %s, want %s:6081", got, addrA)
	}
	h, inner, err := geneve.Decode(buf[:n])
	must(t, err)
	if h.EndpointID != testEndpointID {
		t.Errorf("endpoint ID = %#x, want %#x", h.EndpointID, uint64(testEndpointID))
	}
	// The kernel picks the IP ID, DF and checksums; everything else must match.
	want := ipv4(protoUDP, addrA, pod, 40000, 8080, "ping")
	for _, field := range [][2]int{{4, 8}, {10, 12}, {26, 28}} {
		if len(inner) == len(want) {
			copy(inner[field[0]:field[1]], want[field[0]:field[1]])
		}
	}
	if string(inner) != string(want) {
		t.Errorf("inner packet =\n%x\nwant, apart from ID, DF and checksums,\n%x", inner, want)
	}

	reply := ipv4(protoUDP, pod, addrA, 8080, 40000, "pong")
	_, err = gateway.WriteTo(geneve.Encode(h, reply), &net.UDPAddr{IP: net.ParseIP(addrA), Port: 6081})
	must(t, err)
	n, from, err = client.ReadFrom(buf)
	must(t, err)
	if got := string(buf[:n]); got != "pong" || from.String() != pod+":8080" {
		t.Errorf("client got %q from %s, want %q from %s:8080", got, from, "pong", pod)
	}

	cancel()
	if err := <-done; err != nil {
		t.Errorf("Run: %v", err)
	}
	waitFor(t, "the device to go", nil, func() bool {
		_, err := hA.LinkByName(tunName)
		return err != nil
	})
	routes, err := hA.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Dst: &net.IPNet{
		IP: podCIDR.Addr().AsSlice(), Mask: net.CIDRMask(podCIDR.Bits(), 32),
	}}, netlink.RT_FILTER_DST)
	must(t, err)
	if len(routes) != 0 {
		t.Errorf("routes left behind: %v", routes)
	}
}

// waitFor polls cond, failing early if Run returns on done.
func waitFor(t *testing.T, what string, done <-chan error, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("Run returned while waiting for %s: %v", what, err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
