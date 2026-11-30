package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed values for the Signals suite.
const (
	sigKeyVersion    = 1
	sigYear          = 2026
	sigDayEarly      = 3
	sigDayMid        = 4
	sigDayCutoff     = 5
	sigDayLate       = 10
	sigTierOne       = write.Tier(1)
	sigPageLimit     = 2
	sigMaxPages      = 10
	sigReasonText    = "amend section 2"
	sigReasonUpdate  = "amend section 3"
	sigBadValue      = write.SignalValue("maybe")
	sigMissingHex    = "missing"
	sigBillOne       = 1
	sigBillTwo       = 2
	sigCutoffSupport = 2
	sigCutoffOppose  = 1
	sigLateOppose    = 2
	sigWithdrawTimes = 2
)

// signalsFactory returns a fresh signal ledger and request reason store.
type signalsFactory = func(t *testing.T) (write.Signals, write.RequestReasons)

// Signals runs the Signals and RequestReasons suite. Each case gets a fresh
// pair from factory.
func Signals(t *testing.T, factory signalsFactory) {
	t.Helper()
	t.Run("create and get", func(t *testing.T) {
		t.Parallel()
		sigCreateGet(t, factory)
	})
	t.Run("active signal with the same key conflicts", func(t *testing.T) {
		t.Parallel()
		sigConflict(t, factory)
	})
	t.Run("withdrawn signal is replaced by a new create", func(t *testing.T) {
		t.Parallel()
		sigRecreate(t, factory)
	})
	t.Run("invalid signal is invalid", func(t *testing.T) {
		t.Parallel()
		sigInvalid(t, factory)
	})
	t.Run("get and withdraw of a missing key are not found", func(t *testing.T) {
		t.Parallel()
		sigMissing(t, factory)
	})
	t.Run("withdraw twice is a no-op", func(t *testing.T) {
		t.Parallel()
		sigWithdrawTwice(t, factory)
	})
	t.Run("aggregate counts active signals up to the day", func(t *testing.T) {
		t.Parallel()
		sigAggregate(t, factory)
	})
	t.Run("list for item is ordered, paged, and keeps withdrawn", func(t *testing.T) {
		t.Parallel()
		sigListForItem(t, factory)
	})
	t.Run("replace sets the signal whatever is stored", func(t *testing.T) {
		t.Parallel()
		sigReplace(t, factory)
	})
	t.Run("apply sets and withdraws together", func(t *testing.T) {
		t.Parallel()
		sigApply(t, factory)
	})
	t.Run("list items is distinct, ordered, paged, and keeps withdrawn", func(t *testing.T) {
		t.Parallel()
		sigListItems(t, factory)
	})
	t.Run("request reasons put, replace, and delete", func(t *testing.T) {
		t.Parallel()
		reasonsPutDelete(t, factory)
	})
	t.Run("request reasons are paged per bill", func(t *testing.T) {
		t.Parallel()
		reasonsPaged(t, factory)
	})
}

// sigKey returns a fake signal key with the given hex.
func sigKey(hex string) write.SignalKey {
	return data.Keyed{Version: sigKeyVersion, Hex: hex}
}

// sigDay returns UTC midnight of a November 2026 day.
func sigDay(d int) time.Time {
	return time.Date(sigYear, time.November, d, 0, 0, 0, 0, time.UTC)
}

// sigItem returns a fake bill signal item.
func sigItem(id string) data.ItemRef {
	return data.ItemRef{Kind: data.ItemBillSignal, ID: id}
}

// sigBill returns a fake bill.
func sigBill(number int) data.BillRef {
	return data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: number}
}

// sigOf returns a signal with a fake key on an item.
func sigOf(hex string, item data.ItemRef, v write.SignalValue, day int) write.Signal {
	return write.Signal{
		Key:          sigKey(hex),
		Item:         item,
		Value:        v,
		TierAtSignal: sigTierOne,
		CreatedDay:   sigDay(day),
	}
}

