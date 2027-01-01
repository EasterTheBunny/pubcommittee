package conformance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed identifiers, days, and case names used by the MySignals and privacy suites.
const (
	mySigAcctA         = write.AccountID("acct-a")
	mySigAcctB         = write.AccountID("acct-b")
	mySigAcctNone      = write.AccountID("acct-none")
	mySigCaseRoundTrip = "put and list round trip, sorted by item"
	mySigCaseReplace   = "put replaces the value of an item"
	mySigCaseRemove    = "remove deletes one entry"
	mySigCaseMissing   = "remove missing is not found"
	mySigCaseUnknown   = "list of unknown account is empty"
	mySigCaseDeleteAll = "delete all removes one list and spares others"
	mySigCaseInvalid   = "invalid entries are invalid"
	mySigCaseSeparate  = "accounts are separate"
	mySigItemS1        = "s1"
	mySigItemS2        = "s2"
	mySigRiderID       = "r1"
	mySigBadKind       = data.ItemKind("bogus")
	mySigBadValue      = write.SignalValue("maybe")
	privacyAlice       = write.AccountID("acct-alice")
	privacyBob         = write.AccountID("acct-bob")
	privacyItemS1      = "s1"
	privacyItemS2      = "s2"
	privacyItemS3      = "s3"
	privacyDayNum      = 2
)

// mySignalsFactory returns a fresh MySignals store. Each call returns an empty store.
type mySignalsFactory = func(t *testing.T) write.MySignals

// mySigItem returns a support item with the id.
func mySigItem(id string) data.ItemRef {
	return data.ItemRef{Kind: data.ItemSupport, ID: id}
}

// mySigPut puts one entry for the account and fails t on error.
func mySigPut(
	ctx context.Context, t *testing.T, ms write.MySignals,
	acct write.AccountID, item data.ItemRef, v write.SignalValue,
) {
	t.Helper()
	if err := ms.Put(ctx, acct, write.MySignalEntry{Item: item, Value: v}); err != nil {
		t.Fatalf("put %s: %v", item.String(), err)
	}
}

// mySigCheckList fails t unless the account's list is exactly want.
func mySigCheckList(
	ctx context.Context, t *testing.T, ms write.MySignals,
	acct write.AccountID, want []write.MySignalEntry,
) {
	t.Helper()
	got, err := ms.List(ctx, acct)
	if err != nil {
		t.Fatalf("list %s: %v", acct, err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("list %s: got %+v, want %+v", acct, got, want)
	}
}

// MySignals runs the MySignals suite. Each case gets its own store from factory.
func MySignals(t *testing.T, factory func(t *testing.T) write.MySignals) {
	t.Helper()
	cases := []struct {
		name string
		run  func(*testing.T, mySignalsFactory)
	}{
		{mySigCaseRoundTrip, mySigRoundTrip},
		{mySigCaseReplace, mySigReplace},
		{mySigCaseRemove, mySigRemove},
		{mySigCaseMissing, mySigRemoveMissing},
		{mySigCaseUnknown, mySigUnknownAccount},
		{mySigCaseDeleteAll, mySigDeleteAll},
		{mySigCaseInvalid, mySigInvalid},
		{mySigCaseSeparate, mySigSeparate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, factory)
		})
	}
}

func mySigRoundTrip(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	rider := data.ItemRef{Kind: data.ItemRiderTag, ID: mySigRiderID}
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS2), write.SignalSupport)
	mySigPut(ctx, t, ms, mySigAcctA, rider, write.SignalOppose)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS1), write.SignalSupport)
	mySigCheckList(ctx, t, ms, mySigAcctA, []write.MySignalEntry{
		{Item: rider, Value: write.SignalOppose},
		{Item: mySigItem(mySigItemS1), Value: write.SignalSupport},
		{Item: mySigItem(mySigItemS2), Value: write.SignalSupport},
	})
}

func mySigReplace(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS1), write.SignalSupport)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS1), write.SignalOppose)
	mySigCheckList(ctx, t, ms, mySigAcctA, []write.MySignalEntry{
		{Item: mySigItem(mySigItemS1), Value: write.SignalOppose},
	})
}

func mySigRemove(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS1), write.SignalSupport)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS2), write.SignalSupport)
	if err := ms.Remove(ctx, mySigAcctA, mySigItem(mySigItemS1)); err != nil {
		t.Fatalf("remove: %v", err)
	}
	mySigCheckList(ctx, t, ms, mySigAcctA, []write.MySignalEntry{
		{Item: mySigItem(mySigItemS2), Value: write.SignalSupport},
	})
}

func mySigRemoveMissing(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	if err := ms.Remove(ctx, mySigAcctA, mySigItem(mySigItemS1)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("remove with no list: got %v, want ErrNotFound", err)
	}
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS2), write.SignalSupport)
	if err := ms.Remove(ctx, mySigAcctA, mySigItem(mySigItemS1)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("remove missing item: got %v, want ErrNotFound", err)
	}
}

