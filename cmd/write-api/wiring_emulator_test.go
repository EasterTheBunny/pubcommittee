//go:build emulator

package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/firestore"
	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// emulatorDeps skips unless Postgres and the Firestore emulator are given
// (PC_REQUIRE_EMULATORS=1 turns a skip into a failure).
func emulatorDeps(t *testing.T) (*postgres.DB, *firestore.Store) {
	t.Helper()
	dsn := os.Getenv("PC_POSTGRES_DSN")
	if dsn == "" || os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		if os.Getenv("PC_REQUIRE_EMULATORS") == "1" {
			t.Fatal("PC_POSTGRES_DSN and FIRESTORE_EMULATOR_HOST are required and PC_REQUIRE_EMULATORS=1")
		}
		t.Skip("PC_POSTGRES_DSN or FIRESTORE_EMULATOR_HOST not set")
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	db, err := postgres.Open(t.Context(), postgres.Config{DSN: dsn, MaxConns: cloudMaxConns})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	docs, err := firestore.New(t.Context(), firestore.Config{Project: "pc-wire-" + hex.EncodeToString(b[:])})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docs.Close() })
	return db, docs
}

// TestCloudReviewPortsOnEmulators builds the review, moderation, and
// notification ports the way the gcp wiring does, on the Firestore emulator
// and Postgres, starts the service on them, and uses each store once.
func TestCloudReviewPortsOnEmulators(t *testing.T) {
	db, docs := emulatorDeps(t)
	t.Setenv("OTEL_SDK_DISABLED", "true")
	tel, err := telemetry.Setup(telemetry.Options{Kind: telemetry.KindService, ServiceName: "write-api", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	review, moderation, notify := cloudReview(tel, db, &cloudports.Ports{Docs: docs}, testVAPIDPublic())
	s, err := cloudConfig(cloudEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if s.cfg.Providers, err = cloudProviders(t.Context(), s, fakeSecrets{
		testGoogleRef: "fake-google-secret", testFacebookRef: "fake-facebook-secret",
	}); err != nil {
		t.Fatal(err)
	}
	keys, err := localkeys.New(localkeys.Config{Secret: []byte("test-only-secret-0123456789abcdef")})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := writeapi.New(t.Context(), writeapi.Deps{
		Ports: postgres.NewPrivatePorts(db, keys), Review: review, Moderation: moderation, Notify: notify, Config: s.cfg,
	})
	if err != nil {
		t.Fatalf("service on the cloud ports: %v", err)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/push/public-key", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("push public key route = %d, want 200", rec.Code)
	}
	useStores(t, review, moderation)
}

// useStores writes and reads one thread, one flag, and one moderator action.
func useStores(t *testing.T, review *writeapi.ReviewPorts, moderation *writeapi.ModerationPorts) {
	t.Helper()
	ctx := t.Context()
	day := time.Now().UTC().Truncate(24 * time.Hour)
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(b[:])
	// A key of its own, so a rerun on the same database never meets an earlier flag of the same reporter.
	key := data.Keyed{Version: 1, Hex: id}
	ver := data.VersionRef{Bill: data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 7}, Version: "ih"}
	thread := data.Thread{
		ID: "th-1", Anchor: data.Anchor{Version: ver, Section: []string{"1"}, From: 1, To: 1},
		AuthorPseudonym: "pseud", AuthorKey: key, Day: day,
	}
	root := data.Comment{ID: "c-1", ThreadID: "th-1", AuthorPseudonym: "pseud", AuthorKey: key, Body: "why?", Day: day}
	if err := review.Items.CreateThread(ctx, thread, root); err != nil {
		t.Fatalf("create thread: %v", err)
	}
	if c, err := review.Reader.ListComments(ctx, "th-1", data.Page{}); err != nil || len(c.Items) != 1 {
		t.Fatalf("comments = %+v, %v", c.Items, err)
	}
	flag := write.Flag{ID: "f-" + id, ReporterKey: key, Target: "comment/c-1", Rule: "r1", Day: day, State: write.FlagOpen}
	if err := moderation.Flags.Create(ctx, flag); err != nil {
		t.Fatalf("flag: %v", err)
	}
	act := write.ModAction{ID: "a-" + id, ActorKey: key, Kind: write.ModRemoval, Target: "comment/c-1", Rule: "r1", At: time.Now().UTC()}
	if err := moderation.Actions.Record(ctx, act); err != nil {
		t.Fatalf("action: %v", err)
	}
	if got, err := moderation.Actions.Get(ctx, act.ID); err != nil || got.Target != act.Target {
		t.Fatalf("action = %+v, %v", got, err)
	}
}
