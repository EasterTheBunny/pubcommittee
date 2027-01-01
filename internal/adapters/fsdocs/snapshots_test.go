package fsdocs_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// write.SnapshotStore is asserted here: read-api must not link package write.
var _ write.SnapshotStore = (*fsdocs.Store)(nil)

func TestSnapshots(t *testing.T) {
	t.Parallel()
	conformance.Snapshots(t, func(t *testing.T) (data.Snapshots, write.SnapshotStore) {
		t.Helper()
		s, err := fsdocs.New(fsdocs.Config{Root: t.TempDir()})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return s, s
	})
}
