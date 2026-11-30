// Command write-api is the credentialed service: sign-in, sessions, and the
// write barriers. It is the only service the browser sends credentials to
// (internal/writeapi). The binary holds the private SQL and key ports; the
// public read path never links them.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/httpx"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

const (
	serviceName        = "write-api"
	healthcheckTimeout = 2 * time.Second
	seedFlag           = "-seed"
)

var errUnhealthy = errors.New("healthcheck: unexpected status")

// version is set at build time with -ldflags "-X main.version=<commit>".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", serviceName, err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string) error {
	started := time.Now()
	cfg, err := httpx.ConfigFromEnv(getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	// The container has no shell or curl; the image's health check runs the binary.
	if len(args) == 1 && args[0] == "-healthcheck" {
		return healthcheck(cfg.Port)
	}
	tel, err := telemetry.Setup(telemetry.Options{
		Kind: telemetry.KindService, ServiceName: serviceName, Version: version,
		Environment: envOr(getenv, "DEPLOYMENT_ENVIRONMENT", "dev"),
	})
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	return serve(cfg, tel, args, getenv, started)
}

// serve wires the service, seeds invited accounts when asked, and serves
// until a signal.
func serve(
	cfg httpx.Config, tel *telemetry.Telemetry, args []string, getenv func(string) string, started time.Time,
) error {
	ctx := context.Background()
	w, err := wire(ctx, tel, getenv)
	if err != nil {
		return fmt.Errorf("wiring: %w", err)
	}
	defer w.Close()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	w.Deps.Config.Log = logger
	w.Deps.Config.Metrics = tel.Instruments
	invites := w.Deps.Config.Invites
	srv, err := writeapi.New(ctx, w.Deps)
	if err != nil {
		return fmt.Errorf("service: %w", err)
	}
	if err := seedInvites(ctx, srv, invites, args, getenv, logger); err != nil {
		return err
	}
	if len(args) == 1 && args[0] == seedFlag {
		return nil
	}
	if w.Mount != nil {
		w.Mount(srv.Mux())
	}
	server := httpx.New(cfg, tel.Instruments.HTTP(srv.Handler()), tel.MetricsHandler(), srv.Ready)
	tel.Instruments.RecordStartup(context.Background(), time.Since(started))
	logger.Info("starting", "service", serviceName, "port", cfg.Port)
	if err := server.RunSignals(); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

func envOr(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}

func healthcheck(port string) error {
	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %d", errUnhealthy, resp.StatusCode)
	}
	return nil
}

// seedInvites creates the invited accounts and roles: `-seed` does it once
// and exits; PROVISION_INVITES=1 also does it at every start (the local stack).
func seedInvites(
	ctx context.Context, srv *writeapi.Server, invites []writeapi.Invite,
	args []string, getenv func(string) string, logger *slog.Logger,
) error {
	seedOnly := len(args) == 1 && args[0] == seedFlag
	if !seedOnly && getenv("PROVISION_INVITES") != "1" {
		return nil
	}
	if err := srv.Provision(ctx, invites); err != nil {
		return fmt.Errorf("provision invites: %w", err)
	}
	logger.Info("invited accounts provisioned", "invites", len(invites))
	return nil
}
