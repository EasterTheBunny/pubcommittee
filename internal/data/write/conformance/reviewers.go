package conformance

import (
	"context"
	"errors"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed values for the Reviewers suite.
const (
	revBillOne   = "bill-a"
	revBillTwo   = "bill-b"
	revBillThree = "bill-c"
	revBillNone  = "bill-none"
	revDayBefore = 2
	revCountOne  = 1
	revCountTwo  = 2
	revCountTri  = 3
)

// reviewersFactory returns a fresh reviewer port.
type reviewersFactory = func(t *testing.T) write.Reviewers

// Reviewers runs the Reviewers suite. Each case gets a fresh port from factory.
func Reviewers(t *testing.T, factory func(t *testing.T) write.Reviewers) {
	t.Helper()
	t.Run("record then count up to the day", func(t *testing.T) {
		t.Parallel()
		revRecordCount(t, factory)
	})
	t.Run("recording the same key twice keeps the first day", func(t *testing.T) {
		t.Parallel()
		revSameKey(t, factory)
	})
	t.Run("the same person on two bills is one reviewer per bill", func(t *testing.T) {
		t.Parallel()
		revTwoBills(t, factory)
	})
	t.Run("invalid reviewer is invalid", func(t *testing.T) {
		t.Parallel()
		revInvalid(t, factory)
	})
	t.Run("list bills is distinct, ordered, and paged", func(t *testing.T) {
		t.Parallel()
		revListBills(t, factory)
	})
	t.Run("list for bill is ordered by key, paged, and keeps the first day", func(t *testing.T) {
		t.Parallel()
		revListForBill(t, factory)
	})
}

// revKey returns a fake reviewer key with the given hex.
func revKey(hex string) write.ReviewerKey {
	return data.Keyed{Version: sigKeyVersion, Hex: hex}
}

// revOf returns a reviewer with a fake key who first acted on a bill on day.
func revOf(hex, bill string, day int) write.Reviewer {
	return write.Reviewer{Key: revKey(hex), Bill: bill, FirstDay: sigDay(day)}
}

// revRecord records each reviewer and fails the test on any error.
func revRecord(ctx context.Context, t *testing.T, rv write.Reviewers, list ...write.Reviewer) {
	t.Helper()
	for _, r := range list {
		if err := rv.Record(ctx, r); err != nil {
			t.Fatalf("record %s on %s: %v", r.Key.Hex, r.Bill, err)
		}
	}
}

// revWantCount fails the test unless the count of bill up to day is want.
func revWantCount(ctx context.Context, t *testing.T, rv write.Reviewers, bill string, day, want int) {
	t.Helper()
	got, err := rv.Count(ctx, bill, sigDay(day))
	if err != nil {
		t.Fatalf("count %s until day %d: %v", bill, day, err)
	}
	if got != want {
		t.Fatalf("count %s until day %d = %d, want %d", bill, day, got, want)
	}
}

// revListAll pages through every reviewer of bill with pages of sigPageLimit,
// and fails the test on error, on an oversized page, or if the listing does not end.
func revListAll(t *testing.T, rv write.Reviewers, bill string) []write.Reviewer {
	t.Helper()
	var all []write.Reviewer
	cursor := ""
	for range sigMaxPages {
		page, err := rv.ListForBill(context.Background(), bill, data.Page{Cursor: cursor, Limit: sigPageLimit})
		if err != nil {
			t.Fatalf("list %s cursor %q: %v", bill, cursor, err)
		}
		if len(page.Items) > sigPageLimit {
			t.Fatalf("list %s: page of %d exceeds limit %d", bill, len(page.Items), sigPageLimit)
		}
		all = append(all, page.Items...)
		if page.Next == "" {
			return all
		}
		cursor = page.Next
	}
	t.Fatal("listing did not end")
	return nil
}

func revRecordCount(t *testing.T, factory reviewersFactory) {
	t.Helper()
	ctx := context.Background()
	rv := factory(t)
	revRecord(ctx, t, rv,
		revOf("k1", revBillOne, sigDayEarly),
		revOf("k2", revBillOne, sigDayMid),
		revOf("k3", revBillOne, sigDayCutoff),
	)
	revWantCount(ctx, t, rv, revBillOne, sigDayMid, revCountTwo)
	revWantCount(ctx, t, rv, revBillOne, sigDayCutoff, revCountTri)
	revWantCount(ctx, t, rv, revBillOne, revDayBefore, 0)
	revWantCount(ctx, t, rv, revBillNone, sigDayLate, 0)
}

func revSameKey(t *testing.T, factory reviewersFactory) {
	t.Helper()
	ctx := context.Background()
	rv := factory(t)
	revRecord(ctx, t, rv, revOf("k1", revBillOne, sigDayEarly))
	// The second record names a later day: it is a no-op, so the first day stays.
	revRecord(ctx, t, rv, revOf("k1", revBillOne, sigDayLate))
	revWantCount(ctx, t, rv, revBillOne, sigDayMid, revCountOne)
	revWantCount(ctx, t, rv, revBillOne, sigDayLate, revCountOne)
}

func revTwoBills(t *testing.T, factory reviewersFactory) {
	t.Helper()
	ctx := context.Background()
	rv := factory(t)
	// The key is per bill, so one person on two bills holds two keys.
	revRecord(ctx, t, rv,
		revOf("k1", revBillOne, sigDayEarly),
		revOf("k2", revBillTwo, sigDayEarly),
	)
	revWantCount(ctx, t, rv, revBillOne, sigDayLate, revCountOne)
	revWantCount(ctx, t, rv, revBillTwo, sigDayLate, revCountOne)
}

// revInvalidCases returns reviewers that Record must reject with ErrInvalid.
func revInvalidCases() map[string]write.Reviewer {
	return map[string]write.Reviewer{
		"zero key":   {Bill: revBillOne, FirstDay: sigDay(sigDayEarly)},
		"empty bill": {Key: revKey("k1"), FirstDay: sigDay(sigDayEarly)},
	}
}

func revInvalid(t *testing.T, factory reviewersFactory) {
	t.Helper()
	ctx := context.Background()
	rv := factory(t)
	for name, r := range revInvalidCases() {
		if err := rv.Record(ctx, r); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: record: %v, want ErrInvalid", name, err)
		}
	}
	revWantCount(ctx, t, rv, revBillOne, sigDayLate, 0)
}

