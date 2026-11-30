//go:build gcp

package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// wire validates the settings, then builds the batcher on the managed
// Postgres (its DSN read from Secret Manager) and Firestore. It holds no key
// port and never imports a local-only adapter (depguard, test/ci/deps.sh).
func wire(ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string) (batcher.Deps, func(), error) {
	s, err := cloudConfig(getenv)
	if err != nil {
		return batcher.Deps{}, nil, err
	}
	secrets, err := gcpsecret.New(ctx)
	if err != nil {
		return batcher.Deps{}, nil, fmt.Errorf("secrets: %w", err)
	}
	db, err := openDB(ctx, s, secrets)
	if err != nil {
		return batcher.Deps{}, nil, err
	}
	docs, err := cloudports.OpenDocs(ctx, cloudports.GCP, getenv)
	if err != nil {
		db.Close()
		return batcher.Deps{}, nil, fmt.Errorf("cloud ports: %w", err)
	}
	closeAll := func() {
		db.Close()
		_ = docs.Close() // the process is ending; nothing to do with a close error
	}
	return build(tel, db, docs), closeAll, nil
}

// secretReader reads a secret version by reference (gcpsecret.Reader).
type secretReader interface {
	Read(ctx context.Context, ref string) ([]byte, error)
}

// openDB reads the DSN from Secret Manager and opens and migrates Postgres.
func openDB(ctx context.Context, s cloudSettings, secrets secretReader) (*postgres.DB, error) {
	dsn, err := secrets.Read(ctx, s.postgresRef)
	if err != nil {
		return nil, fmt.Errorf("postgres dsn: %w", err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: strings.TrimSpace(string(dsn)), MaxConns: cloudMaxConns})
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}