// sameSignal reports whether two signals hold the same stored fields.
func sameSignal(a, b write.Signal) bool {
	return a.Key == b.Key && a.Item == b.Item && a.Value == b.Value &&
		a.TierAtSignal == b.TierAtSignal && a.CreatedDay.Equal(b.CreatedDay) && a.Withdrawn == b.Withdrawn
}

// seedSignals creates each signal and fails the test on any error.
func seedSignals(ctx context.Context, t *testing.T, sigs write.Signals, list ...write.Signal) {
	t.Helper()
	for _, s := range list {
		if err := sigs.Create(ctx, s); err != nil {
			t.Fatalf("create %s: %v", s.Key.Hex, err)
		}
	}
}

// pageAll follows the cursors of a listing until Next is empty and returns
// the hex of every item in order. It fails on a page over the limit or a
// listing that never ends.
func pageAll[T any](t *testing.T, fetch func(p data.Page) (data.Paged[T], error), hexOf func(T) string) []string {
	t.Helper()
	var got []string
	cursor := ""
	for range sigMaxPages {
		page, err := fetch(data.Page{Cursor: cursor, Limit: sigPageLimit})
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		if len(page.Items) > sigPageLimit {
			t.Fatalf("page has %d items, limit %d", len(page.Items), sigPageLimit)
		}
		for _, it := range page.Items {
			got = append(got, hexOf(it))
		}
		if page.Next == "" {
			return got
		}
		cursor = page.Next
	}
	t.Fatal("listing did not end")
	return nil
}

// wantHexes fails the test unless got equals want.
func wantHexes(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func sigCreateGet(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	s := sigOf("k1", sigItem("b1"), write.SignalSupport, sigDayEarly)
	if err := sigs.Create(ctx, s); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := sigs.Get(ctx, s.Key)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !sameSignal(got, s) {
		t.Fatalf("get returned %+v, want %+v", got, s)
	}
}

func sigConflict(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	item := sigItem("b1")
	seedSignals(ctx, t, sigs, sigOf("k1", item, write.SignalSupport, sigDayEarly))
	err := sigs.Create(ctx, sigOf("k1", item, write.SignalOppose, sigDayMid))
	if !errors.Is(err, data.ErrConflict) {
		t.Fatalf("second create: %v, want ErrConflict", err)
	}
	got, err := sigs.Get(ctx, sigKey("k1"))
	if err != nil || got.Value != write.SignalSupport {
		t.Fatalf("stored signal changed: %+v %v", got, err)
	}
}

func sigRecreate(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	item := sigItem("b1")
	seedSignals(ctx, t, sigs, sigOf("k1", item, write.SignalSupport, sigDayEarly))
	if err := sigs.Withdraw(ctx, sigKey("k1")); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	next := sigOf("k1", item, write.SignalOppose, sigDayMid)
	if err := sigs.Create(ctx, next); err != nil {
		t.Fatalf("create after withdraw: %v", err)
	}
	got, err := sigs.Get(ctx, sigKey("k1"))
	if err != nil || got.Withdrawn || !sameSignal(got, next) {
		t.Fatalf("recreated signal: %+v %v, want %+v active", got, err, next)
	}
	agg, err := sigs.Aggregate(ctx, item, sigDay(sigDayLate))
	if err != nil || agg != (write.Totals{Support: 0, Oppose: 1}) {
		t.Fatalf("aggregate after recreate: %+v %v", agg, err)
	}
}

// sigInvalidCases lists signals that Create must reject with ErrInvalid.
func sigInvalidCases() map[string]write.Signal {
	good := sigOf("k1", sigItem("b1"), write.SignalSupport, sigDayEarly)
	zeroKey := good
	zeroKey.Key = write.SignalKey{}
	badKind := good
	badKind.Item = data.ItemRef{Kind: "nope", ID: "b1"}
	emptyID := good
	emptyID.Item = data.ItemRef{Kind: data.ItemBillSignal, ID: ""}
	badValue := good
	badValue.Value = sigBadValue
	return map[string]write.Signal{
		"zero key":  zeroKey,
		"bad kind":  badKind,
		"empty id":  emptyID,
		"bad value": badValue,
	}
}

func sigInvalid(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	for name, s := range sigInvalidCases() {
		if err := sigs.Create(ctx, s); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: create: %v, want ErrInvalid", name, err)
		}
	}
}

