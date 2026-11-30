//go:build local

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	envTestDSN     = "PC_POSTGRES_DSN"
	envRequire     = "PC_REQUIRE_POSTGRES"
	testTimeout    = time.Minute
	testBill       = "us-119-hr-7"
	testSupporters = 6
)

// windowA() is the first batch the test writes.
func windowA() time.Time { return time.Date(2026, time.November, 28, 10, 0, 0, 0, time.UTC) }

// testEnv is a migrated schema of the test database, a data directory, and
// the job's environment pointing at both.
type testEnv struct {
	signals *postgres.Signals
	audit   *postgres.Snapshots
	public  *fsdocs.Store
	getenv  func(string) string
	next    int
}

// createSchema makes a schema in the test database and drops it when the test ends.
func createSchema(t *testing.T, dsn string) string {
	t.Helper()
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
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), dsn)
		if err != nil {
			return
		}
		defer func() { _ = c.Close(context.Background()) }()
		_, _ = c.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	})
	return schema
}

// schemaDSN is dsn with the schema as its search_path, the way the job connects.
func schemaDSN(t *testing.T, dsn, schema string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dsn := os.Getenv(envTestDSN)
	if dsn == "" {
		if os.Getenv(envRequire) == "1" {
			t.Fatalf("%s is not set and %s=1", envTestDSN, envRequire)
		}
		t.Skipf("%s not set: start the postgres container", envTestDSN)
	}
	schema := createSchema(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, Schema: schema, MaxConns: 2})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	dir := t.TempDir()
	public, err := fsdocs.New(fsdocs.Config{Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{envDSN: schemaDSN(t, dsn, schema), envDataDir: dir, "OTEL_SDK_DISABLED": "true"}
	return &testEnv{
		signals: postgres.NewSignals(db), audit: postgres.NewSnapshots(db), public: public,
		getenv: func(k string) string { return env[k] },
	}
}

// add stores n active signals of one fake person each.
func (e *testEnv) add(t *testing.T, item data.ItemRef, n int) []write.SignalKey {
	t.Helper()
	keys := make([]write.SignalKey, 0, n)
	for range n {
		e.next++
		k := data.Keyed{Version: 1, Hex: fmt.Sprintf("key%04d", e.next)}
		sig := write.Signal{
			Key: k, Item: item, Value: write.SignalSupport, CreatedDay: windowA().Truncate(24 * time.Hour),
		}
		if err := e.signals.Create(context.Background(), sig); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	return keys
}

func (e *testEnv) batch(t *testing.T, window time.Time) {
	t.Helper()
	var out bytes.Buffer
	args := []string{"--window", window.Format(time.RFC3339)}
	if err := run(args, e.getenv, &out); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func (e *testEnv) published(t *testing.T, item data.ItemRef) data.CountSnapshot {
	t.Helper()
	pub, err := e.public.LatestSnapshot(context.Background(), item)
	if err != nil {
		t.Fatalf("public %s: %v", item, err)
	}
	aud, err := e.audit.LatestSnapshot(context.Background(), item)
	if err != nil {
		t.Fatalf("audit %s: %v", item, err)
	}
	if pub != aud {
		t.Fatalf("%s: public %+v differs from the audit record %+v", item, pub, aud)
	}
	return pub
}

// TestJobWritesAuditAndPublicSnapshotsAndHidesOneSignalChanges runs the real
// job on Postgres and the data directory: counts below N are suppressed,
// every public snapshot matches the audit row, and a person adding and then
// withdrawing a signal inside one batch window moves nothing.
func TestJobWritesAuditAndPublicSnapshotsAndHidesOneSignalChanges(t *testing.T) {
	t.Parallel()
	e := newTestEnv(t)
	// A markup request is published at N or more; a reason tag with no Oppose published beside it is "fewer than N".
	rider := data.ItemRef{Kind: data.ItemMarkupRequest, ID: testBill}
	markup := data.ReasonItem(testBill, data.ReasonTooComplex)
	e.add(t, rider, testSupporters)
	e.add(t, markup, testSupporters)
	e.batch(t, windowA())

	before := e.published(t, rider)
	if before.Suppressed || before.Published != testSupporters || before.Bill != testBill || before.Threshold != 5 {
		t.Fatalf("rider = %+v", before)
	}
	if got := e.published(t, markup); !got.Suppressed || got.Published != 0 {
		t.Fatalf("markup = %+v, want suppressed", got)
	}

	// One test account adds and withdraws a signal inside the window.
	tester := e.add(t, rider, 1)
	if err := e.signals.Withdraw(context.Background(), tester[0]); err != nil {
		t.Fatal(err)
	}
	e.wantUnchanged(t, rider, before, "inside the window")
	// A rerun of the same window keeps what was published; the next batch has the same total.
	e.batch(t, windowA())
	e.wantUnchanged(t, rider, before, "after a rerun of the window")
	e.batch(t, windowA().Add(time.Hour))
	if got := e.published(t, rider); got.Published != before.Published || !got.Batch.Equal(windowA().Add(time.Hour)) {
		t.Fatalf("next batch = %+v, want the same total %d", got, before.Published)
	}
}

// wantUnchanged fails when the published snapshot of item is not want.
func (e *testEnv) wantUnchanged(t *testing.T, item data.ItemRef, want data.CountSnapshot, when string) {
	t.Helper()
	if got := e.published(t, item); got != want {
		t.Fatalf("published count moved %s: %+v -> %+v", when, want, got)
	}
}
