package postgres_test

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestRekeyer runs the Rekeyer conformance suite, with a whole rotation, against PostgreSQL.
func TestRekeyer(t *testing.T) {
	t.Parallel()
	conformance.Rekeyer(t, func(t *testing.T, keys write.Keys) write.PrivatePorts {
		t.Helper()
		return postgres.NewPrivatePorts(newDB(t), keys)
	}, func(version int) write.Keys {
		keys, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat("k", keySecretLen)), Version: version})
		if err != nil {
			t.Error(err)
		}
		return keys
	})
}

// TestMovedSignalsShareOneTransaction: the moved rows of two people carry the
// same transaction id, so the table does not show which signals belong to one person.
func TestMovedSignalsShareOneTransaction(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, schema := newSchemaDB(t)
	signals := postgres.NewSignals(db)
	hexes := []string{"c", "a", "d", "b"}
	moves := make([]write.KeyMove, 0, len(hexes))
	for _, hex := range hexes {
		from := data.Keyed{Version: 1, Hex: "old-" + hex}
		err := signals.Create(ctx, write.Signal{
			Key: from, Item: data.ItemRef{Kind: data.ItemSupport, ID: "s1"}, Value: write.SignalSupport,
		})
		if err != nil {
			t.Fatal(err)
		}
		moves = append(moves, write.KeyMove{From: from, To: data.Keyed{Version: 2, Hex: "new-" + hex}})
	}
	n, err := postgres.NewRekeyer(db, newKeys(t, "k")).MoveSignals(ctx, moves)
	if err != nil || n != len(moves) {
		t.Fatalf("moved %d, %v", n, err)
	}
	if got := distinctTransactions(t, schema); got != 1 {
		t.Fatalf("the moved rows carry %d transaction ids, want 1", got)
	}
}

// distinctTransactions counts the transaction ids on the rows of signals.
func distinctTransactions(t *testing.T, schema string) int {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	var n int
	sql := "SELECT count(DISTINCT xmin::text) FROM " + pgx.Identifier{schema, "signals"}.Sanitize()
	if err := conn.QueryRow(t.Context(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
