package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed sizes and times for the Snapshots suite.
const (
	snapBatches   = 5 // hourly batches 0..4 per item
	snapPageLimit = 2
	snapMaxPages  = 10 // a listing that runs past this many pages is a loop
	snapYear      = 2026
	snapDay       = 27
	snapHourA     = 1
	snapHourB     = 2
	snapHourC     = 3
	snapCountA    = 5
	snapCountB    = 6
	snapBillID    = "bill-a"
	snapOtherID   = "bill-b"
	snapSupportID = "sugg-1"
	snapShareA    = 2500
	snapShareB    = 2600
)

// snapshotsFactory returns a fresh reader and writer over the same storage.
type snapshotsFactory = func(t *testing.T) (data.Snapshots, write.SnapshotStore)

// Snapshots runs the Snapshots suite. factory returns a fresh, empty reader and
// writer over the same storage for each case.
func Snapshots(t *testing.T, factory func(t *testing.T) (data.Snapshots, write.SnapshotStore)) {
	t.Helper()
	cases := []struct {
		name string
		run  func(t *testing.T, factory snapshotsFactory)
	}{
		{"put then latest", snapPutLatest},
		{"latest is newest batch regardless of write order", snapLatestNewest},
		{"list newest first and paged", snapListPaged},
		{"items are separate", snapItemsSeparate},
		{"identical re-put is no-op", snapIdenticalPut},
		{"different content in same batch is conflict", snapConflict},
		{"suppressed snapshot round trips with zero published", snapSuppressed},
		{"invalid snapshots are invalid", snapInvalid},
		{"latest of unknown item is not found", snapLatestUnknown},
		{"list of unknown item is empty", snapListUnknown},
		{"bill and brief flag round trip", snapBillFields},
		{"different bill or flag in same batch is conflict", snapBillConflict},
		{"bill listing is the newest batch, by kind and id, paged", snapBillList},
		{"bill listing of unknown bill is empty", snapBillListUnknown},
		{"share round trips and a different share in same batch is conflict", snapShare},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, factory)
		})
	}
}

// snapBatch returns the start of hour h of the suite's batch day, in UTC.
func snapBatch(h int) time.Time {
	return time.Date(snapYear, time.November, snapDay, h, 0, 0, 0, time.UTC)
}

// snapItem returns the bill-signal item with the given id.
func snapItem(id string) data.ItemRef {
	return data.ItemRef{Kind: data.ItemBillSignal, ID: id}
}

// snapOf returns a snapshot of item for hour h publishing count.
func snapOf(item data.ItemRef, h, count int) data.CountSnapshot {
	return data.CountSnapshot{Item: item, Batch: snapBatch(h), Published: count}
}

// snapSame reports whether two snapshots carry the same item, batch, and content.
func snapSame(a, b data.CountSnapshot) bool {
	return a.Item == b.Item && a.Batch.Equal(b.Batch) && a.Published == b.Published &&
		a.Suppressed == b.Suppressed && a.Bill == b.Bill && a.BriefEligible == b.BriefEligible &&
		a.Threshold == b.Threshold && data.SameShare(a, b)
}

// snapPut stores each snapshot in order and fails the test on error.
func snapPut(t *testing.T, w write.SnapshotStore, snaps ...data.CountSnapshot) {
	t.Helper()
	for _, s := range snaps {
		if err := w.PutSnapshot(context.Background(), s); err != nil {
			t.Fatalf("put %s batch %s: %v", s.Item, s.Batch, err)
		}
	}
}

// snapLatest returns the latest snapshot of item and fails the test on error.
func snapLatest(t *testing.T, r data.Snapshots, item data.ItemRef) data.CountSnapshot {
	t.Helper()
	got, err := r.LatestSnapshot(context.Background(), item)
	if err != nil {
		t.Fatalf("latest %s: %v", item, err)
	}
	return got
}

// snapListAll pages through every snapshot of item, newest first, with pages of
// snapPageLimit, and fails the test on error or if the listing does not end.
func snapListAll(t *testing.T, r data.Snapshots, item data.ItemRef) []data.CountSnapshot {
	t.Helper()
	var all []data.CountSnapshot
	cursor := ""
	for range snapMaxPages {
		page, err := r.ListSnapshots(context.Background(), item, data.Page{Cursor: cursor, Limit: snapPageLimit})
		if err != nil {
			t.Fatalf("list %s cursor %q: %v", item, cursor, err)
		}
		if len(page.Items) > snapPageLimit {
			t.Fatalf("list %s: page of %d exceeds limit %d", item, len(page.Items), snapPageLimit)
		}
		all = append(all, page.Items...)
		if page.Next == "" {
			return all
		}
		cursor = page.Next
	}
	t.Fatalf("list %s: more than %d pages", item, snapMaxPages)
	return nil
}

