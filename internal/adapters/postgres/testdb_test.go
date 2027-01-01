package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Environment variables of the Postgres tests. Without a DSN the tests skip;
// PC_REQUIRE_POSTGRES=1 (CI) turns the skip into a failure.
const (
	envDSN     = "PC_POSTGRES_DSN"
	envRequire = "PC_REQUIRE_POSTGRES"
)

// testTimeout bounds one test's database work.
const testTimeout = 60 * time.Second

// keySecretLen is the length of the local key secret.
const keySecretLen = 32

// testDSN returns the DSN or skips (fails when required).
func testDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv(envDSN)
	if dsn == "" {
		if os.Getenv(envRequire) == "1" {
			t.Fatalf("%s is not set and %s=1", envDSN, envRequire)
		}
		t.Skipf("%s not set: start the postgres container (see internal/adapters/postgres/AGENTS.md)", envDSN)
	}
	return dsn
}

// newDB returns a DB on a fresh, migrated schema of the test database. The
// schema is dropped when the test ends, so every case starts empty.
func newDB(t *testing.T) *postgres.DB {
	t.Helper()
	db, _ := newSchemaDB(t)
	return db
}

// newSchemaDB is newDB that also returns the schema name.
func newSchemaDB(t *testing.T) (*postgres.DB, string) {
	t.Helper()
	dsn := testDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	schema := "t_" + hex.EncodeToString(b[:])
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, Schema: schema, MaxConns: 8})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		cctx, ccancel := context.WithTimeout(context.Background(), testTimeout)
		defer ccancel()
		c, err := pgx.Connect(cctx, dsn)
		if err != nil {
			return
		}
		defer func() { _ = c.Close(cctx) }()
		_, _ = c.Exec(cctx, "DROP SCHEMA "+schema+" CASCADE")
	})
	return db, schema
}

// newKeys returns local keys whose secret is fill repeated.
func newKeys(t *testing.T, fill string) write.Keys {
	t.Helper()
	k, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat(fill, keySecretLen))})
	if err != nil {
		t.Fatal(err)
	}
	return k
}
