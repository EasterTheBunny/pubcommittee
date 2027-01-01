// Command job-notify sends the content-free device notifications of M2-09.
// Each run first adds the review events (a revised, stale, or removed
// suggestion) to the public change feed. Then, for every account with a
// device subscription, it joins the feed since the account's cursor with the
// person's own list, in memory, and sends one push with the payload
// {"kind":"updates"} to each device when something matches. It prints one
// JSON report of counts and exits non-zero when some account or device was
// left for the next run. It never logs or reports an account or an item.
// With --every it repeats until stopped, for the local stack. See
// cmd/job-notify/README.md.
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

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/notify"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

const serviceName = "job-notify"

// minEvery is the shortest --every interval.
const minEvery = time.Minute

// version is set at build time with -ldflags "-X main.version=<commit>".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", serviceName, err)
		os.Exit(1)
	}
}

// parseArgs reads the flags.
func parseArgs(args []string) (opts notify.Options, every time.Duration, initDir string, err error) {
	fs := flag.NewFlagSet(serviceName, flag.ContinueOnError)
	fs.BoolVar(&opts.DryRun, "dry-run", false, "report what would be sent; send and change nothing")
	fs.DurationVar(&every, "every", 0, "run again at this interval until stopped (the local stack only)")
	fs.StringVar(&initDir, "init-vapid", "",
		"write a development VAPID key pair into this directory if it holds none, then exit (local stack only)")
	if err = fs.Parse(args); err != nil {
		return opts, 0, "", fmt.Errorf("flags: %w", err)
	}
	if every != 0 && every < minEvery {
		return opts, 0, "", fmt.Errorf("--every needs at least a minute: %w", data.ErrInvalid)
	}
	return opts, every, initDir, nil
}

// run parses the flags, wires the ports, and notifies once or at the --every
// interval until the process is stopped.
func run(args []string, getenv func(string) string, out io.Writer) error {
	opts, every, initDir, err := parseArgs(args)
	if err != nil {
		return err
	}
	if initDir != "" {
		return initVAPID(initDir, out)
	}
	return serve(opts, every, getenv, out)
}

// serve sets up telemetry and the ports, then runs once or every interval.
func serve(opts notify.Options, every time.Duration, getenv func(string) string, out io.Writer) error {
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
		runErr := runOnce(ctx, tel, deps, opts, out)
		if every == 0 {
			return runErr
		}
		if runErr != nil {
			logger.ErrorContext(ctx, "notify run failed; trying again at the next interval", "error", runErr.Error())
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

// runOnce notifies once and prints the report.
func runOnce(
	ctx context.Context, tel *telemetry.Telemetry, deps notify.Deps, opts notify.Options, out io.Writer,
) error {
	started := time.Now()
	rep, runErr := notify.Run(ctx, deps, opts)
	// One line per report: Cloud Logging stores it as one structured entry.
	if encErr := json.NewEncoder(out).Encode(rep); encErr != nil {
		runErr = errors.Join(runErr, fmt.Errorf("report: %w", encErr))
	}
	ins := tel.Instruments
	ins.RecordNotifications(ctx, "sent", rep.Sent)
	ins.RecordNotifications(ctx, "gone", rep.Gone)
	ins.RecordNotifications(ctx, "error", rep.Errors)
	ins.RecordNotifications(ctx, "nothing_new", rep.NothingNew)
	ins.RecordJob(ctx, serviceName, started, rep.Accounts, runErr)
	return runErr
}

func envOr(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}
