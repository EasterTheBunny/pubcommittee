package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// concurrentPutCount is how many goroutines put one entry each in the concurrency test.
const concurrentPutCount = 16

// TestMySignals runs the MySignals suite on Postgres.
func TestMySignals(t *testing.T) {
	t.Parallel()
	conformance.MySignals(t, func(t *testing.T) write.MySignals {
		t.Helper()
		return postgres.NewMySignals(newDB(t), newKeys(t, "k"))
	})
}

// TestSignalPrivacy runs the privacy suite with the Postgres signal ledger and MySignals.
func TestSignalPrivacy(t *testing.T) {
	t.Parallel()
	conformance.SignalPrivacy(t, func(t *testing.T) conformance.PrivacyEnv {
		t.Helper()
		db := newDB(t)
		keys := newKeys(t, "k")
		return conformance.PrivacyEnv{
			Keys:      keys,
			OtherKeys: newKeys(t, "o"),
			Signals:   postgres.NewSignals(db),
			MySignals: postgres.NewMySignals(db, keys),
		}
	})
}

// TestPush runs the PushSubscriptions and NotifyStates suite on Postgres.
func TestPush(t *testing.T) {
	t.Parallel()
	conformance.Push(t, func(t *testing.T) (write.PushSubscriptions, write.NotifyStates) {
		t.Helper()
		db := newDB(t)
		return postgres.NewPushSubscriptions(db, newKeys(t, "k")), postgres.NewNotifyStates(db)
	})
}

// TestMySignalsConcurrentPut checks that concurrent puts for one account
// do not lose each other's entries.
func TestMySignalsConcurrentPut(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	ms := postgres.NewMySignals(newDB(t), newKeys(t, "k"))
	const acct = write.AccountID("acct-concurrent")
	var wg sync.WaitGroup
	errs := make(chan error, concurrentPutCount)
	for i := range concurrentPutCount {
		wg.Go(func() {
			item := data.ItemRef{Kind: data.ItemSupport, ID: fmt.Sprintf("s%02d", i)}
			errs <- ms.Put(ctx, acct, write.MySignalEntry{Item: item, Value: write.SignalSupport})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent put: %v", err)
		}
	}
	got, err := ms.List(ctx, acct)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != concurrentPutCount {
		t.Fatalf("list after concurrent puts: got %d entries, want %d", len(got), concurrentPutCount)
	}
}
