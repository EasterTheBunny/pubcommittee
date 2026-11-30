package memory_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

func TestSnapshots(t *testing.T) {
	t.Parallel()
	conformance.Snapshots(t, func(t *testing.T) (data.Snapshots, write.SnapshotStore) {
		t.Helper()
		s := memory.New()
		return s, s
	})
}
