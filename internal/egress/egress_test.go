package egress

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/aRKosis/eks-webhook-gateway/internal/geneve"
)

const (
	protoICMP = 1
	protoTCP  = 6
	protoUDP  = 17
)

// ipv4 builds a packet whose payload starts with the two ports.
func ipv4(proto byte, src, dst string, sport, dport uint16, payload string) []byte {
	p := make([]byte, 28, 28+len(payload))
	p[0], p[8], p[9] = 0x45, 64, proto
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

type fakeTUN struct {
	in     chan []byte // packets the kernel routes into the device
	out    chan []byte // packets written back to the kernel
	closed chan struct{}
}

func (f *fakeTUN) Read(b []byte) (int, error) {
	select {
	case p := <-f.in:
		return copy(b, p), nil
	case <-f.closed:
		return 0, os.ErrClosed
	}
}

func (f *fakeTUN) Write(b []byte) (int, error) {
	f.out <- bytes.Clone(b)
	return len(b), nil
}

func (f *fakeTUN) Close() error { close(f.closed); return nil }

type datagram struct {
	data []byte
	addr net.Addr
}

type fakeConn struct {
	net.PacketConn // panics on anything the forwarder shouldn't call
	in             chan datagram
	out            chan datagram
	closed         chan struct{}
}

func (f *fakeConn) ReadFrom(b []byte) (int, net.Addr, error) {
	select {
	case d := <-f.in:
		return copy(b, d.data), d.addr, nil
	case <-f.closed:
		return 0, nil, net.ErrClosed
	}
}

func (f *fakeConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	f.out <- datagram{bytes.Clone(b), addr}
	return len(b), nil
}

func (f *fakeConn) Close() error { close(f.closed); return nil }

const testEndpointID = 0x123456789abcdef0

var testTargets = []netip.Addr{netip.MustParseAddr("10.251.0.3"), netip.MustParseAddr("10.251.0.4")}

// start runs a Forwarder over fakes and stops it when the test ends.
func start(t *testing.T) (*Forwarder, *fakeTUN, *fakeConn) {
	t.Helper()
	tun := &fakeTUN{in: make(chan []byte), out: make(chan []byte, 8), closed: make(chan struct{})}
	conn := &fakeConn{in: make(chan datagram), out: make(chan datagram, 8), closed: make(chan struct{})}
	f := New(tun, conn, testTargets, testEndpointID, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- f.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
		<-tun.closed
		<-conn.closed
	})
	return f, tun, conn
}

func recv[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("timed out")
		panic("unreachable")
	}
}

func udpAddr(ip string, port int) *net.UDPAddr {
	return &net.UDPAddr{IP: netip.MustParseAddr(ip).AsSlice(), Port: port}
}

