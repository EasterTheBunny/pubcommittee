//go:build memory

package main

import (
	"context"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// wire builds the batcher on an empty ledger in process memory. Nothing
// persists, so a run only shows what a batch would do.
func wire(_ context.Context, _ *telemetry.Telemetry, _ func(string) string) (batcher.Deps, func(), error) {
	store := memory.New()
	deps := batcher.Deps{
		Ports: write.BatchPorts{
			PrivatePorts: write.PrivatePorts{Signals: memwrite.NewSignals(), Reviewers: memwrite.NewReviewers()},
			Snapshots:    store, SnapshotStore: store,
		},
		Reviews: store,
		Public:  store,
	}
	return deps, func() {}, nil
}
