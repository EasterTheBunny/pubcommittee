package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestSnapshots runs the Snapshots suite against Postgres.
func TestSnapshots(t *testing.T) {
	t.Parallel()
	conformance.Snapshots(t, func(t *testing.T) (data.Snapshots, write.SnapshotStore) {
		t.Helper()
		s := postgres.NewSnapshots(newDB(t))
		return s, s
	})
}

// TestSnapshotCursorSurvivesNewerBatch checks that a batch written between
// two pages does not shift the second page: the cursor is keyed by batch.
func TestSnapshotCursorSurvivesNewerBatch(t *testing.T) {
	t.Parallel()
	const batches = 4
	ctx := context.Background()
	s := postgres.NewSnapshots(newDB(t))
	item := data.ItemRef{Kind: data.ItemBillSignal, ID: "bill-a"}
	base := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	putBatches(ctx, t, s, item, base, batches)
	first, err := s.ListSnapshots(ctx, item, data.Page{Limit: 2})
	if err != nil || len(first.Items) != 2 || first.Next == "" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	newer := data.CountSnapshot{Item: item, Batch: base.Add(batches * time.Hour), Published: batches}
	if err := s.PutSnapshot(ctx, newer); err != nil {
		t.Fatal(err)
	}
	second, err := s.ListSnapshots(ctx, item, data.Page{Limit: 2, Cursor: first.Next})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 2 || second.Items[0].Published != 1 || second.Items[1].Published != 0 || second.Next != "" {
		t.Fatalf("second page = %+v", second)
	}
}

// putBatches stores n hourly snapshots from base, publishing the hour index.
func putBatches(ctx context.Context, t *testing.T, s *postgres.Snapshots, item data.ItemRef, base time.Time, n int) {
	t.Helper()
	for h := range n {
		snap := data.CountSnapshot{Item: item, Batch: base.Add(time.Duration(h) * time.Hour), Published: h}
		if err := s.PutSnapshot(ctx, snap); err != nil {
			t.Fatal(err)
		}
	}
}
