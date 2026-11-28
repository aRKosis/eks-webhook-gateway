package main

import (
	"bytes"
	"context"
	"errors"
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
	validEnv := map[string]string{
		"EWG_POD_CIDRS":    "10.35.0.0/16",
		"EWG_RETURN_CIDRS": "10.251.0.0/16",
		"EWG_POD_IP":       "10.35.4.17",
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
	}{
		{name: "no args", wantCode: 2, wantStderr: "usage:"},
		{name: "unknown", args: []string{"nope"}, wantCode: 2, wantStderr: `unknown command "nope"`},
		{name: "version", args: []string{"version"}, wantStdout: "dev"},
		{name: "help", args: []string{"--help"}, wantStdout: "usage:"},
		{name: "hook bad args", args: []string{"hook", "CREATE"}, env: validEnv, wantCode: 1, wantStderr: "expected 4 arguments"},
		{name: "hook bad env", args: hookArgs("CREATE"), wantCode: 1, wantStderr: "invalid configuration"},
		{name: "hook without dataplane", args: hookArgs("CREATE"), env: validEnv, wantCode: 1, wantStderr: "not implemented"},
		{name: "hook create", args: hookArgs("CREATE"), env: validEnv, dp: &fakeDataplane{}, wantCalls: []string{"setup gwi-a"}},
		{name: "hook destroy", args: hookArgs("DESTROY"), env: validEnv, dp: &fakeDataplane{}, wantCalls: []string{"teardown gwi-a"}},
		{name: "hook failure", args: hookArgs("CREATE"), env: validEnv, dp: &fakeDataplane{err: errors.New("boom")}, wantCode: 1, wantStderr: "boom", wantCalls: []string{"setup gwi-a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			var dp dataplane.Dataplane
			if tt.dp != nil {
				dp = tt.dp
			}
			code := run(t.Context(), tt.args, func(k string) string { return tt.env[k] }, dp, &stdout, &stderr)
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
