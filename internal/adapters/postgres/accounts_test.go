package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestAccounts runs the Accounts and Identities suite against Postgres.
func TestAccounts(t *testing.T) {
	t.Parallel()
	conformance.Accounts(t, func(t *testing.T) (write.Accounts, write.Identities) {
		t.Helper()
		a := postgres.NewAccounts(newDB(t))
		return a, a
	})
}

// TestResolveConcurrent resolves one identity from several goroutines at once.
// Exactly one call creates the account; every call returns that account.
func TestResolveConcurrent(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	ids := postgres.NewAccounts(newDB(t))
	subject := data.Keyed{Version: 1, Hex: "dd"}
	const workers = 8
	type result struct {
		acct    write.Account
		created bool
		err     error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			fresh := write.Account{
				ID:          write.AccountID(fmt.Sprintf("racer%d", i)),
				CreatedOn:   time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC),
				DisplayName: "Racer",
				Status:      write.AccountActive,
			}
			acct, created, err := ids.Resolve(ctx, write.ProviderGoogle, subject, fresh)
			results <- result{acct: acct, created: created, err: err}
		})
	}
	wg.Wait()
	close(results)
	createdCount := 0
	var first write.AccountID
	for r := range results {
		if r.err != nil {
			t.Fatalf("resolve: %v", r.err)
		}
		if r.created {
			createdCount++
		}
		if first == "" {
			first = r.acct.ID
		}
		if r.acct.ID != first {
			t.Fatalf("account = %q, want %q", r.acct.ID, first)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created by %d resolves, want exactly 1", createdCount)
	}
}
