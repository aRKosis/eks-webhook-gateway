package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/dataplane"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

type fakeDataplane struct {
	calls []string
	err   error
}

func (f *fakeDataplane) Setup(_ context.Context, _ config.Config, tun hookargs.Args) error {
	f.calls = append(f.calls, "setup "+tun.Ingress)
	return f.err
}

func (f *fakeDataplane) Teardown(_ context.Context, _ config.Config, tun hookargs.Args) error {
	f.calls = append(f.calls, "teardown "+tun.Ingress)
	return f.err
}

func TestRun(t *testing.T) {
	validEnv := map[string]string{"EWG_POD_CIDRS": "10.35.0.0/16"}
	egressEnv := map[string]string{
		"EWG_POD_CIDRS":    "10.35.0.0/16",
		"EWG_GWLB_TARGETS": "10.251.0.3",
	}
	hookArgs := func(mode string) []string {
		return []string{"hook", mode, "gwi-a", "gwo-a", "0123456789abcdef0"}
	}
	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		dp         *fakeDataplane
		wantCode   int
		wantStdout string
		wantStderr string
		wantCalls  []string
		egressErr  error
		wantEgress int // targets the egress function was given
		ingress    func() (int, error)
	}{
		{name: "no args", wantCode: 2, wantStderr: "usage:"},
		{name: "unknown", args: []string{"nope"}, wantCode: 2, wantStderr: `unknown command "nope"`},
		{name: "version", args: []string{"version"}, wantStdout: "dev"},
		{name: "help", args: []string{"--help"}, wantStdout: "ingress"},
		{name: "hook bad args", args: []string{"hook", "CREATE"}, env: validEnv, wantCode: 1, wantStderr: "expected 4 arguments"},
		{name: "hook bad env", args: hookArgs("CREATE"), wantCode: 1, wantStderr: "invalid configuration"},
		{name: "hook create", args: hookArgs("CREATE"), env: validEnv, dp: &fakeDataplane{}, wantCalls: []string{"setup gwi-a"}},
		{name: "hook destroy", args: hookArgs("DESTROY"), env: validEnv, dp: &fakeDataplane{}, wantCalls: []string{"teardown gwi-a"}},
		{name: "hook failure", args: hookArgs("CREATE"), env: validEnv, dp: &fakeDataplane{err: errors.New("boom")}, wantCode: 1, wantStderr: "boom", wantCalls: []string{"setup gwi-a"}},
		{name: "egress bad env", args: []string{"egress"}, env: validEnv, wantCode: 1, wantStderr: "EWG_GWLB_TARGETS"},
		{name: "egress", args: []string{"egress"}, env: egressEnv, wantEgress: 1},
		{name: "egress failure", args: []string{"egress"}, env: egressEnv, egressErr: errors.New("no tun"), wantCode: 1, wantStderr: "no tun", wantEgress: 1},
		{name: "ingress exit status", args: []string{"ingress"}, ingress: func() (int, error) { return 3, nil }, wantCode: 3},
		{name: "ingress failure", args: []string{"ingress"}, ingress: func() (int, error) { return 1, errors.New("no gwlbtun") }, wantCode: 1, wantStderr: "ingress: no gwlbtun"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			dp := dataplane.Dataplane(tt.dp)
			ing := func(context.Context, func(string) string, io.Writer, io.Writer) (int, error) { return tt.ingress() }
			gotEgress := 0
			eg := func(_ context.Context, cfg config.Egress, _ *slog.Logger) error {
				gotEgress = len(cfg.Targets)
				return tt.egressErr
			}
			code := run(t.Context(), tt.args, func(k string) string { return tt.env[k] }, dp, eg, ing, &stdout, &stderr)
			if gotEgress != tt.wantEgress {
				t.Errorf("egress ran with %d targets, want %d", gotEgress, tt.wantEgress)
			}
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr: %s)", code, tt.wantCode, stderr.String())
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
			if tt.dp != nil && strings.Join(tt.dp.calls, ",") != strings.Join(tt.wantCalls, ",") {
				t.Errorf("dataplane calls = %q, want %q", tt.dp.calls, tt.wantCalls)
			}
		})
	}
}
