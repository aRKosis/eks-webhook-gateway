package hookargs

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	const id = "0123456789abcdef0"
	tests := []struct {
		name    string
		argv    []string
		want    Args
		wantErr string
	}{
		{
			name: "create",
			argv: []string{"CREATE", "gwi-abc", "gwo-abc", id},
			want: Args{Mode: ModeCreate, Ingress: "gwi-abc", Egress: "gwo-abc", EndpointID: id},
		},
		{
			name: "destroy",
			argv: []string{"DESTROY", "gwi-abc", "gwo-abc", id},
			want: Args{Mode: ModeDestroy, Ingress: "gwi-abc", Egress: "gwo-abc", EndpointID: id},
		},
		{
			name: "tolerates vpce- prefix",
			argv: []string{"CREATE", "gwi-abc", "gwo-abc", "vpce-" + id},
			want: Args{Mode: ModeCreate, Ingress: "gwi-abc", Egress: "gwo-abc", EndpointID: id},
		},
		{name: "too few args", argv: []string{"CREATE", "gwi-abc", "gwo-abc"}, wantErr: "expected 4 arguments"},
		{name: "too many args", argv: []string{"CREATE", "gwi-abc", "gwo-abc", id, "x"}, wantErr: "expected 4 arguments"},
		{name: "bad mode", argv: []string{"create", "gwi-abc", "gwo-abc", id}, wantErr: "mode must be"},
		{name: "ingress wrong prefix", argv: []string{"CREATE", "eth0", "gwo-abc", id}, wantErr: "ingress interface"},
		{name: "egress wrong prefix", argv: []string{"CREATE", "gwi-abc", "gwi-abc", id}, wantErr: "egress interface"},
		{name: "empty suffix", argv: []string{"CREATE", "gwi-", "gwo-", id}, wantErr: "ingress interface"},
		{name: "name too long", argv: []string{"CREATE", "gwi-abcdefghijkl", "gwo-abcdefghijkl", id}, wantErr: "15-byte"},
		{name: "mismatched suffix", argv: []string{"CREATE", "gwi-abc", "gwo-xyz", id}, wantErr: "do not share"},
		{name: "short endpoint id", argv: []string{"CREATE", "gwi-abc", "gwo-abc", "0123"}, wantErr: "17 lowercase hex"},
		{name: "uppercase endpoint id", argv: []string{"CREATE", "gwi-abc", "gwo-abc", strings.ToUpper(id)}, wantErr: "17 lowercase hex"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.argv)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Parse(%q) error = %v, want error containing %q", tt.argv, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tt.argv, err)
			}
			if got != tt.want {
				t.Fatalf("Parse(%q) = %+v, want %+v", tt.argv, got, tt.want)
			}
		})
	}
}

func TestVPCEndpointID(t *testing.T) {
	a := Args{EndpointID: "0123456789abcdef0"}
	if got, want := a.VPCEndpointID(), "vpce-0123456789abcdef0"; got != want {
		t.Fatalf("VPCEndpointID() = %q, want %q", got, want)
	}
}
