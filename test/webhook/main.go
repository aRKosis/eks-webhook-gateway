// Command ewg-test-webhook is a tiny mutating + validating admission webhook
// used by the local dev environment (dev/) to prove whether the API server can
// reach a webhook running on the pod network.
//
//	POST /mutate    adds annotation ewg.dev/mutated-by=<name>
//	POST /validate  denies objects labelled ewg.dev/deny=true
//	GET  /healthz
//
// Every admission response carries a warning naming the source IP that reached
// the webhook. kubectl prints it, which shows whether traffic was masqueraded
// by the gateway.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("addr", ":8443", "listen address")
	cert := flag.String("tls-cert", "/tls/tls.crt", "TLS certificate")
	key := flag.String("tls-key", "/tls/tls.key", "TLS key")
	name := flag.String("name", cmp.Or(os.Getenv("WEBHOOK_NAME"), os.Getenv("HOSTNAME"), "ewg-test-webhook"), "identity reported in responses")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	srv := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(*name),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	slog.Info("listening", "addr", *addr, "name", *name)
	if err := srv.ListenAndServeTLS(*cert, *key); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}
