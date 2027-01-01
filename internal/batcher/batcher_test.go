package batcher_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	testBill      = "us-119-hr-7"
	testThreshold = 5
	testBrief     = 8
	suggID        = "sugg-1"
)

// batchA is the first batch the tests write.
func batchA() time.Time { return time.Date(2026, time.November, 28, 10, 0, 0, 0, time.UTC) }

// env is a ledger, the stores a batcher writes, and the reader of what it published.
type env struct {
	sigs   *memwrite.Signals
	audit  *memory.Store // the audit record (SQL in a real run)
	public *memory.Store // the public documents read-api serves
	deps   batcher.Deps
	cfg    batcher.Config
	next   int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{sigs: memwrite.NewSignals(), audit: memory.New(), public: memory.New()}
	ver := data.VersionRef{Bill: data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 7}, Version: "ih"}
	err := e.public.CreateSuggestion(context.Background(), data.Suggestion{
		ID: suggID, Anchor: data.Anchor{Version: ver, Section: []string{"1"}, From: 1, To: 1}, Replacement: "x",
	})
	if err != nil {
		t.Fatalf("seed suggestion: %v", err)
	}
	e.deps = batcher.Deps{
		Ports: write.BatchPorts{
			PrivatePorts: write.PrivatePorts{Signals: e.sigs}, Snapshots: e.audit, SnapshotStore: e.audit,
		},
		Reviews: e.public,
		Public:  e.public,
		Now:     func() time.Time { return batchA().Add(17 * time.Minute) },
	}
	e.cfg = batcher.Config{Interval: time.Hour, Threshold: testThreshold, BriefMinimum: testBrief}
	return e
}

// add stores n active signals of value v on item, each by a different fake person.
func (e *env) add(t *testing.T, item data.ItemRef, v write.SignalValue, n int) {
	t.Helper()
	for range n {
		e.next++
		sig := write.Signal{
			Key: data.Keyed{Version: 1, Hex: fmt.Sprintf("k%04d", e.next)}, Item: item, Value: v,
			CreatedDay: batchA().Truncate(24 * time.Hour),
		}
		if err := e.sigs.Create(context.Background(), sig); err != nil {
			t.Fatalf("create: %v", err)
		}
	}
}

func (e *env) run(t *testing.T, window time.Time, dry bool) batcher.Report {
	t.Helper()
	rep, err := batcher.Run(context.Background(), e.deps, e.cfg, batcher.Options{Window: window, DryRun: dry})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return rep
}

func (e *env) latest(t *testing.T, item data.ItemRef) data.CountSnapshot {
	t.Helper()
	s, err := e.public.LatestSnapshot(context.Background(), item)
	if err != nil {
		t.Fatalf("latest %s: %v", item, err)
	}
	return s
}

func billSignal() data.ItemRef { return data.ItemRef{Kind: data.ItemBillSignal, ID: testBill} }
func oppose() data.ItemRef     { return data.ItemRef{Kind: data.ItemBillSignal, ID: testBill + ":oppose"} }
func markup() data.ItemRef     { return data.ItemRef{Kind: data.ItemMarkupRequest, ID: testBill} }
func rider() data.ItemRef      { return data.ItemRef{Kind: data.ItemRiderTag, ID: testBill + ":2.1"} }
func support() data.ItemRef    { return data.ItemRef{Kind: data.ItemSupport, ID: suggID} }
func reason(tag string) data.ItemRef {
	return data.ItemRef{Kind: data.ItemOpposeReason, ID: testBill + ":" + tag}
}

func TestSmallCountsAreSuppressed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, markup(), write.SignalSupport, testThreshold-1)
	e.add(t, billSignal(), write.SignalSupport, testThreshold)
	e.add(t, billSignal(), write.SignalOppose, testThreshold+2)
	e.add(t, rider(), write.SignalSupport, testThreshold)
	rep := e.run(t, time.Time{}, false)
	if !rep.Batch.Equal(batchA()) || rep.Threshold != testThreshold {
		t.Fatalf("report = %+v", rep)
	}
	if got := e.latest(t, markup()); !got.Suppressed || got.Published != 0 || got.Bill != testBill {
		t.Fatalf("markup() = %+v, want suppressed", got)
	}
	if got := e.latest(t, rider()); got.Suppressed || got.Published != testThreshold || got.ShareBP == nil {
		t.Fatalf("rider() = %+v, want published %d with a share of the opposers", got, testThreshold)
	}
}