func sigMissing(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	if _, err := sigs.Get(ctx, sigKey(sigMissingHex)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("get missing: %v, want ErrNotFound", err)
	}
	if err := sigs.Withdraw(ctx, sigKey(sigMissingHex)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("withdraw missing: %v, want ErrNotFound", err)
	}
}

func sigWithdrawTwice(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	seedSignals(ctx, t, sigs, sigOf("k1", sigItem("b1"), write.SignalSupport, sigDayEarly))
	for range sigWithdrawTimes {
		if err := sigs.Withdraw(ctx, sigKey("k1")); err != nil {
			t.Fatalf("withdraw: %v", err)
		}
	}
	got, err := sigs.Get(ctx, sigKey("k1"))
	if err != nil || !got.Withdrawn {
		t.Fatalf("after withdraw twice: %+v %v", got, err)
	}
}

func sigAggregate(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	item := sigItem("b1")
	other := sigItem("b2")
	seedSignals(ctx, t, sigs,
		sigOf("k1", item, write.SignalSupport, sigDayEarly),
		sigOf("k2", item, write.SignalSupport, sigDayMid),
		sigOf("k3", item, write.SignalOppose, sigDayCutoff),
		sigOf("k4", item, write.SignalOppose, sigDayLate),
		sigOf("k5", item, write.SignalSupport, sigDayEarly),
		sigOf("k6", other, write.SignalSupport, sigDayEarly),
	)
	if err := sigs.Withdraw(ctx, sigKey("k5")); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	got, err := sigs.Aggregate(ctx, item, sigDay(sigDayCutoff))
	if err != nil || got != (write.Totals{Support: sigCutoffSupport, Oppose: sigCutoffOppose}) {
		t.Fatalf("aggregate to cutoff: %+v %v, want support %d oppose %d",
			got, err, sigCutoffSupport, sigCutoffOppose)
	}
	got, err = sigs.Aggregate(ctx, item, sigDay(sigDayLate))
	if err != nil || got != (write.Totals{Support: sigCutoffSupport, Oppose: sigLateOppose}) {
		t.Fatalf("aggregate to late: %+v %v, want support %d oppose %d",
			got, err, sigCutoffSupport, sigLateOppose)
	}
}

func sigListForItem(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	item := sigItem("b1")
	seedSignals(ctx, t, sigs,
		sigOf("k3", item, write.SignalSupport, sigDayEarly),
		sigOf("k1", item, write.SignalOppose, sigDayEarly),
		sigOf("k5", item, write.SignalSupport, sigDayMid),
		sigOf("k2", item, write.SignalSupport, sigDayMid),
		sigOf("k4", item, write.SignalOppose, sigDayLate),
		sigOf("x9", sigItem("b2"), write.SignalSupport, sigDayEarly),
	)
	if err := sigs.Withdraw(ctx, sigKey("k2")); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	got := pageAll(t, func(p data.Page) (data.Paged[write.Signal], error) {
		return sigs.ListForItem(ctx, item, p)
	}, func(s write.Signal) string { return s.Key.Hex })
	wantHexes(t, got, []string{"k1", "k2", "k3", "k4", "k5"})
}

// reasonOf returns a request reason on a bill with a fake key.
func reasonOf(hex string, bill data.BillRef, text string) write.RequestReason {
	return write.RequestReason{Key: sigKey(hex), Bill: bill, Reason: text, CreatedDay: sigDay(sigDayEarly)}
}

