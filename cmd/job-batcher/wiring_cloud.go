//go:build gcp || emulator

package main

import (
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/adapters/firestore"
	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
)

// Environment variables of the cloud targets. The DSN is a reference (a Secret
// Manager version name); its value is read at start, held in memory, and never
// logged. This file must never import a local-only adapter or kmsgcp: the
// batcher holds no key (depguard, test/ci/deps.sh).
const (
	envPostgresDSNRef = "POSTGRES_DSN_SECRET_REF"
	envLocalDSN       = "POSTGRES_DSN" // a local-only switch, refused on a cloud target
	cloudMaxConns     = 2
)

// cloudSettings are the validated, secret-free settings of a cloud target.
type cloudSettings struct {
	postgresRef string
}

// cloudConfig reads and validates the settings without any network call. It
// refuses an inline DSN, an emulator host, a missing project, and a DSN
// reference that is not a Secret Manager version name.
func cloudConfig(getenv func(string) string) (cloudSettings, error) {
	var s cloudSettings
	if getenv(envLocalDSN) != "" {
		return s, fmt.Errorf("%s is refused on a cloud target: use %s: %w", envLocalDSN, envPostgresDSNRef, data.ErrInvalid)
	}
	if err := cloudports.CheckDocs(cloudports.GCP, getenv); err != nil {
		return s, fmt.Errorf("storage: %w", err)
	}
	s.postgresRef = getenv(envPostgresDSNRef)
	if err := gcpsecret.CheckRef(s.postgresRef); err != nil {
		return s, fmt.Errorf("%s: %w", envPostgresDSNRef, err)
	}
	return s, nil
}

// build assembles the batcher on Postgres (the ledger and the audit record of
// snapshots) and Firestore (the review documents and the public snapshots read-api serves).
func build(tel *telemetry.Telemetry, db *postgres.DB, docs *firestore.Store) batcher.Deps {
	snaps := postgres.NewSnapshots(db)
	private := writeports.WrapPrivate(tel.Instruments, "postgres", write.PrivatePorts{
		Signals: postgres.NewSignals(db), Reviewers: postgres.NewReviewers(db),
	})
	_, _, audit := writeports.WrapReviewPorts(tel.Instruments, "postgres", nil, nil, snaps)
	_, _, public := writeports.WrapReviewPorts(tel.Instruments, "firestore", nil, nil, docs)
	return batcher.Deps{
		Ports:   write.BatchPorts{PrivatePorts: private, Snapshots: snaps, SnapshotStore: audit},
		Reviews: docs,
		Public:  public,
	}
}