func TestBillSignalPairIsSuppressedTogether(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, billSignal(), write.SignalSupport, testThreshold+3)
	e.add(t, billSignal(), write.SignalOppose, 2)
	e.run(t, time.Time{}, false)
	for _, item := range []data.ItemRef{billSignal(), oppose()} {
		if got := e.latest(t, item); !got.Suppressed || got.Published != 0 {
			t.Fatalf("%s = %+v, want suppressed with its pair", item, got)
		}
	}
	// Next batch: both reach N, both are published with their exact counts.
	e.add(t, billSignal(), write.SignalOppose, testThreshold-2)
	e.run(t, batchA().Add(time.Hour), false)
	if s, o := e.latest(t, billSignal()), e.latest(t, oppose()); s.Published != testThreshold+3 || o.Published != testThreshold {
		t.Fatalf("support() %+v oppose() %+v", s, o)
	}
}

func TestSuggestionCountsCarryTheirBillAndBriefFlag(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, support(), write.SignalSupport, testBrief)
	e.run(t, time.Time{}, false)
	got := e.latest(t, support())
	if got.Bill != testBill || got.Published != testBrief || !got.BriefEligible {
		t.Fatalf("support() = %+v", got)
	}
	page, err := e.public.ListBillSnapshots(context.Background(), testBill, "", data.Page{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("bill listing = %+v, %v", page, err)
	}
}

// TestAddAndWithdrawInOneWindowChangesNothing is the M2 exit check: a person
// adding and withdrawing a signal inside one batch window leaves every
// published count as it was, and the published value never moves before the
// next batch.
func TestAddAndWithdrawInOneWindowChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, markup(), write.SignalSupport, testThreshold)
	e.run(t, time.Time{}, false)
	before := e.latest(t, markup())

	ctx := context.Background()
	tester := write.Signal{
		Key: data.Keyed{Version: 1, Hex: "tester"}, Item: markup(), Value: write.SignalSupport,
		CreatedDay: batchA().Truncate(24 * time.Hour),
	}
	if err := e.sigs.Create(ctx, tester); err != nil {
		t.Fatal(err)
	}
	if got := e.latest(t, markup()); got != before {
		t.Fatalf("published count moved on an add: %+v -> %+v", before, got)
	}
	if err := e.sigs.Withdraw(ctx, tester.Key); err != nil {
		t.Fatal(err)
	}
	if got := e.latest(t, markup()); got != before {
		t.Fatalf("published count moved on a withdrawal: %+v -> %+v", before, got)
	}
	// The next batch sees the same totals as the last.
	e.run(t, batchA().Add(time.Hour), false)
	next := e.latest(t, markup())
	if next.Published != before.Published || next.Suppressed != before.Suppressed {
		t.Fatalf("next batch = %+v, want the count of %+v", next, before)
	}
}

func TestRerunOfABatchKeepsWhatWasPublished(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, markup(), write.SignalSupport, testThreshold)
	e.run(t, time.Time{}, false)
	e.add(t, markup(), write.SignalSupport, 3)
	rep := e.run(t, time.Time{}, false)
	if rep.Existing != 1 {
		t.Fatalf("report = %+v, want 1 existing", rep)
	}
	if got := e.latest(t, markup()); got.Published != testThreshold {
		t.Fatalf("rerun changed the batch: %+v", got)
	}
}

func TestRerunRepublishesWhatThePublicStoreMissed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, markup(), write.SignalSupport, testThreshold)
	// A crash after the audit write and before the public one.
	e.deps.Public = nil
	e.run(t, time.Time{}, false)
	e.deps.Public = e.public
	e.add(t, markup(), write.SignalSupport, 2)
	e.run(t, time.Time{}, false)
	if got := e.latest(t, markup()); got.Published != testThreshold {
		t.Fatalf("public = %+v, want the audited count %d", got, testThreshold)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, markup(), write.SignalSupport, testThreshold)
	rep := e.run(t, time.Time{}, true)
	if !rep.DryRun || rep.Published != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if _, err := e.public.LatestSnapshot(context.Background(), markup()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("dry run wrote: %v", err)
	}
	if _, err := e.audit.LatestSnapshot(context.Background(), markup()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("dry run wrote the audit record: %v", err)
	}
}

func TestWindowBehindThePublishedBatchIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, markup(), write.SignalSupport, testThreshold)
	e.run(t, time.Time{}, false)
	_, err := batcher.Run(context.Background(), e.deps, e.cfg, batcher.Options{Window: batchA().Add(-time.Hour)})
	if !errors.Is(err, data.ErrConflict) {
		t.Fatalf("older window: %v, want ErrConflict", err)
	}
	_, err = batcher.Run(context.Background(), e.deps, e.cfg, batcher.Options{Window: batchA().Add(time.Minute)})
	if !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("window off the interval: %v, want ErrInvalid", err)
	}
}

