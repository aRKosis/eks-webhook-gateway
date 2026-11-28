package ingress

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const helperEnv = "EWG_INGRESS_TEST_HELPER"

// The test binary stands in for gwlbtun when helperEnv is set.
func TestMain(m *testing.M) {
	switch mode := os.Getenv(helperEnv); mode {
	case "":
		os.Exit(m.Run())
	case "exit7":
		fmt.Fprintln(os.Stderr, "going down")
		os.Exit(7)
	case "term":
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		fmt.Println("ready")
		<-term
		fmt.Println("destroyed")
		os.Exit(0)
	}
}

// helper returns a Command that records its arguments and runs this binary in mode.
func helper(mode string, got *[]string) Command {
	return func(name string, args ...string) *exec.Cmd {
		*got = append([]string{name}, args...)
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), helperEnv+"="+mode)
		return cmd
	}
}

func env(k string) string {
	if k == "EWG_POD_CIDRS" {
		return "10.35.0.0/16"
	}
	return ""
}

func TestRunPassesArgsAndExitCode(t *testing.T) {
	var got []string
	var stdout, stderr bytes.Buffer
	code, err := Run(t.Context(), env, "/opt/ewg", helper("exit7", &got), &stdout, &stderr)
	if err != nil || code != 7 {
		t.Errorf("Run = %d, %v; want 7, nil", code, err)
	}
	want := []string{"/usr/local/bin/gwlbtun", "-p", "6081", "-c", "/opt/ewg hook", "-r", "/opt/ewg hook"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("command = %q, want %q", got, want)
	}
	if !strings.Contains(stderr.String(), "going down") {
		t.Errorf("stderr = %q, want gwlbtun's output", stderr.String())
	}
}

func TestRunBadConfig(t *testing.T) {
	var got []string
	code, err := Run(t.Context(), func(string) string { return "" }, "/opt/ewg", helper("exit7", &got), io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "EWG_POD_CIDRS") || code == 0 {
		t.Errorf("Run = %d, %v; want a configuration error", code, err)
	}
	if got != nil {
		t.Errorf("gwlbtun was started: %q", got)
	}
}

func TestRunStartFailure(t *testing.T) {
	missing := func(string, ...string) *exec.Cmd { return exec.Command("/nonexistent/gwlbtun") }
	code, err := Run(t.Context(), env, "/opt/ewg", missing, io.Discard, io.Discard)
	if err == nil || code == 0 {
		t.Errorf("Run = %d, %v; want a start error", code, err)
	}
}

// lines signals each write, so the test can wait for output.
type lines struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	written chan struct{}
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case l.written <- struct{}{}:
	default:
	}
	return l.buf.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func TestRunForwardsShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var got []string
	stdout := &lines{written: make(chan struct{}, 1)}
	type result struct {
		code int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		code, err := Run(ctx, env, "/opt/ewg", helper("term", &got), stdout, io.Discard)
		done <- result{code, err}
	}()
	select {
	case <-stdout.written:
	case r := <-done:
		t.Fatalf("Run returned early: %+v", r)
	case <-time.After(10 * time.Second):
		t.Fatal("helper never started")
	}
	cancel()
	select {
	case r := <-done:
		if r.code != 0 || r.err != nil {
			t.Errorf("Run = %d, %v; want 0, nil", r.code, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	// Proof the child got SIGTERM and was waited for, as gwlbtun needs for its DESTROY hooks.
	if want := "ready\ndestroyed\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
}
