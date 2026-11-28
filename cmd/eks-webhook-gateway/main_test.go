package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRealMain(t *testing.T) {
	validEnv := map[string]string{
		"EWG_POD_CIDRS":    "10.35.0.0/16",
		"EWG_RETURN_CIDRS": "10.251.0.0/16",
		"EWG_POD_IP":       "10.35.4.17",
	}
	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no args", args: nil, wantCode: 2, wantStderr: "usage:"},
		{name: "unknown", args: []string{"nope"}, wantCode: 2, wantStderr: `unknown command "nope"`},
		{name: "version", args: []string{"version"}, wantCode: 0, wantStdout: "dev"},
		{name: "help", args: []string{"--help"}, wantCode: 0, wantStdout: "usage:"},
		{name: "hook bad args", args: []string{"hook", "CREATE"}, env: validEnv, wantCode: 2, wantStderr: "expected 4 arguments"},
		{name: "hook bad env", args: []string{"hook", "CREATE", "gwi-a", "gwo-a", "0123456789abcdef0"}, env: map[string]string{}, wantCode: 2, wantStderr: "invalid configuration"},
		// Flip this case to wantCode 0 once M4 wires a real Applier (use a fake Applier in this test).
		{name: "hook not implemented", args: []string{"hook", "CREATE", "gwi-a", "gwo-a", "0123456789abcdef0"}, env: validEnv, wantCode: 1, wantStderr: "not implemented"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			getenv := func(k string) string { return tt.env[k] }
			code := realMain(context.Background(), tt.args, getenv, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr: %s)", code, tt.wantCode, stderr.String())
			}
			if tt.wantStdout != "" && !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}
