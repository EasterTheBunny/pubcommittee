//go:build local

package main

import (
	"context"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
)

// Environment variables of the local target. The values in compose.yaml are
// local-only placeholders, never used outside it.
const (
	envDSN     = "POSTGRES_DSN"
	envDataDir = "DATA_DIR"
)

// localMaxConns is the size of the local Postgres connection pool.
const localMaxConns = 2

// wire builds the batcher on the local Postgres (the ledger and the audit
// record of snapshots) and the data directory read-api serves (the public
// documents and the suggestions that name a bill). It holds no key port.
func wire(ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string) (batcher.Deps, func(), error) {
	dsn, dir := getenv(envDSN), getenv(envDataDir)
	if dsn == "" || dir == "" {
		return batcher.Deps{}, nil, fmt.Errorf("%s and %s are required: %w", envDSN, envDataDir, data.ErrInvalid)
	}
	docs, err := fsdocs.New(fsdocs.Config{Root: dir})
	if err != nil {
		return batcher.Deps{}, nil, fmt.Errorf("docs: %w", err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, MaxConns: localMaxConns})
	if err != nil {
		return batcher.Deps{}, nil, fmt.Errorf("postgres: %w", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		return batcher.Deps{}, nil, fmt.Errorf("migrate: %w", err)
	}
	snaps := postgres.NewSnapshots(db)
	private := writeports.WrapPrivate(tel.Instruments, "postgres", write.PrivatePorts{
		Signals: postgres.NewSignals(db), Reviewers: postgres.NewReviewers(db),
	})
	_, _, audit := writeports.WrapReviewPorts(tel.Instruments, "postgres", nil, nil, snaps)
	_, _, public := writeports.WrapReviewPorts(tel.Instruments, "fsdocs", nil, nil, docs)
	deps := batcher.Deps{
		Ports:   write.BatchPorts{PrivatePorts: private, Snapshots: snaps, SnapshotStore: audit},
		Reviews: docs,
		Public:  public,
	}
	return deps, db.Close, nil
}