func TestOutbound(t *testing.T) {
	_, tun, conn := start(t)
	request := ipv4(protoTCP, "10.251.0.2", "10.35.1.9", 40000, 443, "syn")
	reply := ipv4(protoTCP, "10.35.1.9", "10.251.0.2", 443, 40000, "synack")

	tun.in <- request
	first := recv(t, conn.out)
	h, inner, err := geneve.Decode(first.data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !bytes.Equal(inner, request) {
		t.Errorf("inner = %x, want %x", inner, request)
	}
	if h.EndpointID != testEndpointID {
		t.Errorf("endpoint ID = %#x, want %#x", h.EndpointID, uint64(testEndpointID))
	}
	want := udpAddr(testTargets[h.FlowCookie%2].String(), geneve.Port)
	if got, ok := first.addr.(*net.UDPAddr); !ok || !got.IP.Equal(want.IP) || got.Port != want.Port {
		t.Errorf("sent to %v, want %v (cookie %#x)", first.addr, want, h.FlowCookie)
	}

	tun.in <- reply
	second := recv(t, conn.out)
	h2, _, err := geneve.Decode(second.data)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if h2.FlowCookie != h.FlowCookie || second.addr.String() != first.addr.String() {
		t.Errorf("reverse direction got cookie %#x to %v, want %#x to %v", h2.FlowCookie, second.addr, h.FlowCookie, first.addr)
	}
}

func TestOutboundSpreadsFlows(t *testing.T) {
	_, tun, conn := start(t)
	seen := map[string]bool{}
	for port := uint16(40000); port < 40032; port++ {
		tun.in <- ipv4(protoUDP, "10.251.0.2", "10.35.1.9", port, 53, "q")
		seen[recv(t, conn.out).addr.String()] = true
	}
	if len(seen) != len(testTargets) {
		t.Errorf("32 flows reached %v, want both targets", seen)
	}
}

func TestOutboundDropsNonIPv4(t *testing.T) {
	f, tun, conn := start(t)
	ipv6 := append([]byte{0x60}, make([]byte, 47)...)
	good := ipv4(protoICMP, "10.251.0.2", "10.35.1.9", 0x0800, 0, "echo")
	for _, p := range [][]byte{ipv6, {0x45, 0}, good} {
		tun.in <- p
	}
	if _, inner, _ := geneve.Decode(recv(t, conn.out).data); !bytes.Equal(inner, good) {
		t.Errorf("first packet out carried %x, want %x", inner, good)
	}
	if got := f.Stats.NotIPv4.Load(); got != 2 {
		t.Errorf("NotIPv4 = %d, want 2", got)
	}
}

func TestInbound(t *testing.T) {
	f, tun, conn := start(t)
	reply := ipv4(protoTCP, "10.35.1.9", "10.251.0.2", 443, 40000, "synack")
	pkt := geneve.Encode(geneve.Header{EndpointID: testEndpointID, FlowCookie: 1}, reply)

	conn.in <- datagram{pkt, udpAddr("10.251.0.99", geneve.Port)}
	conn.in <- datagram{[]byte("not geneve"), udpAddr("10.251.0.4", geneve.Port)}
	conn.in <- datagram{pkt, udpAddr("10.251.0.4", 12345)}

	if got := recv(t, tun.out); !bytes.Equal(got, reply) {
		t.Errorf("TUN got %x, want %x", got, reply)
	}
	if got := f.Stats.UnknownSource.Load(); got != 1 {
		t.Errorf("UnknownSource = %d, want 1", got)
	}
	if got := f.Stats.Malformed.Load(); got != 1 {
		t.Errorf("Malformed = %d, want 1", got)
	}
	select {
	case p := <-tun.out:
		t.Errorf("TUN got an unexpected packet %x", p)
	default:
	}
}

func TestFlowHash(t *testing.T) {
	base, _ := flowHash(ipv4(protoTCP, "10.0.0.1", "10.0.0.2", 1000, 2000, ""))
	same := [][]byte{
		ipv4(protoTCP, "10.0.0.2", "10.0.0.1", 2000, 1000, "reply"),
	}
	differ := [][]byte{
		ipv4(protoUDP, "10.0.0.1", "10.0.0.2", 1000, 2000, ""),
		ipv4(protoTCP, "10.0.0.1", "10.0.0.3", 1000, 2000, ""),
		ipv4(protoTCP, "10.0.0.1", "10.0.0.2", 1001, 2000, ""),
		ipv4(protoTCP, "10.0.0.1", "10.0.0.2", 2000, 1000, ""),
	}
	for _, p := range same {
		if h, ok := flowHash(p); !ok || h != base {
			t.Errorf("flowHash(%x) = %#x, %v; want %#x", p, h, ok, base)
		}
	}
	for _, p := range differ {
		if h, ok := flowHash(p); !ok || h == base {
			t.Errorf("flowHash(%x) = %#x, %v; want a different hash", p, h, ok)
		}
	}

	// Later fragments carry no ports, so no fragment may use them.
	first := ipv4(protoUDP, "10.0.0.1", "10.0.0.2", 1000, 2000, "")
	first[6] = 0x20 // more fragments
	later := ipv4(protoUDP, "10.0.0.1", "10.0.0.2", 0xdead, 0xbeef, "")
	later[7] = 185
	a, _ := flowHash(first)
	if b, _ := flowHash(later); a != b {
		t.Errorf("fragments hash to %#x and %#x", a, b)
	}
}
