//go:build local

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fakenotify"
	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/adapters/webpush"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/notify"
)

const (
	envTestDSN  = "PC_POSTGRES_DSN"
	envRequire  = "PC_REQUIRE_POSTGRES"
	testTimeout = time.Minute
	suggID      = "s-private-item-id"
	endpoint    = "https://push.example.com/send/device-token"
	account     = write.AccountID("acct-test")
	other       = write.AccountID("acct-other")
)

// pgEnv is a migrated schema, the stores of the job, and a recording notifier.
type pgEnv struct {
	t      *testing.T
	admin  *pgx.Conn
	schema string
	ports  write.PrivatePorts
	docs   *fsdocs.Store
	push   *fakenotify.Notifier
	deps   notify.Deps
}

func newPGEnv(ctx context.Context, t *testing.T) *pgEnv {
	t.Helper()
	dsn := os.Getenv(envTestDSN)
	if dsn == "" {
		if os.Getenv(envRequire) == "1" {
			t.Fatalf("%s is not set and %s=1", envTestDSN, envRequire)
		}
		t.Skipf("%s not set: start the postgres container", envTestDSN)
	}
	admin, schema := newSchema(ctx, t, dsn)
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, Schema: schema, MaxConns: 2})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat("s", 40))})
	if err != nil {
		t.Fatal(err)
	}
	objects, docs, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &pgEnv{t: t, admin: admin, schema: schema, ports: postgres.NewPrivatePorts(db, keys), docs: docs}
	e.push = fakenotify.New()
	e.deps = notify.Deps{
		Ports:   write.BatchPorts{PrivatePorts: e.ports, Feed: objects},
		Reviews: docs, FeedStore: objects, Notifier: e.push,
		Now: func() time.Time { return time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC) },
	}
	return e
}

func (e *pgEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// seed gives one account a supported suggestion that then goes stale, and two
// accounts a device each.
func (e *pgEnv) seed() {
	e.t.Helper()
	day := time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)
	ver := data.VersionRef{Bill: data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 7}, Version: "ih"}
	e.must(e.docs.CreateSuggestion(e.t.Context(), data.Suggestion{
		ID: suggID, Replacement: "x", Anchor: data.Anchor{Version: ver, Section: []string{"1"}, From: 1, To: 1},
	}))
	item := data.ItemRef{Kind: data.ItemSupport, ID: suggID}
	e.must(e.ports.Signals.Create(e.t.Context(), write.Signal{
		Key: data.Keyed{Version: 1, Hex: "key0001"}, Item: item, Value: write.SignalSupport, CreatedDay: day,
	}))
	e.must(e.ports.MySignals.Put(e.t.Context(), account, write.MySignalEntry{Item: item, Value: write.SignalSupport}))
	for _, a := range []write.AccountID{account, other} {
		e.must(e.ports.PushSubscriptions.Put(e.t.Context(), write.PushSubscription{
			ID: "sub-" + string(a), AccountID: a, Endpoint: endpoint + string(a), P256DH: "k", Auth: "a", CreatedDay: day,
		}))
	}
	e.must(e.docs.SetStale(e.t.Context(), suggID, true))
}

// wantOnePushToTheSupporter checks one content-free push went to the supporter's device only.
func (e *pgEnv) wantOnePushToTheSupporter() {
	e.t.Helper()
	sent := e.push.Sent()
	if len(sent) != 1 || sent[0].Endpoint != endpoint+string(account) || sent[0].Payload != `{"kind":"updates"}` {
		e.t.Fatalf("sent %+v", sent)
	}
}

// wantDumpHoldsDevicesNotItems fails when a table holds an item id or a plain
// endpoint, and checks the dump shows both accounts' devices.
func (e *pgEnv) wantDumpHoldsDevicesNotItems() {
	e.t.Helper()
	for _, h := range scanTables(e.t.Context(), e.t, e.admin, e.schema, []string{suggID, "push.example.com", "device-token"}) {
		// The signals ledger names an item and an HMAC, never an account (M2-07): that is the
		// public total, not a person's list.
		if !strings.HasPrefix(h, "table signals holds "+suggID) {
			e.t.Error(h)
		}
	}
	rows, err := e.admin.Query(e.t.Context(), "SELECT count(*) FROM "+e.schema+".push_subscriptions")
	e.must(err)
	if n, err := pgx.CollectOneRow(rows, pgx.RowTo[int]); err != nil || n != 2 {
		e.t.Fatalf("the dump shows which accounts have devices: %d, %v", n, err)
	}
}

// TestJobOnPostgresSendsContentFreePushAndStoresNoItemList runs the real
// join on Postgres and the data directory with a recording notifier (nothing
// is sent to a push service). A tester's supported suggestion changes: one
// push with only {"kind":"updates"} reaches their device, none reaches
// another account, and a dump of every table shows which accounts have a
// device but holds no item id and no plain endpoint.
func TestJobOnPostgresSendsContentFreePushAndStoresNoItemList(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	e := newPGEnv(ctx, t)
	e.seed()
	rep, err := notify.Run(ctx, e.deps, notify.Options{})
	if err != nil || rep.Events != 1 || rep.Sent != 1 || rep.NothingNew != 1 || rep.Accounts != 2 {
		t.Fatalf("run: %+v, %v", rep, err)
	}
	e.wantOnePushToTheSupporter()
	if rep, err = notify.Run(ctx, e.deps, notify.Options{}); err != nil || rep.Sent != 0 || len(e.push.Sent()) != 1 {
		t.Fatalf("rerun: %+v, %v", rep, err)
	}
	e.wantDumpHoldsDevicesNotItems()
}

// TestInitVAPIDWritesAUsablePairOnceAndKeepsThePrivateKeyPrivate checks the
// development key pair: usable by the adapter, private key mode 0600, and an
// existing pair is kept.
func TestInitVAPIDWritesAUsablePairOnceAndKeepsThePrivateKeyPrivate(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "vapid")
	var out bytes.Buffer
	if err := initVAPID(dir, &out); err != nil {
		t.Fatal(err)
	}
	priv, err := fs.ReadFile(os.DirFS(dir), privateName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := webpush.New(webpush.Config{PrivateKey: strings.TrimSpace(string(priv)), Subject: defaultSubj}); err != nil {
		t.Fatalf("pair not usable: %v", err)
	}
	if st, err := os.Stat(filepath.Join(dir, privateName)); err != nil || st.Mode().Perm() != privateMode {
		t.Fatalf("private key mode: %v, %v", st, err)
	}
	pub, _ := fs.ReadFile(os.DirFS(dir), publicName)
	want, _ := webpush.PublicKey(strings.TrimSpace(string(priv)))
	if strings.TrimSpace(string(pub)) != want {
		t.Fatal("public key does not match the private key")
	}
	if err := initVAPID(dir, &out); err != nil {
		t.Fatal(err)
	}
	if again, _ := fs.ReadFile(os.DirFS(dir), privateName); !bytes.Equal(again, priv) {
		t.Fatal("an existing key pair was replaced")
	}
}

func newSchema(ctx context.Context, t *testing.T, dsn string) (*pgx.Conn, string) {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	schema := "t_" + hex.EncodeToString(b[:])
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		bg := context.WithoutCancel(ctx)
		_, _ = admin.Exec(bg, "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(bg)
	})
	return admin, schema
}

// scanTables returns a line for every row of every table that holds a banned
// text, read as the database dump would show it.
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