// snapWantSame fails the test unless got and want hold the same snapshots in order.
func snapWantSame(t *testing.T, got, want []data.CountSnapshot) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d snapshots, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !snapSame(got[i], want[i]) {
			t.Fatalf("snapshot %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// snapNewestFirst returns hourly snapshots of item for hours 0..snapBatches-1,
// newest first, publishing the hour as the count.
func snapNewestFirst(item data.ItemRef) []data.CountSnapshot {
	var want []data.CountSnapshot
	for h := snapBatches - 1; h >= 0; h-- {
		want = append(want, snapOf(item, h, h))
	}
	return want
}

func snapPutLatest(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	item := snapItem(snapBillID)
	want := snapOf(item, snapHourA, snapCountA)
	snapPut(t, w, want)
	if got := snapLatest(t, r, item); !snapSame(got, want) {
		t.Fatalf("latest = %+v, want %+v", got, want)
	}
}

func snapLatestNewest(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	item := snapItem(snapBillID)
	// Written out of order: the newest batch is not the last one written.
	snapPut(t, w,
		snapOf(item, snapHourB, snapHourB),
		snapOf(item, 0, 0),
		snapOf(item, snapBatches-1, snapBatches-1),
		snapOf(item, snapHourC, snapHourC),
	)
	want := snapOf(item, snapBatches-1, snapBatches-1)
	if got := snapLatest(t, r, item); !snapSame(got, want) {
		t.Fatalf("latest = %+v, want %+v", got, want)
	}
}

func snapListPaged(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	item := snapItem(snapBillID)
	for h := range snapBatches {
		snapPut(t, w, snapOf(item, h, h))
	}
	snapWantSame(t, snapListAll(t, r, item), snapNewestFirst(item))
}

func snapItemsSeparate(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	a := snapItem(snapBillID)
	b := snapItem(snapOtherID)
	other := data.ItemRef{Kind: data.ItemSupport, ID: snapSupportID}
	snapPut(t, w,
		snapOf(a, snapHourA, snapHourA),
		snapOf(b, snapHourC, snapHourC),
		snapOf(a, snapHourB, snapHourB),
		snapOf(other, 0, 0),
	)
	if got := snapLatest(t, r, a); !snapSame(got, snapOf(a, snapHourB, snapHourB)) {
		t.Fatalf("latest of a = %+v", got)
	}
	if got := snapLatest(t, r, b); !snapSame(got, snapOf(b, snapHourC, snapHourC)) {
		t.Fatalf("latest of b = %+v", got)
	}
	snapWantSame(t, snapListAll(t, r, a), []data.CountSnapshot{
		snapOf(a, snapHourB, snapHourB),
		snapOf(a, snapHourA, snapHourA),
	})
	snapWantSame(t, snapListAll(t, r, b), []data.CountSnapshot{snapOf(b, snapHourC, snapHourC)})
}

func snapIdenticalPut(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	item := snapItem(snapBillID)
	same := snapOf(item, snapHourA, snapCountA)
	snapPut(t, w, same, same)
	snapWantSame(t, snapListAll(t, r, item), []data.CountSnapshot{same})
}

func snapConflict(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	item := snapItem(snapBillID)
	snapPut(t, w, snapOf(item, snapHourA, snapCountA))
	if err := w.PutSnapshot(context.Background(), snapOf(item, snapHourA, snapCountB)); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("different content same batch: %v", err)
	}
	if got := snapLatest(t, r, item); !snapSame(got, snapOf(item, snapHourA, snapCountA)) {
		t.Fatalf("latest after conflict = %+v, want the first write", got)
	}
}

func snapSuppressed(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	item := snapItem(snapBillID)
	want := data.CountSnapshot{Item: item, Batch: snapBatch(snapHourB), Published: 0, Suppressed: true}
	snapPut(t, w, want)
	if got := snapLatest(t, r, item); !snapSame(got, want) {
		t.Fatalf("latest = %+v, want %+v", got, want)
	}
}

// snapInvalidCases returns snapshots that a writer must refuse with ErrInvalid.
func snapInvalidCases() map[string]data.CountSnapshot {
	valid := snapItem(snapBillID)
	return map[string]data.CountSnapshot{
		"unknown kind":          {Item: data.ItemRef{Kind: "bogus", ID: snapBillID}, Batch: snapBatch(0)},
		"empty item id":         {Item: data.ItemRef{Kind: data.ItemBillSignal}, Batch: snapBatch(0)},
		"zero batch":            {Item: valid},
		"negative published":    {Item: valid, Batch: snapBatch(0), Published: -1},
		"suppressed with count": {Item: valid, Batch: snapBatch(0), Published: 1, Suppressed: true},
		"suppressed and eligible": {
			Item: valid, Batch: snapBatch(0), Suppressed: true, BriefEligible: true,
		},
	}
}

func snapInvalid(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	_, w := factory(t)
	for name, s := range snapInvalidCases() {
		if err := w.PutSnapshot(context.Background(), s); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func snapLatestUnknown(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, _ := factory(t)
	if _, err := r.LatestSnapshot(context.Background(), snapItem(snapBillID)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("latest of unknown item: %v", err)
	}
}

func snapListUnknown(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, _ := factory(t)
	page, err := r.ListSnapshots(context.Background(), snapItem(snapBillID), data.Page{})
	if err != nil {
		t.Fatalf("list of unknown item: %v", err)
	}
	if len(page.Items) != 0 || page.Next != "" {
		t.Fatalf("list of unknown item = %+v, want empty", page)
	}
}

// snapBillItem returns a snapshot of a support item of bill for hour h.
func snapBillItem(bill, id string, h, count int) data.CountSnapshot {
	return data.CountSnapshot{
		Item:  data.ItemRef{Kind: data.ItemSupport, ID: id},
		Batch: snapBatch(h), Published: count, Bill: bill,
	}
}

func snapBillFields(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	want := snapBillItem(snapBillID, snapSupportID, snapHourA, snapCountA)
	want.BriefEligible = true
	want.Threshold = snapCountA
	snapPut(t, w, want)
	if got := snapLatest(t, r, want.Item); !snapSame(got, want) {
		t.Fatalf("latest = %+v, want %+v", got, want)
	}
}

func snapBillConflict(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	_, w := factory(t)
	first := snapBillItem(snapBillID, snapSupportID, snapHourA, snapCountA)
	snapPut(t, w, first)
	eligible := first
	eligible.BriefEligible = true
	for name, other := range map[string]data.CountSnapshot{
		"other bill": snapBillItem(snapOtherID, snapSupportID, snapHourA, snapCountA),
		"eligible":   eligible,
		"threshold":  withThreshold(first),
	} {
		if err := w.PutSnapshot(context.Background(), other); !errors.Is(err, data.ErrConflict) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func withThreshold(c data.CountSnapshot) data.CountSnapshot {
	c.Threshold = snapCountB
	return c
}

func snapBillList(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, w := factory(t)
	sig := data.CountSnapshot{
		Item:  data.ItemRef{Kind: data.ItemBillSignal, ID: snapBillID},
		Batch: snapBatch(snapHourB), Published: snapCountA, Bill: snapBillID,
	}
	// The older batch of the bill and another bill's items are not listed.
	snapPut(t, w,
		snapBillItem(snapBillID, "sugg-2", snapHourB, snapCountA),
		snapBillItem(snapBillID, snapSupportID, snapHourB, snapCountB),
		sig,
		snapBillItem(snapBillID, snapSupportID, snapHourA, snapCountA),
		snapBillItem(snapOtherID, "sugg-9", snapHourC, snapCountA),
	)
	want := []data.CountSnapshot{
		sig,
		snapBillItem(snapBillID, snapSupportID, snapHourB, snapCountB),
		snapBillItem(snapBillID, "sugg-2", snapHourB, snapCountA),
	}
	var got []data.CountSnapshot
	cursor := ""
	for range snapMaxPages {
		page, err := r.ListBillSnapshots(context.Background(), snapBillID, "",
			data.Page{Cursor: cursor, Limit: snapPageLimit})
		if err != nil {
			t.Fatalf("list bill: %v", err)
		}
		got = append(got, page.Items...)
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	snapWantSame(t, got, want)
	page, err := r.ListBillSnapshots(context.Background(), snapBillID, data.ItemSupport, data.Page{})
	if err != nil {
		t.Fatalf("list bill by kind: %v", err)
	}
	snapWantSame(t, page.Items, want[1:])
}

// snapShare checks that ShareBP round trips, that an identical re-put is a no-op,
// that a different share in the same batch conflicts, and that a suppressed
// snapshot never carries a share.
func snapShare(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	ctx := context.Background()
	r, w := factory(t)
	item := snapItem(snapBillID)
	first := snapOf(item, snapHourA, snapCountA)
	first.ShareBP = new(snapShareA)
	snapPut(t, w, first)
	got := snapLatest(t, r, item)
	if !snapSame(got, first) || got.ShareBP == nil || *got.ShareBP != snapShareA {
		t.Fatalf("latest = %+v, want share %d and %+v", got, snapShareA, first)
	}
	again := snapOf(item, snapHourA, snapCountA)
	again.ShareBP = new(snapShareA)
	snapPut(t, w, again)
	other := snapOf(item, snapHourA, snapCountA)
	other.ShareBP = new(snapShareB)
	if err := w.PutSnapshot(ctx, other); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("different share same batch: %v, want ErrConflict", err)
	}
	if after := snapLatest(t, r, item); !snapSame(after, first) {
		t.Fatalf("latest after conflict = %+v, want %+v", after, first)
	}
	suppressed := data.CountSnapshot{Item: item, Batch: snapBatch(snapHourB), Suppressed: true, ShareBP: new(snapShareA)}
	if err := w.PutSnapshot(ctx, suppressed); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("suppressed with share: %v, want ErrInvalid", err)
	}
}

func snapBillListUnknown(t *testing.T, factory snapshotsFactory) {
	t.Helper()
	r, _ := factory(t)
	page, err := r.ListBillSnapshots(context.Background(), snapBillID, "", data.Page{})
	if err != nil {
		t.Fatalf("list of unknown bill: %v", err)
	}
	if len(page.Items) != 0 || page.Next != "" {
		t.Fatalf("list of unknown bill = %+v, want empty", page)
	}
}
