//go:build local

package main

import (
	"context"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
)

// Environment variables of the local target.
const (
	envDSN        = "POSTGRES_DSN"
	envLocalKeys  = "LOCAL_KEYS_SECRET"
	localMaxConns = 2
)

// wire builds the job on the local Postgres and the local key service.
func wire(
	ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string, version int,
) (write.PrivatePorts, func(), error) {
	dsn, secret := getenv(envDSN), getenv(envLocalKeys)
	if dsn == "" || secret == "" {
		return write.PrivatePorts{}, nil, fmt.Errorf("%s and %s are required: %w", envDSN, envLocalKeys, data.ErrInvalid)
	}
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(secret), Version: version})
	if err != nil {
		return write.PrivatePorts{}, nil, fmt.Errorf("keys: %w", err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, MaxConns: localMaxConns})
	if err != nil {
		return write.PrivatePorts{}, nil, fmt.Errorf("postgres: %w", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		return write.PrivatePorts{}, nil, fmt.Errorf("migrate: %w", err)
	}
	return writeports.WrapPrivate(tel.Instruments, "postgres", postgres.NewPrivatePorts(db, keys)), db.Close, nil
}