func TestSnapshotsMatchPublishedCounts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, support(), write.SignalSupport, testThreshold+1)
	e.add(t, markup(), write.SignalSupport, 2)
	rep := e.run(t, time.Time{}, false)
	if rep.Published != 1 || rep.Suppressed != 1 {
		t.Fatalf("report = %+v", rep)
	}
	for item, want := range map[data.ItemRef]data.CountSnapshot{
		support(): {Item: support(), Batch: batchA(), Published: testThreshold + 1, Bill: testBill, Threshold: testThreshold},
		markup():  {Item: markup(), Batch: batchA(), Suppressed: true, Bill: testBill, Threshold: testThreshold},
	} {
		if got, audit := e.latest(t, item), mustLatest(t, e.audit, item); got != want || audit != want {
			t.Fatalf("%s: public %+v audit %+v, want %+v", item, got, audit, want)
		}
	}
}

func mustLatest(t *testing.T, s data.Snapshots, item data.ItemRef) data.CountSnapshot {
	t.Helper()
	got, err := s.LatestSnapshot(context.Background(), item)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestBadConfigIsInvalid(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, err := batcher.Run(context.Background(), e.deps, batcher.Config{Threshold: -1}, batcher.Options{})
	if !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("negative threshold: %v", err)
	}
}

// TestReasonsAndRidersAreSharesOfOpposers: each reason and rider section is published with a share of the oppose
// count of the same batch, and reads "fewer than N" whenever the count or the oppose count is below N (M2-23).
func TestReasonsAndRidersAreSharesOfOpposers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, billSignal(), write.SignalSupport, testThreshold)
	e.add(t, billSignal(), write.SignalOppose, 10)
	e.add(t, reason(data.ReasonTooComplex), write.SignalSupport, 5)
	e.add(t, reason(data.ReasonUnrelatedRiders), write.SignalSupport, 4)
	e.add(t, rider(), write.SignalSupport, 10)
	e.run(t, time.Time{}, false)
	wantShare(t, e.latest(t, reason(data.ReasonTooComplex)), 5, 5000)
	if got := e.latest(t, reason(data.ReasonUnrelatedRiders)); !got.Suppressed || got.Published != 0 || got.ShareBP != nil {
		t.Fatalf("a reason below N = %+v, want suppressed with no share", got)
	}
	wantShare(t, e.latest(t, rider()), 10, 10000)
	// Audit rows match the public ones.
	for _, it := range []data.ItemRef{reason(data.ReasonTooComplex), reason(data.ReasonUnrelatedRiders), rider()} {
		if p, a := e.latest(t, it), mustLatest(t, e.audit, it); p.Published != a.Published || p.Suppressed != a.Suppressed ||
			!data.SameShare(p, a) {
			t.Fatalf("%s: public %+v audit %+v", it, p, a)
		}
	}
}

// wantShare fails unless the snapshot is published as n with the share in basis points.
func wantShare(t *testing.T, got data.CountSnapshot, n, bp int) {
	t.Helper()
	if got.Suppressed || got.Published != n || got.ShareBP == nil || *got.ShareBP != bp {
		t.Fatalf("%s = %+v, want %d at %d bp", got.Item, got, n, bp)
	}
}

// TestReasonCountsAreSuppressedWithAFewOpposers: enough people gave a reason, but too few opposed: both numbers read
// "fewer than N", so a reason never reveals the oppose count.
func TestReasonCountsAreSuppressedWithAFewOpposers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, billSignal(), write.SignalSupport, testThreshold)
	e.add(t, billSignal(), write.SignalOppose, testThreshold-1)
	e.add(t, reason(data.ReasonTooComplex), write.SignalSupport, testThreshold-1)
	e.add(t, rider(), write.SignalSupport, testThreshold)
	e.run(t, time.Time{}, false)
	for _, it := range []data.ItemRef{oppose(), reason(data.ReasonTooComplex), rider()} {
		if got := e.latest(t, it); !got.Suppressed || got.Published != 0 || got.ShareBP != nil {
			t.Fatalf("%s = %+v, want suppressed", it, got)
		}
	}
}

// TestRiderWithoutAnOpposeDoesNotFailTheBatch: a rider tag left by the standalone route before M2-23 has no Oppose in
// its bill; the batch publishes it as "fewer than N" and finishes.
func TestRiderWithoutAnOpposeDoesNotFailTheBatch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.add(t, rider(), write.SignalSupport, testThreshold+1)
	rep := e.run(t, time.Time{}, false)
	if rep.Skipped != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if got := e.latest(t, rider()); !got.Suppressed || got.ShareBP != nil {
		t.Fatalf("orphan rider = %+v, want suppressed", got)
	}
}