func revListBills(t *testing.T, factory reviewersFactory) {
	t.Helper()
	ctx := context.Background()
	rv := factory(t)
	revRecord(ctx, t, rv,
		revOf("k1", revBillThree, sigDayEarly),
		revOf("k2", revBillOne, sigDayEarly),
		revOf("k3", revBillTwo, sigDayMid),
		revOf("k4", revBillOne, sigDayMid),
	)
	got := pageAll(t, func(p data.Page) (data.Paged[string], error) {
		return rv.ListBills(ctx, p)
	}, func(bill string) string { return bill })
	wantHexes(t, got, []string{revBillOne, revBillTwo, revBillThree})
}

func revListForBill(t *testing.T, factory reviewersFactory) {
	t.Helper()
	ctx := context.Background()
	rv := factory(t)
	revRecord(ctx, t, rv,
		revOf("k3", revBillOne, sigDayEarly),
		revOf("k1", revBillOne, sigDayMid),
		revOf("k5", revBillOne, sigDayCutoff),
		revOf("k2", revBillOne, sigDayLate),
		revOf("k4", revBillOne, sigDayEarly),
		revOf("x9", revBillTwo, sigDayEarly),
	)
	got := revListAll(t, rv, revBillOne)
	hexes := make([]string, 0, len(got))
	for _, r := range got {
		hexes = append(hexes, r.Key.Hex)
	}
	wantHexes(t, hexes, []string{"k1", "k2", "k3", "k4", "k5"})
	firstDay := map[string]int{"k1": sigDayMid, "k2": sigDayLate, "k3": sigDayEarly, "k4": sigDayEarly, "k5": sigDayCutoff}
	for _, r := range got {
		want := revOf(r.Key.Hex, revBillOne, firstDay[r.Key.Hex])
		if r.Key != want.Key || r.Bill != want.Bill || !r.FirstDay.Equal(want.FirstDay) {
			t.Fatalf("reviewer %+v, want %+v", r, want)
		}
	}
}
