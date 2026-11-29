// Package ingress runs gwlbtun with this binary as its hook.
package ingress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"

	"go.yaml.in/yaml/v3"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
)

const gwlbtun = "/usr/local/bin/gwlbtun"

// ConfigPath is where the gwlbtun configuration file must be mounted.
const ConfigPath = "/etc/gwlbtun/gwlbtun.yaml"

// managedKeys are gwlbtun options a user may not set, and why.
var managedKeys = []struct{ key, why string }{
	{"cmdnew", "the gateway sets the hooks"},
	{"cmddel", "the gateway sets the hooks"},
	{"interface", "the gateway receives on all interfaces"},
	{"config", "command line only"},
	{"show-config", "command line only"},
	{"help", "command line only"},
}

// Command is exec.Command, or a fake in tests.
type Command func(name string, args ...string) *exec.Cmd

// Run starts gwlbtun with the configuration file at configPath and returns its exit status.
// self is this binary's path. When ctx is done it sends SIGTERM and waits, so gwlbtun can
// run its DESTROY hooks.
func Run(ctx context.Context, getenv func(string) string, self, configPath string, command Command, stdout, stderr io.Writer) (int, error) {
	// The hook would only fail later, where gwlbtun hides its output.
	if _, err := config.Load(getenv); err != nil {
		return 1, fmt.Errorf("invalid configuration:\n%w", err)
	}
	safe, err := withoutManagedKeys(configPath, stderr)
	if err != nil {
		return 1, err
	}
	defer os.Remove(safe)

	hook := self + " hook" // gwlbtun appends the arguments
	// The command line overrides the file, so these hooks win even if one slipped through.
	cmd := command(gwlbtun, "-f", safe, "-c", hook, "-r", hook)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return 1, fmt.Errorf("start gwlbtun: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err = <-exited:
	case <-ctx.Done():
		_ = cmd.Process.Signal(syscall.SIGTERM) // fails only if gwlbtun already exited, and Wait still returns
		err = <-exited
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 1, fmt.Errorf("gwlbtun: %w", err)
	}
	return 0, nil
}

// withoutManagedKeys copies the gwlbtun configuration at path, minus managedKeys, to a
// private file and returns its name. It warns on warn about each key it drops.
func withoutManagedKeys(path string, warn io.Writer) (string, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // ConfigPath, a constant
	if err != nil {
		return "", fmt.Errorf("read gwlbtun configuration: %w (it must be mounted, normally from the chart's ConfigMap)", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return "", fmt.Errorf("gwlbtun configuration %s must be a mapping of option names to values: %w", path, err)
	}
	if len(cfg) == 0 {
		return "", fmt.Errorf("gwlbtun configuration %s is empty", path)
	}
	for _, m := range managedKeys {
		if _, set := cfg[m.key]; set {
			fmt.Fprintf(warn, "ingress: ignoring %s in %s: %s\n", m.key, path, m.why)
			delete(cfg, m.key)
		}
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("gwlbtun configuration %s: %w", path, err)
	}
	f, err := os.CreateTemp("", "gwlbtun-*.yaml")
	if err != nil {
		return "", fmt.Errorf("copy gwlbtun configuration: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(out); err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("copy gwlbtun configuration: %w", err)
	}
	return f.Name(), nil
}
