// Command job-rekey is the re-keying job of a key rotation (M2-03): it moves
// stored rows from older key versions to the current one and reports how many
// are left. Run it by hand, after every write-api instance uses the new
// version. It prints one JSON report of counts and exits non-zero when it
// failed or when rows it should have moved are left. See
// cmd/job-rekey/README.md.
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
	"syscall"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/rekey"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

const serviceName = "job-rekey"

// Environment variables that name the key versions, the same as write-api's.
const (
	envKeyVersion    = "KMS_KEY_VERSION"
	envOldestVersion = "KMS_OLDEST_KEY_VERSION"
)

// version is set at build time with -ldflags "-X main.version=<commit>".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", serviceName, err)
		os.Exit(1)
	}
}

// parseArgs reads the flags and the key versions.
func parseArgs(args []string, getenv func(string) string) (rekey.Options, error) {
	var o rekey.Options
	fs := flag.NewFlagSet(serviceName, flag.ContinueOnError)
	fs.BoolVar(&o.DryRun, "dry-run", false, "count the rows left at older key versions; change nothing")
	if err := fs.Parse(args); err != nil {
		return o, fmt.Errorf("flags: %w", err)
	}
	var err error
	if o.Versions, err = write.ParseKeyRange(getenv(envKeyVersion), getenv(envOldestVersion)); err != nil {
		return o, fmt.Errorf("%s, %s: %w", envKeyVersion, envOldestVersion, err)
	}
	return o, nil
}

// run parses the flags, wires the ports, runs the job once, and prints its report.
func run(args []string, getenv func(string) string, out io.Writer) error {
	opts, err := parseArgs(args, getenv)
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
	ports, closeFn, err := wire(ctx, tel, getenv, opts.Versions.Current)
	if err != nil {
		return fmt.Errorf("wiring: %w", err)
	}
	defer closeFn()
	started := time.Now()
	rep, runErr := rekey.Run(ctx, ports, opts)
	// One line per report: Cloud Logging stores it as one structured entry.
	if encErr := json.NewEncoder(out).Encode(rep); encErr != nil {
		runErr = errors.Join(runErr, fmt.Errorf("report: %w", encErr))
	}
	moved := rep.SignalsMoved + rep.ReviewersMoved + rep.ListsResealed + rep.PushResealed
	tel.Instruments.RecordJob(ctx, serviceName, started, moved, runErr)
	return runErr
}

func envOr(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}