func reasonsPutDelete(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	_, reasons := factory(t)
	bill := sigBill(sigBillOne)
	reasonsPutReplace(ctx, t, reasons, bill)
	reasonsDeleteK2(ctx, t, reasons, bill)
	if err := reasons.Put(ctx, write.RequestReason{Bill: bill}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("empty key put: %v, want ErrInvalid", err)
	}
}

// reasonsList returns the reasons of a bill, first page only.
func reasonsList(
	ctx context.Context, t *testing.T, reasons write.RequestReasons, bill data.BillRef,
) []write.RequestReason {
	t.Helper()
	page, err := reasons.ListForBill(ctx, bill, data.Page{})
	if err != nil {
		t.Fatalf("list reasons of %s: %v", bill.String(), err)
	}
	return page.Items
}

// reasonsPutReplace puts two reasons, replaces the first, and checks the list.
func reasonsPutReplace(ctx context.Context, t *testing.T, reasons write.RequestReasons, bill data.BillRef) {
	t.Helper()
	if err := reasons.Put(ctx, reasonOf("k1", bill, sigReasonText)); err != nil {
		t.Fatalf("put k1: %v", err)
	}
	if err := reasons.Put(ctx, reasonOf("k2", bill, sigReasonText)); err != nil {
		t.Fatalf("put k2: %v", err)
	}
	if err := reasons.Put(ctx, reasonOf("k1", bill, sigReasonUpdate)); err != nil {
		t.Fatalf("replace k1: %v", err)
	}
	items := reasonsList(ctx, t, reasons, bill)
	if len(items) != 2 || items[0].Reason != sigReasonUpdate {
		t.Fatalf("after replace: %+v", items)
	}
}

// reasonsDeleteK2 deletes k2 twice, then checks that only k1 and an empty
// other bill remain.
func reasonsDeleteK2(ctx context.Context, t *testing.T, reasons write.RequestReasons, bill data.BillRef) {
	t.Helper()
	if err := reasons.Delete(ctx, sigKey("k2")); err != nil {
		t.Fatalf("delete k2: %v", err)
	}
	if err := reasons.Delete(ctx, sigKey("k2")); err != nil {
		t.Fatalf("delete missing k2: %v", err)
	}
	items := reasonsList(ctx, t, reasons, bill)
	if len(items) != 1 || items[0].Key.Hex != "k1" {
		t.Fatalf("after delete: %+v", items)
	}
	if other := reasonsList(ctx, t, reasons, sigBill(sigBillTwo)); len(other) != 0 {
		t.Fatalf("other bill: %+v", other)
	}
}

func reasonsPaged(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	_, reasons := factory(t)
	bill := sigBill(sigBillOne)
	for _, hex := range []string{"k3", "k1", "k5", "k2", "k4"} {
		if err := reasons.Put(ctx, reasonOf(hex, bill, sigReasonText)); err != nil {
			t.Fatalf("put %s: %v", hex, err)
		}
	}
	if err := reasons.Put(ctx, reasonOf("k9", sigBill(sigBillTwo), sigReasonText)); err != nil {
		t.Fatalf("put other bill: %v", err)
	}
	got := pageAll(t, func(p data.Page) (data.Paged[write.RequestReason], error) {
		return reasons.ListForBill(ctx, bill, p)
	}, func(r write.RequestReason) string { return r.Key.Hex })
	wantHexes(t, got, []string{"k1", "k2", "k3", "k4", "k5"})
}

func sigReplace(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	item := sigItem("b1")
	// Nothing stored: Replace stores the signal.
	first := sigOf("k1", item, write.SignalSupport, sigDayEarly)
	if err := sigs.Replace(ctx, first); err != nil {
		t.Fatalf("replace of none: %v", err)
	}
	// An active one with another value: switched, never absent.
	second := sigOf("k1", item, write.SignalOppose, sigDayMid)
	if err := sigs.Replace(ctx, second); err != nil {
		t.Fatalf("replace of active: %v", err)
	}
	got, err := sigs.Get(ctx, second.Key)
	if err != nil || !sameSignal(got, second) {
		t.Fatalf("get after replace = %+v, %v; want %+v", got, err, second)
	}
	total, err := sigs.Aggregate(ctx, item, sigDay(sigDayLate))
	if err != nil || total != (write.Totals{Support: 0, Oppose: 1}) {
		t.Fatalf("aggregate after switch = %+v, %v", total, err)
	}
	sigReplaceWithdrawn(t, sigs, second)
}

