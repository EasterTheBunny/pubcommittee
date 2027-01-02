//go:build gcp

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/adapters/kmsgcp"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
)

// wire validates the settings, then builds the job on the managed Postgres
// (its DSN read from Secret Manager) and Cloud KMS: by the key permissions it
// is granted, the job signs with k-signal and k-reviewer and seals with
// k-my-signals and k-push. It never imports a local-only adapter.
func wire(
	ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string, version int,
) (write.PrivatePorts, func(), error) {
	s, err := cloudConfig(getenv)
	if err != nil {
		return write.PrivatePorts{}, nil, err
	}
	api, closeAPI, err := kmsgcp.NewClient(ctx)
	if err != nil {
		return write.PrivatePorts{}, nil, fmt.Errorf("kms client: %w", err)
	}
	keys, err := kmsgcp.New(kmsgcp.Config{KeyRing: s.kmsRing, Version: version, API: api})
	if err != nil {
		return write.PrivatePorts{}, nil, errors.Join(fmt.Errorf("keys: %w", err), closeAPI())
	}
	db, err := openDB(ctx, s)
	if err != nil {
		return write.PrivatePorts{}, nil, errors.Join(err, closeAPI())
	}
	closeAll := func() {
		db.Close()
		_ = closeAPI() // the process is ending; nothing to do with a close error
	}
	return writeports.WrapPrivate(tel.Instruments, "postgres", postgres.NewPrivatePorts(db, keys)), closeAll, nil
}

// openDB reads the DSN from Secret Manager and opens and migrates Postgres.
func openDB(ctx context.Context, s cloudSettings) (*postgres.DB, error) {
	secrets, err := gcpsecret.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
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