func mySigUnknownAccount(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	got, err := ms.List(ctx, mySigAcctNone)
	if err != nil {
		t.Fatalf("list unknown account: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("list unknown account: got %+v, want empty", got)
	}
}

func mySigDeleteAll(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS1), write.SignalSupport)
	mySigPut(ctx, t, ms, mySigAcctB, mySigItem(mySigItemS2), write.SignalSupport)
	if err := ms.DeleteAll(ctx, mySigAcctA); err != nil {
		t.Fatalf("delete all: %v", err)
	}
	mySigCheckList(ctx, t, ms, mySigAcctA, []write.MySignalEntry{})
	mySigCheckList(ctx, t, ms, mySigAcctB, []write.MySignalEntry{
		{Item: mySigItem(mySigItemS2), Value: write.SignalSupport},
	})
	if err := ms.DeleteAll(ctx, mySigAcctA); err != nil {
		t.Fatalf("delete all again: %v", err)
	}
	if err := ms.DeleteAll(ctx, mySigAcctNone); err != nil {
		t.Fatalf("delete all unknown account: %v", err)
	}
}

func mySigInvalid(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	cases := []struct {
		name  string
		acct  write.AccountID
		entry write.MySignalEntry
	}{
		{"empty account", "", write.MySignalEntry{Item: mySigItem(mySigItemS1), Value: write.SignalSupport}},
		{"unknown item kind", mySigAcctA, write.MySignalEntry{
			Item: data.ItemRef{Kind: mySigBadKind, ID: mySigItemS1}, Value: write.SignalSupport,
		}},
		{"empty item id", mySigAcctA, write.MySignalEntry{
			Item: data.ItemRef{Kind: data.ItemSupport}, Value: write.SignalSupport,
		}},
		{"unknown value", mySigAcctA, write.MySignalEntry{Item: mySigItem(mySigItemS1), Value: mySigBadValue}},
	}
	for _, c := range cases {
		if err := ms.Put(ctx, c.acct, c.entry); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: got %v, want ErrInvalid", c.name, err)
		}
	}
	mySigCheckList(ctx, t, ms, mySigAcctA, []write.MySignalEntry{})
}

func mySigSeparate(t *testing.T, factory mySignalsFactory) {
	t.Helper()
	ctx := context.Background()
	ms := factory(t)
	mySigPut(ctx, t, ms, mySigAcctA, mySigItem(mySigItemS1), write.SignalSupport)
	mySigPut(ctx, t, ms, mySigAcctB, mySigItem(mySigItemS1), write.SignalOppose)
	mySigCheckList(ctx, t, ms, mySigAcctA, []write.MySignalEntry{
		{Item: mySigItem(mySigItemS1), Value: write.SignalSupport},
	})
	mySigCheckList(ctx, t, ms, mySigAcctB, []write.MySignalEntry{
		{Item: mySigItem(mySigItemS1), Value: write.SignalOppose},
	})
	if err := ms.Remove(ctx, mySigAcctA, mySigItem(mySigItemS1)); err != nil {
		t.Fatalf("remove from A: %v", err)
	}
	mySigCheckList(ctx, t, ms, mySigAcctB, []write.MySignalEntry{
		{Item: mySigItem(mySigItemS1), Value: write.SignalOppose},
	})
}

// PrivacyEnv is the setup SignalPrivacy runs against. Keys and OtherKeys hold
// different secrets. Signals and MySignals are fresh; Signals keys its rows
// with Keys, and MySignals seals with Keys.
type PrivacyEnv struct {
	Keys      write.Keys
	OtherKeys write.Keys
	Signals   write.Signals
	MySignals write.MySignals
}

// privacyDay returns UTC midnight of the day the privacy suite signals on.
func privacyDay() time.Time {
	return time.Date(2026, time.November, privacyDayNum, 0, 0, 0, 0, time.UTC)
}

// privacyItem returns a support item with the id.
func privacyItem(id string) data.ItemRef {
	return data.ItemRef{Kind: data.ItemSupport, ID: id}
}

// privacyAliceItems are the items Alice signals.
func privacyAliceItems() []data.ItemRef {
	return []data.ItemRef{privacyItem(privacyItemS1), privacyItem(privacyItemS2)}
}

// privacyBobItems are the items Bob signals; s2 is shared with Alice.
func privacyBobItems() []data.ItemRef {
	return []data.ItemRef{privacyItem(privacyItemS2), privacyItem(privacyItemS3)}
}

// privacyAllItems are the items the suite checks every account against.
func privacyAllItems() []data.ItemRef {
	return []data.ItemRef{privacyItem(privacyItemS1), privacyItem(privacyItemS2), privacyItem(privacyItemS3)}
}

