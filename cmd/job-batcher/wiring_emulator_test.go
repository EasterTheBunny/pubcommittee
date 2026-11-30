//go:build emulator

package main

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

func TestEmulatorTargetIsRefused(t *testing.T) {
	t.Parallel()
	if _, _, err := wire(t.Context(), nil, cloudEnv(nil)); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

// TestBuildOnEmulators builds the batcher the way the gcp wiring does, on the
// Firestore emulator and a test Postgres, and runs a dry-run batch through it.
// It skips without both, unless PC_REQUIRE_EMULATORS=1.
func TestBuildOnEmulators(t *testing.T) {
	dsn := emulatorDSN(t)
	t.Setenv("OTEL_SDK_DISABLED", "true")
	ctx := t.Context()
	tel, err := telemetry.Setup(telemetry.Options{Kind: telemetry.KindJob, ServiceName: serviceName, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	docs, err := cloudports.OpenDocs(ctx, cloudports.Emulator, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docs.Close() })
	deps := build(tel, openTestDB(t, dsn), docs)
	checkDeps(t, deps)
	deps.Now = time.Now
	if _, err := batcher.Run(ctx, deps, batcher.Config{}, batcher.Options{DryRun: true}); err != nil {
		t.Fatalf("dry run: %v", err)
	}
}

// openTestDB opens and migrates the test Postgres.
func openTestDB(t *testing.T, dsn string) *postgres.DB {
	t.Helper()
	db, err := postgres.Open(t.Context(), postgres.Config{DSN: dsn, MaxConns: cloudMaxConns})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db
}

// emulatorDSN returns the test Postgres DSN, or skips (fails under PC_REQUIRE_EMULATORS=1)
// when it or the Firestore emulator is missing.
func emulatorDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("PC_POSTGRES_DSN")
	if dsn == "" || os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		if os.Getenv("PC_REQUIRE_EMULATORS") == "1" {
			t.Fatal("PC_POSTGRES_DSN and FIRESTORE_EMULATOR_HOST are required and PC_REQUIRE_EMULATORS=1")
		}
		t.Skip("PC_POSTGRES_DSN or FIRESTORE_EMULATOR_HOST not set")
	}
	return dsn
}

// checkDeps checks the batcher holds review, public, signal, and snapshot ports and no key.
func checkDeps(t *testing.T, deps batcher.Deps) {
	t.Helper()
	if deps.Reviews == nil || deps.Public == nil || deps.Ports.Signals == nil || deps.Ports.Snapshots == nil ||
		deps.Ports.Keys != nil {
		t.Fatalf("deps = %+v: want review, public, signals, snapshots, and no keys", deps)
	}
}
