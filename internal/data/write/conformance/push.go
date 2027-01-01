package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// PushFactory returns a fresh PushSubscriptions and NotifyStates pair. Each
// call returns an empty store.
type PushFactory = func(t *testing.T) (write.PushSubscriptions, write.NotifyStates)

// Fixed identifiers and days used by the push suite.
const (
	pushIDOne    = "sub-1"
	pushIDTwo    = "sub-2"
	pushIDThree  = "sub-3"
	pushIDFour   = "sub-4"
	pushAcctA    = write.AccountID("acct-a")
	pushAcctB    = write.AccountID("acct-b")
	pushAcctC    = write.AccountID("acct-c")
	pushAcctNone = write.AccountID("acct-none")
	pushEndpoint = "https://push.example.test/endpoint"
	pushP256DH   = "p256dh-key-one"
	pushAuth     = "auth-secret-one"
	pushPageSize = 2
	// pushAcctACount is how many subscriptions account A holds in the seed.
	pushAcctACount           = 2
	dayCreated               = 2
	dayOK                    = 3
	dayLater                 = 4
	pushCaseEmptyID          = "empty id"
	pushCaseEmptyAcct        = "empty account"
	pushCaseEmptyEndpoint    = "empty endpoint"
	pushCaseRoundTrip        = "put and list round trip decrypted values"
	pushCaseReplace          = "put replaces by id"
	pushCaseInvalid          = "invalid put is invalid"
	pushCaseDelete           = "delete and delete missing"
	pushCaseDeleteForAccount = "delete for account counts and spares others"
	pushCaseMarkOK           = "mark ok updates the day and missing is not found"
	pushCaseListAccounts     = "list accounts is distinct, sorted, and paged"
	pushCaseNotify           = "notify state round trip"
)

// pushDay returns UTC midnight of a day in November 2026.
func pushDay(d int) time.Time {
	return time.Date(2026, time.November, d, 0, 0, 0, 0, time.UTC)
}

// pushSub returns a valid subscription for an id and account.
func pushSub(id string, acct write.AccountID, endpoint string) write.PushSubscription {
	return write.PushSubscription{
		ID:         id,
		AccountID:  acct,
		Endpoint:   endpoint,
		P256DH:     pushP256DH,
		Auth:       pushAuth,
		CreatedDay: pushDay(dayCreated),
		LastOKDay:  pushDay(dayCreated),
	}
}

// Push runs the PushSubscriptions and NotifyStates suite.
func Push(t *testing.T, factory PushFactory) {
	t.Helper()
	cases := []struct {
		name string
		run  func(*testing.T, PushFactory)
	}{
		{pushCaseRoundTrip, pushRoundTrip},
		{pushCaseReplace, pushReplace},
		{pushCaseInvalid, pushInvalid},
		{pushCaseDelete, pushDelete},
		{pushCaseDeleteForAccount, pushDeleteForAccount},
		{pushCaseMarkOK, pushMarkOK},
		{pushCaseListAccounts, pushListAccounts},
		{pushCaseNotify, pushNotify},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, factory)
		})
	}
}

func pushRoundTrip(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	want := pushSub(pushIDOne, pushAcctA, pushEndpoint)
	if err := subs.Put(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := subs.ListForAccount(ctx, pushAcctA)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("list: got %d subscriptions, want 1", len(got))
	}
	checkSameSub(t, got[0], want)
}

// checkSameSub fails t unless got holds the same values as want.
func checkSameSub(t *testing.T, got, want write.PushSubscription) {
	t.Helper()
	if got.ID != want.ID || got.AccountID != want.AccountID || got.Endpoint != want.Endpoint ||
		got.P256DH != want.P256DH || got.Auth != want.Auth {
		t.Fatalf("decrypted values differ: got %+v want %+v", got, want)
	}
	if !got.CreatedDay.Equal(want.CreatedDay) || !got.LastOKDay.Equal(want.LastOKDay) {
		t.Fatalf("days differ: got %+v want %+v", got, want)
	}
}

func pushReplace(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	if err := subs.Put(ctx, pushSub(pushIDOne, pushAcctA, pushEndpoint)); err != nil {
		t.Fatal(err)
	}
	if err := subs.Put(ctx, pushSub(pushIDOne, pushAcctA, pushEndpoint+"/new")); err != nil {
		t.Fatal(err)
	}
	got, err := subs.ListForAccount(ctx, pushAcctA)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Endpoint != pushEndpoint+"/new" {
		t.Fatalf("replace: got %+v", got)
	}
}

