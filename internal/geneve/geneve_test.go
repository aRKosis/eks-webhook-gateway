package geneve

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// From gwlbtun tests/lib/geneve.py:
// gwlb_packet(0x0123456789abcdef0, ipv4(udp(40000, 8080, b"ping"), src="10.251.0.2", dst="10.35.1.9"),
// cookie=0xdeadbeef, attachment=0x1122334455667788)
const (
	fixtureInner  = "4500002000010000401164a40afb00020a2301099c401f90000c000070696e67"
	fixtureHeader = "0800080000000000" + "01080102123456789abcdef0" + "010802021122334455667788" + "01080301deadbeef"
)

var fixtureFields = Header{EndpointID: 0x123456789abcdef0, AttachmentID: 0x1122334455667788, FlowCookie: 0xdeadbeef}

func TestEncodeMatchesGwlbtun(t *testing.T) {
	inner := unhex(t, fixtureInner)
	if got, want := Encode(fixtureFields, inner), unhex(t, fixtureHeader+fixtureInner); !bytes.Equal(got, want) {
		t.Fatalf("Encode() =\n%x\nwant\n%x", got, want)
	}
}

func TestDecode(t *testing.T) {
	unknown := "ffff8001cafef00d" // another class, critical bit set, 4 data bytes
	tests := []struct {
		name string
		in   string
	}{
		{"gwlbtun fixture", fixtureHeader + fixtureInner},
		{"unknown option first", "0a000800" + "00000000" + unknown + fixtureHeader[16:] + fixtureInner},
		{"unknown option last", "0a000800" + "00000000" + fixtureHeader[16:] + unknown + fixtureInner},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, inner, err := Decode(unhex(t, tt.in))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if h != fixtureFields {
				t.Errorf("header = %+v, want %+v", h, fixtureFields)
			}
			if want := unhex(t, fixtureInner); !bytes.Equal(inner, want) {
				t.Errorf("inner = %x, want %x", inner, want)
			}
		})
	}
}

func TestRoundTrip(t *testing.T) {
	want := Header{EndpointID: 1, AttachmentID: 1<<64 - 1, FlowCookie: 7}
	for _, inner := range [][]byte{nil, {0x45}, bytes.Repeat([]byte{0xab}, 1300)} {
		h, got, err := Decode(Encode(want, inner))
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		if h != want || !bytes.Equal(got, inner) {
			t.Errorf("round trip of %d bytes: got %+v and %d bytes", len(inner), h, len(got))
		}
	}
}

func TestDecodeErrors(t *testing.T) {
	opts := fixtureHeader[16:]
	tests := []struct {
		name    string
		in      string
		wantErr string
	}{
		{"empty", "", "short"},
		{"short base header", "08000800000000", "short"},
		{"version 1", "48000800" + "00000000" + opts, "version"},
		{"ethernet inner", "08006558" + "00000000" + opts, "protocol"},
		{"ipv6 inner", "080086dd" + "00000000" + opts, "protocol"},
		{"options past end", "09000800" + "00000000" + opts, "options"},
		{"option data past options", "02000800" + "00000000" + "01080102" + "12345678", "option"},
		{"no options", "00000800" + "00000000" + fixtureInner, "missing"},
		{"no flow cookie", "06000800" + "00000000" + opts[:48], "missing"},
		{"wrong class", "08000800" + "00000000" + strings.ReplaceAll(opts, "0108", "0109"), "missing"},
		{"endpoint id wrong size", "07000800" + "00000000" + "0108010112345678" + opts[24:], "missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := Decode(unhex(t, tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Decode() error = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
