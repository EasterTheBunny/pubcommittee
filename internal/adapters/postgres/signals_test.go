package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// concurrentSignalWorkers is how many goroutines race to create one signal.
const concurrentSignalWorkers = 16

// TestSignals runs the Signals and RequestReasons conformance suite against
// PostgreSQL. Each case gets a fresh schema.
func TestSignals(t *testing.T) {
	t.Parallel()
	conformance.Signals(t, func(t *testing.T) (write.Signals, write.RequestReasons) {
		t.Helper()
		db := newDB(t)
		return postgres.NewSignals(db), postgres.NewRequestReasons(db)
	})
}

// TestConcurrentDoubleSignal races creates of one signal key. Exactly one
// create succeeds; the others are data.ErrConflict and store nothing extra.
func TestConcurrentDoubleSignal(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	sigs := postgres.NewSignals(db)
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	sig := write.Signal{
		Key:          data.Keyed{Version: 1, Hex: "abc123"},
		Item:         data.ItemRef{Kind: data.ItemBillSignal, ID: "bill-a"},
		Value:        write.SignalSupport,
		TierAtSignal: write.Tier(1),
		CreatedDay:   time.Date(2026, time.November, 3, 0, 0, 0, 0, time.UTC),
	}
	errs := make([]error, concurrentSignalWorkers)
	var wg sync.WaitGroup
	for i := range concurrentSignalWorkers {
		wg.Go(func() {
			errs[i] = sigs.Create(ctx, sig)
		})
	}
	wg.Wait()
	var created int
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, data.ErrConflict):
		default:
			t.Errorf("create: %v, want nil or ErrConflict", err)
		}
	}
	if created != 1 {
		t.Fatalf("%d creates succeeded, want exactly 1", created)
	}
	page, err := sigs.ListForItem(ctx, sig.Item, data.Page{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("list has %d signals, want 1", len(page.Items))
	}
}
