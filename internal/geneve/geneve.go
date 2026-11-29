// Package geneve encodes and decodes GENEVE (RFC 8926) as AWS Gateway Load Balancer
// speaks it: inner IPv4 without Ethernet, and three options in class 0x0108.
//
// Ported from tests/lib/geneve.py in aws-gateway-load-balancer-tunnel-handler (gwlbtun).
// Copyright Amazon.com, Inc. or its affiliates. SPDX-License-Identifier: MIT-0
package geneve

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	Port = 6081

	baseLen     = 8
	headerLen   = baseLen + 12 + 12 + 8
	protoIPv4   = 0x0800
	gwlbClass   = 0x0108
	optEndpoint = 1
	optAttach   = 2
	optCookie   = 3
)

// Header holds GWLB's options. EndpointID is the hex part of "vpce-<id>".
type Header struct {
	EndpointID   uint64
	AttachmentID uint64
	FlowCookie   uint32
}

// Encode returns inner, an IPv4 packet, with the GENEVE header in front.
func Encode(h Header, inner []byte) []byte {
	b := make([]byte, headerLen, headerLen+len(inner))
	b[0] = (headerLen - baseLen) / 4
	binary.BigEndian.PutUint16(b[2:], protoIPv4)
	putOption(b[8:], optEndpoint, 2)
	binary.BigEndian.PutUint64(b[12:], h.EndpointID)
	putOption(b[20:], optAttach, 2)
	binary.BigEndian.PutUint64(b[24:], h.AttachmentID)
	putOption(b[32:], optCookie, 1)
	binary.BigEndian.PutUint32(b[36:], h.FlowCookie)
	return append(b, inner...)
}

func putOption(b []byte, typ, words byte) {
	binary.BigEndian.PutUint16(b, gwlbClass)
	b[2], b[3] = typ, words
}

// Decode splits a GENEVE packet into GWLB's options and the inner IPv4 packet, which
// aliases b. Like gwlbtun, it requires all three options and skips any others.
func Decode(b []byte) (Header, []byte, error) {
	if len(b) < baseLen {
		return Header{}, nil, fmt.Errorf("short packet: %d bytes", len(b))
	}
	if v := b[0] >> 6; v != 0 {
		return Header{}, nil, fmt.Errorf("unsupported version %d", v)
	}
	if p := binary.BigEndian.Uint16(b[2:]); p != protoIPv4 {
		return Header{}, nil, fmt.Errorf("unsupported protocol type %#04x", p)
	}
	end := baseLen + int(b[0]&0x3f)*4
	if end > len(b) {
		return Header{}, nil, fmt.Errorf("options need %d bytes, packet has %d", end, len(b))
	}
	var h Header
	var seen [4]bool
	for off := baseLen; off < end; {
		data := b[off+4 : end]
		if n := int(b[off+3]&0x1f) * 4; n > len(data) {
			return Header{}, nil, fmt.Errorf("option at byte %d overruns the header", off)
		} else {
			data = data[:n]
		}
		if binary.BigEndian.Uint16(b[off:]) == gwlbClass {
			switch typ := b[off+2]; {
			case typ == optEndpoint && len(data) == 8:
				h.EndpointID, seen[typ] = binary.BigEndian.Uint64(data), true
			case typ == optAttach && len(data) == 8:
				h.AttachmentID, seen[typ] = binary.BigEndian.Uint64(data), true
			case typ == optCookie && len(data) == 4:
				h.FlowCookie, seen[typ] = binary.BigEndian.Uint32(data), true
			}
		}
		off += 4 + len(data)
	}
	if !seen[optEndpoint] || !seen[optAttach] || !seen[optCookie] {
		return Header{}, nil, errors.New("missing GWLB options")
	}
	return h, b[end:], nil
}
