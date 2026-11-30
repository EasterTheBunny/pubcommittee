package batcher_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/firestore"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// cloudTimeout bounds the database work of the cloud cycle test.
const cloudTimeout = 2 * time.Minute

// cloudDeps skips unless both the Firestore emulator and Postgres are given
// (PC_REQUIRE_EMULATORS=1 and PC_REQUIRE_POSTGRES=1 turn a skip into a
// failure). It returns the Firestore store of a project of its own and a
// Postgres DB on a fresh schema.
func cloudDeps(t *testing.T) (*firestore.Store, *postgres.DB) {
	t.Helper()
	dsn := os.Getenv("PC_POSTGRES_DSN")
	if dsn == "" || os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		if os.Getenv("PC_REQUIRE_EMULATORS") == "1" && os.Getenv("PC_REQUIRE_POSTGRES") == "1" {
			t.Fatal("PC_POSTGRES_DSN or FIRESTORE_EMULATOR_HOST is not set")
		}
		t.Skip("PC_POSTGRES_DSN and FIRESTORE_EMULATOR_HOST are needed for the cloud cycle")
	}
	ctx, cancel := context.WithTimeout(context.Background(), cloudTimeout)
	defer cancel()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	db := freshDB(ctx, t, dsn, "t_"+hex.EncodeToString(b[:]))
	fsStore, err := firestore.New(ctx, firestore.Config{Project: "pc-cycle-" + hex.EncodeToString(b[:6])})
	if err != nil {
		t.Fatalf("firestore: %v", err)
	}
	t.Cleanup(func() { _ = fsStore.Close() })
	return fsStore, db
}

// freshDB returns a DB on a new migrated schema, dropped when the test ends.
func freshDB(ctx context.Context, t *testing.T, dsn, schema string) *postgres.DB {
	t.Helper()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, Schema: schema, MaxConns: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		cctx, ccancel := context.WithTimeout(context.WithoutCancel(ctx), cloudTimeout)
		defer ccancel()
		if c, err := pgx.Connect(cctx, dsn); err == nil {
			_, _ = c.Exec(cctx, "DROP SCHEMA "+schema+" CASCADE")
			_ = c.Close(cctx)
		}
	})
	return db
}

// cycleAnchor is the anchor the cycle's thread and suggestion share.
func cycleAnchor() data.Anchor {
	ver := data.VersionRef{Bill: data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 7}, Version: "ih"}
	return data.Anchor{Version: ver, Section: []string{"1"}, From: 1, To: 1}
}

// seedCycle stores a thread with its root comment and a suggested edit in Firestore, and
// testThreshold+1 supports of the suggestion in Postgres.
func seedCycle(t *testing.T, pub *firestore.Store, sigs *postgres.Signals) {
	t.Helper()
	ctx := t.Context()
	day := batchA().Truncate(24 * time.Hour)
	author := data.Keyed{Version: 1, Hex: "aa"}
	thread := data.Thread{ID: "th-1", Anchor: cycleAnchor(), AuthorPseudonym: "pseud", AuthorKey: author, Day: day}
	root := data.Comment{ID: "c-1", ThreadID: "th-1", AuthorPseudonym: "pseud", AuthorKey: author, Body: "why?", Day: day}
	if err := pub.CreateThread(ctx, thread, root); err != nil {
		t.Fatalf("create thread: %v", err)
	}
	sug := data.Suggestion{
		ID: suggID, Anchor: cycleAnchor(), Replacement: "x", AuthorPseudonym: "pseud", AuthorKey: author, Day: day,
	}
	if err := pub.CreateSuggestion(ctx, sug); err != nil {
		t.Fatalf("create suggestion: %v", err)
	}
	for i := range testThreshold + 1 {
		sig := write.Signal{
			Key:  data.Keyed{Version: 1, Hex: fmt.Sprintf("k%04d", i)},
			Item: support(), Value: write.SignalSupport, CreatedDay: day,
		}
		if err := sigs.Create(ctx, sig); err != nil {
			t.Fatalf("support %d: %v", i, err)
		}
	}
}

// TestReviewCycleOnCloudAdapters runs the review cycle through the cloud
// adapters (M2-28): a thread with a comment and a suggested edit go to
// Firestore, people's supports go to Postgres, the batcher publishes the counts
// as audit snapshots in Postgres and as public snapshots in Firestore, and the
// counts are read back through the public ports.
func TestReviewCycleOnCloudAdapters(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pub, db := cloudDeps(t)
	sigs := postgres.NewSignals(db)
	seedCycle(t, pub, sigs)
	audit := postgres.NewSnapshots(db)
	deps := batcher.Deps{
		Ports: write.BatchPorts{
			PrivatePorts: write.PrivatePorts{Signals: sigs}, Snapshots: audit, SnapshotStore: audit,
		},
		Reviews: pub,
		Public:  pub,
		Now:     func() time.Time { return batchA().Add(17 * time.Minute) },
	}
	cfg := batcher.Config{Interval: time.Hour, Threshold: testThreshold, BriefMinimum: testBrief}
	rep, err := batcher.Run(ctx, deps, cfg, batcher.Options{})
	if err != nil || rep.Items != 1 || rep.Published != 1 {
		t.Fatalf("report = %+v, %v; want one item published", rep, err)
	}
	if again, err := batcher.Run(ctx, deps, cfg, batcher.Options{}); err != nil || again.Existing != 1 {
		t.Fatalf("rerun = %+v, %v; want the snapshot kept", again, err)
	}
	checkCycleReads(t, pub)
}

// checkCycleReads reads the counts and the comment back through the public ports.
func checkCycleReads(t *testing.T, pub *firestore.Store) {
	t.Helper()
	ctx := t.Context()
	got, err := pub.LatestSnapshot(ctx, support())
	if err != nil || got.Suppressed || got.Published != testThreshold+1 || got.Bill != testBill {
		t.Fatalf("public snapshot = %+v, %v; want %d published for %s", got, err, testThreshold+1, testBill)
	}
	page, err := pub.ListBillSnapshots(ctx, testBill, "", data.Page{})
	if err != nil || len(page.Items) != 1 || page.Items[0].Published != testThreshold+1 {
		t.Fatalf("bill snapshots = %+v, %v", page.Items, err)
	}
	if c, err := pub.ListComments(ctx, "th-1", data.Page{}); err != nil || len(c.Items) != 1 {
		t.Fatalf("comments = %+v, %v", c.Items, err)
	}
}