// sigReplaceWithdrawn checks that Replace revives a withdrawn signal and refuses an invalid one.
func sigReplaceWithdrawn(t *testing.T, sigs write.Signals, second write.Signal) {
	t.Helper()
	ctx := context.Background()
	item := second.Item
	if err := sigs.Withdraw(ctx, second.Key); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	third := sigOf("k1", item, write.SignalSupport, sigDayCutoff)
	if err := sigs.Replace(ctx, third); err != nil {
		t.Fatalf("replace of withdrawn: %v", err)
	}
	if got, err := sigs.Get(ctx, third.Key); err != nil || !sameSignal(got, third) {
		t.Fatalf("get after revive = %+v, %v; want %+v", got, err, third)
	}
	if err := sigs.Replace(ctx, write.Signal{}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("replace of invalid signal: %v", err)
	}
}

// sigApply checks that Apply sets and withdraws in one call, skips a key with no signal, and refuses an
// invalid signal without changing anything.
func sigApply(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	item := sigItem("b1")
	reason := data.ItemRef{Kind: data.ItemOpposeReason, ID: "b1:too-complex"}
	old := sigOf("k1", item, write.SignalSupport, sigDayEarly)
	tag := sigOf("k2", reason, write.SignalSupport, sigDayEarly)
	if err := sigs.Create(ctx, tag); err != nil {
		t.Fatalf("create: %v", err)
	}
	next := sigOf("k1", item, write.SignalOppose, sigDayMid)
	if err := sigs.Apply(ctx, write.Change{
		Set: []write.Signal{old, next}, Withdraw: []write.SignalKey{tag.Key, sigKey("never-stored")},
	}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got, err := sigs.Get(ctx, next.Key); err != nil || !sameSignal(got, next) {
		t.Fatalf("get after apply = %+v, %v; want %+v", got, err, next)
	}
	if got, err := sigs.Get(ctx, tag.Key); err != nil || !got.Withdrawn {
		t.Fatalf("tag after apply = %+v, %v; want withdrawn", got, err)
	}
	bad := write.Change{Set: []write.Signal{sigOf("k3", item, write.SignalSupport, sigDayEarly), {}}}
	if err := sigs.Apply(ctx, bad); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("apply with an invalid signal: %v", err)
	}
	if _, err := sigs.Get(ctx, sigKey("k3")); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("a refused apply stored a signal: %v", err)
	}
}

func sigListItems(t *testing.T, factory signalsFactory) {
	t.Helper()
	ctx := context.Background()
	sigs, _ := factory(t)
	support := data.ItemRef{Kind: data.ItemSupport, ID: "s1"}
	seedSignals(ctx, t, sigs,
		sigOf("k1", sigItem("b2"), write.SignalSupport, sigDayEarly),
		sigOf("k2", sigItem("b2"), write.SignalOppose, sigDayEarly),
		sigOf("k3", sigItem("b1"), write.SignalSupport, sigDayEarly),
		sigOf("k4", support, write.SignalSupport, sigDayEarly),
	)
	// An item whose only signal is withdrawn is still listed.
	if err := sigs.Withdraw(ctx, sigKey("k4")); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	got := pageAll(t, func(p data.Page) (data.Paged[data.ItemRef], error) { return sigs.ListItems(ctx, p) },
		data.ItemRef.String)
	wantHexes(t, got, []string{"bill_signal/b1", "bill_signal/b2", "support/s1"})
}