// privacySeedAccount stores a signal and a list entry for each item the account signals.
func privacySeedAccount(ctx context.Context, t *testing.T, env PrivacyEnv, acct write.AccountID, items []data.ItemRef) {
	t.Helper()
	for _, item := range items {
		key, err := write.NewSignalKey(ctx, env.Keys, acct, item)
		if err != nil {
			t.Fatalf("signal key %s: %v", item.String(), err)
		}
		sig := write.Signal{
			Key:          key,
			Item:         item,
			Value:        write.SignalSupport,
			TierAtSignal: 0,
			CreatedDay:   privacyDay(),
		}
		if err := env.Signals.Create(ctx, sig); err != nil {
			t.Fatalf("create signal %s: %v", item.String(), err)
		}
		mySigPut(ctx, t, env.MySignals, acct, item, write.SignalSupport)
	}
}

// privacyAllForItem returns every signal of the item, across all pages.
func privacyAllForItem(ctx context.Context, t *testing.T, sigs write.Signals, item data.ItemRef) []write.Signal {
	t.Helper()
	var out []write.Signal
	p := data.Page{}
	for {
		page, err := sigs.ListForItem(ctx, item, p)
		if err != nil {
			t.Fatalf("list signals of %s: %v", item.String(), err)
		}
		out = append(out, page.Items...)
		if page.Next == "" {
			return out
		}
		p.Cursor = page.Next
	}
}

// privacyCheckStoreAlone fails t if the signal store alone names an account
// or holds an account id as a key. It also fails t unless every seeded signal
// is present, so the check cannot pass on an empty store.
func privacyCheckStoreAlone(ctx context.Context, t *testing.T, env PrivacyEnv) {
	t.Helper()
	seen := 0
	for _, item := range privacyAllItems() {
		for _, sig := range privacyAllForItem(ctx, t, env.Signals, item) {
			seen++
			printed := fmt.Sprintf("%+v", sig)
			for _, acct := range []write.AccountID{privacyAlice, privacyBob} {
				if strings.Contains(printed, string(acct)) {
					t.Fatalf("signal of %s prints account id %s", item.String(), acct)
				}
				if sig.Key.Hex == string(acct) {
					t.Fatalf("signal of %s has account id %s as key", item.String(), acct)
				}
			}
		}
	}
	if want := len(privacyAliceItems()) + len(privacyBobItems()); seen != want {
		t.Fatalf("store alone: saw %d signals, want %d", seen, want)
	}
}

// privacyCheckWithoutKey fails t unless Alice's signals cannot be found with OtherKeys.
func privacyCheckWithoutKey(ctx context.Context, t *testing.T, env PrivacyEnv) {
	t.Helper()
	for _, item := range privacyAllItems() {
		key, err := write.NewSignalKey(ctx, env.OtherKeys, privacyAlice, item)
		if err != nil {
			t.Fatalf("other signal key %s: %v", item.String(), err)
		}
		if _, gerr := env.Signals.Get(ctx, key); !errors.Is(gerr, data.ErrNotFound) {
			t.Fatalf("get %s with other key: got %v, want ErrNotFound", item.String(), gerr)
		}
	}
}

// privacyCheckWithKey fails t unless the right key finds exactly Alice's items.
func privacyCheckWithKey(ctx context.Context, t *testing.T, env PrivacyEnv) {
	t.Helper()
	aliceItems := privacyAliceItems()
	for _, item := range privacyAllItems() {
		key, err := write.NewSignalKey(ctx, env.Keys, privacyAlice, item)
		if err != nil {
			t.Fatalf("signal key %s: %v", item.String(), err)
		}
		_, gerr := env.Signals.Get(ctx, key)
		found := gerr == nil
		if !found && !errors.Is(gerr, data.ErrNotFound) {
			t.Fatalf("get %s with right key: %v", item.String(), gerr)
		}
		if want := slices.Contains(aliceItems, item); found != want {
			t.Fatalf("get %s with right key: found %t, want %t", item.String(), found, want)
		}
	}
}

// privacyCheckMyList fails t unless Alice's own list holds exactly her items.
func privacyCheckMyList(ctx context.Context, t *testing.T, env PrivacyEnv) {
	t.Helper()
	want := make([]write.MySignalEntry, 0, len(privacyAliceItems()))
	for _, item := range privacyAliceItems() {
		want = append(want, write.MySignalEntry{Item: item, Value: write.SignalSupport})
	}
	mySigCheckList(ctx, t, env.MySignals, privacyAlice, want)
}

// SignalPrivacy runs the privacy suite against a fresh PrivacyEnv from factory.
// It checks that the signal store alone cannot say who signalled what, that
// the wrong key finds nothing, that the right key finds exactly the signalled
// items, and that the signer's own MySignals list is readable.
func SignalPrivacy(t *testing.T, factory func(t *testing.T) PrivacyEnv) {
	t.Helper()
	ctx := context.Background()
	env := factory(t)
	privacySeedAccount(ctx, t, env, privacyAlice, privacyAliceItems())
	privacySeedAccount(ctx, t, env, privacyBob, privacyBobItems())
	privacyCheckStoreAlone(ctx, t, env)
	privacyCheckWithoutKey(ctx, t, env)
	privacyCheckWithKey(ctx, t, env)
	privacyCheckMyList(ctx, t, env)
}
