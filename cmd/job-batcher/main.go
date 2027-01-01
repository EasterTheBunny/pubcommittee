// Command job-batcher is the count batcher (M2-08). Each run writes one
// batch: the exact totals of every item with a signal, with counts below N
// replaced by "fewer than N", as one snapshot per item. It runs at a fixed
// interval, and a rerun of the same window changes nothing already written.
// It prints one JSON report and exits non-zero when the run failed. With
// --every it repeats until stopped, for the local stack. See
// cmd/job-batcher/README.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

const serviceName = "job-batcher"

// Environment variables that configure the batch. Defaults are the prototype
// values of M2-00; the final interval and N are an M2 exit decision (M2-17).
const (
	envInterval     = "BATCH_INTERVAL"
	envThreshold    = "BATCH_THRESHOLD"
	envBriefMinimum = "BRIEF_MINIMUM"
)

// version is set at build time with -ldflags "-X main.version=<commit>".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", serviceName, err)
		os.Exit(1)
	}
}

// parseArgs reads the flags and the configuration environment.
func parseArgs(
	args []string, getenv func(string) string,
) (cfg batcher.Config, opts batcher.Options, every time.Duration, err error) {
	var window string
	fs := flag.NewFlagSet(serviceName, flag.ContinueOnError)
	fs.StringVar(&window, "window", "", "batch to write: its start, RFC 3339 (default: the batch the clock is in)")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "compute and report; write nothing")
	fs.DurationVar(&every, "every", 0, "run again at this interval until stopped (the local stack only)")
	if err = fs.Parse(args); err != nil {
		return cfg, opts, 0, fmt.Errorf("flags: %w", err)
	}
	if window != "" {
		if opts.Window, err = time.Parse(time.RFC3339, window); err != nil {
			return cfg, opts, 0, fmt.Errorf("--window %q: %w", window, data.ErrInvalid)
		}
	}
	if cfg, err = configFromEnv(getenv); err != nil {
		return cfg, opts, 0, err
	}
	if every != 0 && (every < time.Minute || !opts.Window.IsZero()) {
		return cfg, opts, 0, fmt.Errorf("--every needs at least a minute and no --window: %w", data.ErrInvalid)
	}
	return cfg, opts, every, nil
}

// configFromEnv reads the batch configuration; an unset variable is the default.
func configFromEnv(getenv func(string) string) (cfg batcher.Config, err error) {
	if v := getenv(envInterval); v != "" {
		if cfg.Interval, err = time.ParseDuration(v); err != nil {
			return cfg, fmt.Errorf("%s %q: %w", envInterval, v, data.ErrInvalid)
		}
	}
	if cfg.Threshold, err = intEnv(getenv, envThreshold); err != nil {
		return cfg, err
	}
	if cfg.BriefMinimum, err = intEnv(getenv, envBriefMinimum); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// intEnv reads an integer variable; unset is zero (the default).
func intEnv(getenv func(string) string, key string) (int, error) {
	v := getenv(key)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", key, v, data.ErrInvalid)
	}
	return n, nil
}

// run parses the flags, wires the ports and writes one batch, or batches at
// the --every interval until the process is stopped.
func run(args []string, getenv func(string) string, out io.Writer) error {
	cfg, opts, every, err := parseArgs(args, getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tel, err := telemetry.Setup(telemetry.Options{
		Kind: telemetry.KindJob, ServiceName: serviceName, Version: version,
		Environment: envOr(getenv, "DEPLOYMENT_ENVIRONMENT", "dev"),
	})
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	defer func() {
		if err := tel.Shutdown(context.WithoutCancel(ctx)); err != nil {
			logger.Warn("telemetry shutdown", "error", err.Error())
		}
	}()
	deps, closeFn, err := wire(ctx, tel, getenv)
	if err != nil {
		return fmt.Errorf("wiring: %w", err)
	}
	defer closeFn()
	deps.Log, deps.Now = logger, time.Now
	for {
		runErr := runOnce(ctx, tel, deps, cfg, opts, out)
		if every == 0 {
			return runErr
		}
		if runErr != nil {
			logger.ErrorContext(ctx, "batch failed; trying again at the next interval", "error", runErr.Error())
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

// runOnce writes one batch and prints its report.
func runOnce(
	ctx context.Context, tel *telemetry.Telemetry, deps batcher.Deps,
	cfg batcher.Config, opts batcher.Options, out io.Writer,
) error {
	started := time.Now()
	rep, runErr := batcher.Run(ctx, deps, cfg, opts)
	// One line per report: Cloud Logging stores it as one structured entry.
	if encErr := json.NewEncoder(out).Encode(rep); encErr != nil {
		runErr = errors.Join(runErr, fmt.Errorf("report: %w", encErr))
	}
	tel.Instruments.RecordJob(ctx, serviceName, started, rep.Published+rep.Suppressed, runErr)
	return runErr
}

func envOr(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}
