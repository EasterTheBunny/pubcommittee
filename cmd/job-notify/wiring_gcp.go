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
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/notify"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
)

// wire validates the settings, then builds the job on the managed Postgres
// (its DSN read from Secret Manager), the cloud stores, Cloud KMS (by the
// key permissions it is granted, the job decrypts, and signs with k-author
// only), and Web Push signed with the VAPID private key read from Secret
// Manager. It never imports a local-only adapter (depguard, test/ci/deps.sh).
func wire(ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string) (notify.Deps, func(), error) {
	s, err := cloudConfig(getenv)
	if err != nil {
		return notify.Deps{}, nil, err
	}
	secrets, err := gcpsecret.New(ctx)
	if err != nil {
		return notify.Deps{}, nil, fmt.Errorf("secrets: %w", err)
	}
	push, err := vapidNotifier(ctx, s, secrets)
	if err != nil {
		return notify.Deps{}, nil, err
	}
	api, closeAPI, err := kmsgcp.NewClient(ctx)
	if err != nil {
		return notify.Deps{}, nil, fmt.Errorf("kms client: %w", err)
	}
	keys, err := kmsgcp.New(kmsgcp.Config{KeyRing: s.kmsRing, Version: s.kmsVersion, API: api})
	if err != nil {
		return notify.Deps{}, nil, errors.Join(fmt.Errorf("keys: %w", err), closeAPI())
	}
	db, err := openDB(ctx, s, secrets)
	if err != nil {
		return notify.Deps{}, nil, errors.Join(err, closeAPI())
	}
	stores, err := cloudports.Open(ctx, cloudports.GCP, getenv)
	if err != nil {
		db.Close()
		return notify.Deps{}, nil, errors.Join(fmt.Errorf("cloud ports: %w", err), closeAPI())
	}
	closeAll := func() {
		_ = stores.Close() // the process is ending; nothing to do with a close error
		db.Close()
		_ = closeAPI()
	}
	return build(tel, db, stores, keys, push), closeAll, nil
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

// build assembles the job on Postgres (accounts, lists, cursors), the cloud
// stores (the feed in the bucket, the review documents in Firestore), the key
// service, and the notifier.
func build(
	tel *telemetry.Telemetry, db *postgres.DB, stores *cloudports.Ports, keys write.Keys, push write.Notifier,
) notify.Deps {
	priv := writeports.WrapPrivate(tel.Instruments, "postgres", postgres.NewPrivatePorts(db, keys))
	return notify.Deps{
		Ports:     write.BatchPorts{PrivatePorts: priv, Feed: stores.Objects},
		Reviews:   stores.Docs,
		FeedStore: stores.Objects,
		Notifier:  push,
	}
}
