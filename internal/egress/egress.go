// Package egress stands in for a Gateway Load Balancer on a dev cluster: it wraps
// packets routed into a TUN device in GENEVE, sends them to gwlbtun, and unwraps
// what gwlbtun sends back.
package egress

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/fnv"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"

	"github.com/aRKosis/eks-webhook-gateway/internal/geneve"
)

const maxPacket = 65535

type Stats struct {
	Sent          atomic.Uint64 // TUN to a target
	Received      atomic.Uint64 // a target to the TUN
	NotIPv4       atomic.Uint64
	UnknownSource atomic.Uint64
	Malformed     atomic.Uint64
	Errors        atomic.Uint64
}

type Forwarder struct {
	Stats Stats

	tun        io.ReadWriteCloser
	conn       net.PacketConn
	targets    []netip.Addr
	endpointID uint64
	log        *slog.Logger
}

func New(tun io.ReadWriteCloser, conn net.PacketConn, targets []netip.Addr, endpointID uint64, log *slog.Logger) *Forwarder {
	return &Forwarder{tun: tun, conn: conn, targets: targets, endpointID: endpointID, log: log}
}

// Run forwards until ctx is done or the TUN or socket fails. It closes both.
func (f *Forwarder) Run(ctx context.Context) error {
	errc := make(chan error, 2)
	go func() { errc <- f.outbound() }()
	go func() { errc <- f.inbound() }()

	var err error
	select {
	case <-ctx.Done():
		defer func() { <-errc }() //nolint:errcheck // the other loop's error, caused by the Close below
	case err = <-errc:
	}
	f.tun.Close()
	f.conn.Close()
	<-errc //nolint:errcheck // as above
	f.log.Info("egress stopped",
		"sent", f.Stats.Sent.Load(), "received", f.Stats.Received.Load(),
		"not_ipv4", f.Stats.NotIPv4.Load(), "unknown_source", f.Stats.UnknownSource.Load(),
		"malformed", f.Stats.Malformed.Load(), "errors", f.Stats.Errors.Load())
	return err
}

func (f *Forwarder) outbound() error {
	buf := make([]byte, maxPacket)
	for {
		n, err := f.tun.Read(buf)
		if err != nil {
			return err
		}
		hash, ok := flowHash(buf[:n])
		if !ok {
			f.Stats.NotIPv4.Add(1)
			continue
		}
		target := f.targets[hash%uint32(len(f.targets))] //nolint:gosec // a handful of targets
		pkt := geneve.Encode(geneve.Header{EndpointID: f.endpointID, FlowCookie: hash}, buf[:n])
		if _, err := f.conn.WriteTo(pkt, net.UDPAddrFromAddrPort(netip.AddrPortFrom(target, geneve.Port))); err != nil {
			f.Stats.Errors.Add(1)
			f.log.Warn("send to target failed", "target", target, "err", err)
			continue
		}
		f.Stats.Sent.Add(1)
	}
}

func (f *Forwarder) inbound() error {
	buf := make([]byte, maxPacket)
	for {
		n, addr, err := f.conn.ReadFrom(buf)
		if err != nil {
			return err
		}
		if !f.isTarget(addr) {
			f.Stats.UnknownSource.Add(1)
			continue
		}
		_, inner, err := geneve.Decode(buf[:n])
		if err != nil {
			f.Stats.Malformed.Add(1)
			f.log.Debug("bad GENEVE from target", "source", addr, "err", err)
			continue
		}
		if _, err := f.tun.Write(inner); err != nil {
			f.Stats.Errors.Add(1)
			f.log.Warn("write to TUN failed", "source", addr, "err", err)
			continue
		}
		f.Stats.Received.Add(1)
	}
}

func (f *Forwarder) isTarget(addr net.Addr) bool {
	u, ok := addr.(*net.UDPAddr)
	if !ok {
		return false
	}
	ip := u.AddrPort().Addr().Unmap()
	for _, t := range f.targets {
		if t == ip {
			return true
		}
	}
	return false
}

// flowHash hashes an IPv4 packet's addresses, protocol and TCP/UDP ports, giving both
// directions of a flow the same value. ok is false if p is not IPv4.
func flowHash(p []byte) (hash uint32, ok bool) {
	if len(p) < 20 || p[0]>>4 != 4 {
		return 0, false
	}
	ihl := int(p[0]&0xf) * 4
	if ihl < 20 || len(p) < ihl {
		return 0, false
	}
	var a, b [6]byte // address, port
	copy(a[:], p[12:16])
	copy(b[:], p[16:20])
	proto := p[9]
	// Only a first fragment has ports, so fragments go by address alone.
	fragment := binary.BigEndian.Uint16(p[6:])&0x3fff != 0
	if (proto == 6 || proto == 17) && !fragment && len(p) >= ihl+4 {
		copy(a[4:], p[ihl:ihl+2])
		copy(b[4:], p[ihl+2:ihl+4])
	}
	if bytes.Compare(a[:], b[:]) > 0 {
		a, b = b, a
	}
	h := fnv.New32a()
	h.Write(a[:])
	h.Write(b[:])
	h.Write([]byte{proto})
	return h.Sum32(), true
}