func pushInvalid(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	noID := pushSub("", pushAcctA, pushEndpoint)
	noAcct := pushSub(pushIDOne, "", pushEndpoint)
	noEndpoint := pushSub(pushIDOne, pushAcctA, "")
	for name, s := range map[string]write.PushSubscription{
		pushCaseEmptyID:       noID,
		pushCaseEmptyAcct:     noAcct,
		pushCaseEmptyEndpoint: noEndpoint,
	} {
		if err := subs.Put(ctx, s); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func pushDelete(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	if err := subs.Put(ctx, pushSub(pushIDOne, pushAcctA, pushEndpoint)); err != nil {
		t.Fatal(err)
	}
	if err := subs.Delete(ctx, pushIDOne); err != nil {
		t.Fatalf("delete existing: %v", err)
	}
	if err := subs.Delete(ctx, pushIDOne); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("delete missing: got %v, want ErrNotFound", err)
	}
	got, err := subs.ListForAccount(ctx, pushAcctA)
	if err != nil || len(got) != 0 {
		t.Fatalf("after delete: %+v %v", got, err)
	}
}

// pushSeedAccounts stores two subscriptions for account A and one for B.
func pushSeedAccounts(t *testing.T, subs write.PushSubscriptions) {
	t.Helper()
	ctx := context.Background()
	seed := []write.PushSubscription{
		pushSub(pushIDOne, pushAcctA, pushEndpoint),
		pushSub(pushIDTwo, pushAcctA, pushEndpoint+"/two"),
		pushSub(pushIDThree, pushAcctB, pushEndpoint+"/three"),
	}
	for _, s := range seed {
		if err := subs.Put(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}

func pushDeleteForAccount(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	pushSeedAccounts(t, subs)
	n, err := subs.DeleteForAccount(ctx, pushAcctA)
	if err != nil {
		t.Fatal(err)
	}
	if n != pushAcctACount {
		t.Fatalf("delete for account: got %d, want %d", n, pushAcctACount)
	}
	mine, err := subs.ListForAccount(ctx, pushAcctA)
	if err != nil || len(mine) != 0 {
		t.Fatalf("account A after delete: %+v %v", mine, err)
	}
	others, err := subs.ListForAccount(ctx, pushAcctB)
	if err != nil || len(others) != 1 {
		t.Fatalf("account B untouched: %+v %v", others, err)
	}
}

func pushMarkOK(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	if err := subs.Put(ctx, pushSub(pushIDOne, pushAcctA, pushEndpoint)); err != nil {
		t.Fatal(err)
	}
	if err := subs.MarkOK(ctx, pushIDOne, pushDay(dayOK)); err != nil {
		t.Fatalf("mark ok: %v", err)
	}
	got, err := subs.ListForAccount(ctx, pushAcctA)
	if err != nil || len(got) != 1 {
		t.Fatalf("list after mark ok: %+v %v", got, err)
	}
	if !got[0].LastOKDay.Equal(pushDay(dayOK)) {
		t.Fatalf("last ok day: got %v, want %v", got[0].LastOKDay, pushDay(dayOK))
	}
	if err := subs.MarkOK(ctx, pushIDFour, pushDay(dayLater)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("mark ok missing: got %v, want ErrNotFound", err)
	}
}

// pushSeedAccountList stores subscriptions so that accounts C, A, and B have
// some, with A holding two, and the sorted account order is A, B, C.
func pushSeedAccountList(t *testing.T, subs write.PushSubscriptions) {
	t.Helper()
	ctx := context.Background()
	seed := []write.PushSubscription{
		pushSub(pushIDOne, pushAcctC, pushEndpoint),
		pushSub(pushIDTwo, pushAcctA, pushEndpoint+"/two"),
		pushSub(pushIDThree, pushAcctA, pushEndpoint+"/three"),
		pushSub(pushIDFour, pushAcctB, pushEndpoint+"/four"),
	}
	for _, s := range seed {
		if err := subs.Put(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}

func pushListAccounts(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	subs, _ := factory(t)
	pushSeedAccountList(t, subs)
	first, err := subs.ListAccounts(ctx, data.Page{Limit: pushPageSize})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != pushPageSize || first.Items[0] != pushAcctA || first.Items[1] != pushAcctB {
		t.Fatalf("first page: %+v", first)
	}
	if first.Next == "" {
		t.Fatal("first page has no next cursor")
	}
	second, err := subs.ListAccounts(ctx, data.Page{Cursor: first.Next, Limit: pushPageSize})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0] != pushAcctC || second.Next != "" {
		t.Fatalf("second page: %+v", second)
	}
}

func pushNotify(t *testing.T, factory PushFactory) {
	t.Helper()
	ctx := context.Background()
	_, notify := factory(t)
	checkUnknownNotify(ctx, t, notify)
	state := write.NotifyState{AccountID: pushAcctA, LastEventCursor: "ev-1", LastReadCursor: "rd-1"}
	if err := notify.Put(ctx, state); err != nil {
		t.Fatal(err)
	}
	if got, err := notify.Get(ctx, pushAcctA); err != nil || got != state {
		t.Fatalf("get after put: %+v %v", got, err)
	}
	state.LastEventCursor = "ev-2"
	if err := notify.Put(ctx, state); err != nil {
		t.Fatal(err)
	}
	if got, err := notify.Get(ctx, pushAcctA); err != nil || got != state {
		t.Fatalf("put replaces: got %+v %v want %+v", got, err, state)
	}
	if err := notify.Put(ctx, write.NotifyState{}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("empty account put: got %v, want ErrInvalid", err)
	}
	checkNotifyDeleted(ctx, t, notify)
}

// checkUnknownNotify fails t unless an account with no state has empty cursors.
func checkUnknownNotify(ctx context.Context, t *testing.T, notify write.NotifyStates) {
	t.Helper()
	empty, err := notify.Get(ctx, pushAcctNone)
	if err != nil {
		t.Fatalf("get unknown: %v", err)
	}
	if empty.AccountID != pushAcctNone || empty.LastEventCursor != "" || empty.LastReadCursor != "" {
		t.Fatalf("unknown account state: %+v", empty)
	}
}

// checkNotifyDeleted deletes the state of account A and fails t unless it reads back empty.
func checkNotifyDeleted(ctx context.Context, t *testing.T, notify write.NotifyStates) {
	t.Helper()
	if err := notify.Delete(ctx, pushAcctA); err != nil {
		t.Fatal(err)
	}
	got, err := notify.Get(ctx, pushAcctA)
	if err != nil || got.LastEventCursor != "" || got.LastReadCursor != "" {
		t.Fatalf("after delete: %+v %v", got, err)
	}
}
