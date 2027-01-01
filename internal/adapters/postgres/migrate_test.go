package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// TestOpenFailsFastWithoutDSN checks the constructor rejects a missing DSN with no network call.
func TestOpenFailsFastWithoutDSN(t *testing.T) {
	t.Parallel()
	if _, err := postgres.Open(context.Background(), postgres.Config{}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("empty DSN: %v", err)
	}
	if _, err := postgres.Open(context.Background(), postgres.Config{DSN: "://bad"}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("bad DSN: %v", err)
	}
}

// tableExists reports whether the table exists in the schema.
func tableExists(ctx context.Context, t *testing.T, conn *pgx.Conn, schema, table string) bool {
	t.Helper()
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, schema+"."+table).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// migratedTables are the tables the migrations create.
func migratedTables() []string {
	return []string{
		"accounts", "identities", "signals", "my_signals", "request_reasons",
		"push_subscriptions", "notify_state", "snapshots", "roles", "sessions", "reviewers", "flags", "mod_actions",
		"sign_ins",
	}
}

// checkTables fails unless every table's existence equals want.
func checkTables(ctx context.Context, t *testing.T, conn *pgx.Conn, schema string, tables []string, want bool) {
	t.Helper()
	for _, tbl := range tables {
		if tableExists(ctx, t, conn, schema, tbl) != want {
			t.Fatalf("table %s exists = %v, want %v", tbl, !want, want)
		}
	}
}

// TestMigrateUpDownUp checks Migrate is idempotent and the down path removes every table.
func TestMigrateUpDownUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, schema := newSchemaDB(t)
	conn, err := pgx.Connect(ctx, testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	tables := migratedTables()
	checkTables(ctx, t, conn, schema, tables, true)
	if v, err := db.Migrate(ctx); err != nil || v != 5 {
		t.Fatalf("second Migrate = %d, %v", v, err)
	}
	if v, err := db.MigrateDown(ctx, 5); err != nil || v != 0 {
		t.Fatalf("MigrateDown = %d, %v", v, err)
	}
	checkTables(ctx, t, conn, schema, tables, false)
	if v, err := db.Migrate(ctx); err != nil || v != 5 {
		t.Fatalf("Migrate after down = %d, %v", v, err)
	}
}
