package writeapi_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
)

const (
	envDSN     = "PC_POSTGRES_DSN"
	envRequire = "PC_REQUIRE_POSTGRES"
	dbTimeout  = 60 * time.Second
)

// TestPostgresHoldsNoSubjectOrAddress runs the sign-in flow on PostgreSQL and
// searches every row of every table, as text, for the provider subject, the
// client address, and the raw cookie value. Without PC_POSTGRES_DSN it skips;
// PC_REQUIRE_POSTGRES=1 makes that a failure.
func TestPostgresHoldsNoSubjectOrAddress(t *testing.T) {
	t.Parallel()
	dsn := os.Getenv(envDSN)
	if dsn == "" {
		if os.Getenv(envRequire) == "1" {
			t.Fatalf("%s is not set and %s=1", envDSN, envRequire)
		}
		t.Skipf("%s not set", envDSN)
	}
	ctx, cancel := context.WithTimeout(t.Context(), dbTimeout)
	defer cancel()
	admin, schema, db := newSchemaDB(ctx, t, dsn)
	t.Cleanup(db.Close)
	e := newEnv(t, envOpts{ports: postgres.NewPrivatePorts(db, newKeys(t))})

	b, csrf := signedIn(t, e, subjSteward)
	w := b.do(http.MethodPut, "/v1/me", writeHdr(csrf), `{"display_name":"Quiet Heron"}`)
	if w.StatusCode != http.StatusOK {
		t.Fatalf("set name on postgres: %d", w.StatusCode)
	}

	banned := []string{subjSteward, "standin", "127.0.0.1", "localhost", b.cookies["__session"]}
	for _, hit := range scanTables(ctx, t, admin, schema, banned) {
		t.Error(hit)
	}
	for _, bad := range banned {
		if strings.Contains(e.logs.String(), bad) {
			t.Errorf("logs hold %q", bad)
		}
	}
}

// TestPostgresSignInHoldsNoRawSessionId starts a sign-in in a signed-in
// browser and searches every row of every table for the held session id and
// the sign-in key: only hashes may be stored. Completing the sign-in must
// still revoke the old session, by hash.
func TestPostgresSignInHoldsNoRawSessionId(t *testing.T) {
	t.Parallel()
	dsn := os.Getenv(envDSN)
	if dsn == "" {
		if os.Getenv(envRequire) == "1" {
			t.Fatalf("%s is not set and %s=1", envDSN, envRequire)
		}
		t.Skipf("%s not set", envDSN)
	}
	ctx, cancel := context.WithTimeout(t.Context(), dbTimeout)
	defer cancel()
	admin, schema, db := newSchemaDB(ctx, t, dsn)
	t.Cleanup(db.Close)
	ports := postgres.NewPrivatePorts(db, newKeys(t))
	e := newEnv(t, envOpts{ports: ports})

	b, _ := signedIn(t, e, subjTester)
	old := b.cookies["__session"]
	callback := b.startAndPick(subjTester)
	key := b.cookies["__session"]
	if key == old {
		t.Fatal("sign-in key equals the held session id")
	}
	var rows int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+schema+".sign_ins").Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("sign_ins rows = %d, %v; want 1", rows, err)
	}
	for _, hit := range scanTables(ctx, t, admin, schema, []string{old, key}) {
		t.Error(hit)
	}
	if got := b.do(http.MethodGet, callback, nil, ""); got.StatusCode != http.StatusFound {
		t.Fatalf("callback: %d", got.StatusCode)
	}
	if _, err := ports.Sessions.Get(ctx, old, e.clock()); err == nil {
		t.Fatal("old session survived the completed sign-in")
	}
}

// newSchemaDB creates a fresh schema, migrates it, and returns an admin
// connection, the schema name, and the adapter's pool. The schema is dropped
// when the test ends.
func newSchemaDB(ctx context.Context, t *testing.T, dsn string) (*pgx.Conn, string, *postgres.DB) {
	t.Helper()
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		t.Fatal(err)
	}
	schema := "w_" + hex.EncodeToString(rnd[:])
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.WithoutCancel(ctx), "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(context.WithoutCancel(ctx))
	})
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, Schema: schema, MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return admin, schema, db
}

// scanTables returns a message for every row of every table of the schema,
// read as text, that holds one of the banned strings.
func scanTables(ctx context.Context, t *testing.T, admin *pgx.Conn, schema string, banned []string) []string {
	t.Helper()
	rows, err := admin.Query(ctx,
		"SELECT table_name FROM information_schema.tables WHERE table_schema = $1 AND table_type = 'BASE TABLE'", schema)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) == 0 {
		t.Fatalf("tables: %v (%d)", err, len(tables))
	}
	var hits []string
	for _, tbl := range tables {
		r, err := admin.Query(ctx, "SELECT x::text FROM "+schema+"."+tbl+" x")
		if err != nil {
			t.Fatal(err)
		}
		texts, err := pgx.CollectRows(r, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range texts {
			for _, bad := range banned {
				if strings.Contains(row, bad) {
					hits = append(hits, "table "+tbl+" holds "+bad)
				}
			}
		}
	}
	return hits
}
