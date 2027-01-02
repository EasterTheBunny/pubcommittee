package conformance

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/rekey"
)

// RotatingKeys is a write.Keys a test can switch to another version, the way
// a deployment with a new KMS_KEY_VERSION does, while the stores keep it.
type RotatingKeys struct {
	at  func(version int) write.Keys
	cur atomic.Pointer[write.Keys]
}

var _ write.Keys = (*RotatingKeys)(nil)

// NewRotatingKeys returns keys at the first version; at builds the keys of a
// version from one secret.
func NewRotatingKeys(at func(version int) write.Keys) *RotatingKeys {
	r := &RotatingKeys{at: at}
	r.Use(write.InitialKeyVer)
	return r
}

// Use makes version the current version.
func (r *RotatingKeys) Use(version int) {
	k := r.at(version)
	r.cur.Store(&k)
}

// HMAC implements write.Keys.
func (r *RotatingKeys) HMAC(ctx context.Context, n write.KeyName, version int, msg []byte) (data.Keyed, error) {
	return (*r.cur.Load()).HMAC(ctx, n, version, msg) //nolint:wrapcheck // a test double passing the call through
}

// Encrypt implements write.Keys.
func (r *RotatingKeys) Encrypt(ctx context.Context, n write.KeyName, plaintext []byte) (write.Sealed, error) {
	return (*r.cur.Load()).Encrypt(ctx, n, plaintext) //nolint:wrapcheck // a test double passing the call through
}

// Decrypt implements write.Keys.
func (r *RotatingKeys) Decrypt(ctx context.Context, n write.KeyName, s write.Sealed) ([]byte, error) {
	return (*r.cur.Load()).Decrypt(ctx, n, s) //nolint:wrapcheck // a test double passing the call through
}

// Fixed values for the Rekeyer suite.
const (
	rkAlice    = write.AccountID("acct-alice")
	rkBob      = write.AccountID("acct-bob")
	rkBill     = "us-119-hr-7"
	rkOtherTwo = "us-119-hr-8"
	rkBillNum  = 7
	rkNew      = 2
	rkNewer    = 3
	rkSubject  = "fake-subject-alice"
	rkEndpoint = "https://push.example.test/alice"
)

// RekeyFactory returns fresh private ports whose stores use keys.
type RekeyFactory = func(t *testing.T, keys write.Keys) write.PrivatePorts

// rkEnv is one case: the ports and the keys they use.
type rkEnv struct {
	t     *testing.T
	ports write.PrivatePorts
	keys  *RotatingKeys
}

// Rekeyer runs the Rekeyer suite and a whole rotation with the re-keying job.
// keysAt builds the keys of a version, always from the same secret.
func Rekeyer(t *testing.T, factory RekeyFactory, keysAt func(version int) write.Keys) {
	t.Helper()
	for name, run := range map[string]func(rkEnv){
		"a move keeps the signal and its reason":                  rkMoveSignal,
		"the row under the new key wins":                          rkNewRowWins,
		"rows at two older versions become one":                   rkTwoOldVersions,
		"a reviewer keeps the earlier first day":                  rkReviewerFirstDay,
		"an identity moves and signs in to the same account":      rkIdentity,
		"invalid moves are invalid":                               rkInvalidMoves,
		"the job moves every row and nobody is counted twice":     rkWholeRotation,
		"the job finds a signal that is not on the own list":      rkUnlistedSignal,
		"a dry run changes nothing":                               rkDryRun,
		"the job refuses keys that are not at the version it got": rkWrongVersion,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			keys := NewRotatingKeys(keysAt)
			run(rkEnv{t: t, ports: factory(t, keys), keys: keys})
		})
	}
}

// must fails the test on an error.
func (e rkEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func rkItem(bill string) data.ItemRef { return data.ItemRef{Kind: data.ItemMarkupRequest, ID: bill} }

func rkBillRef() data.BillRef {
	return data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: rkBillNum}
}

func (e rkEnv) account(id write.AccountID) write.Account {
	return write.Account{
		ID: id, CreatedOn: sigDay(sigDayEarly), Tier: 1, DisplayName: "Example", Status: write.AccountActive,
	}
}

func (e rkEnv) signalKey(version int, a write.AccountID, item data.ItemRef) write.SignalKey {
	e.t.Helper()
	k, err := write.SignalKeyAt(context.Background(), e.keys, version, a, item)
	e.must(err)
	return k
}

func (e rkEnv) reviewerKey(version int, a write.AccountID, bill string) write.ReviewerKey {
	e.t.Helper()
	k, err := write.ReviewerKeyAt(context.Background(), e.keys, version, a, bill)
	e.must(err)
	return k
}

// signal stores an active signal at a version, as the service did before the rotation.
func (e rkEnv) signal(version int, a write.AccountID, item data.ItemRef, v write.SignalValue) write.SignalKey {
	e.t.Helper()
	key := e.signalKey(version, a, item)
	e.must(e.ports.Signals.Create(context.Background(), write.Signal{
		Key: key, Item: item, Value: v, TierAtSignal: 1, CreatedDay: sigDay(sigDayEarly),
	}))
	return key
}

func (e rkEnv) moveSignals(moves ...write.KeyMove) int {
	e.t.Helper()
	n, err := e.ports.Rekeyer.MoveSignals(context.Background(), moves)
	e.must(err)
	return n
}

func (e rkEnv) wantTotals(item data.ItemRef, want write.Totals) {
	e.t.Helper()
	got, err := e.ports.Signals.Aggregate(context.Background(), item, sigDay(sigDayLate))
	e.must(err)
	if got != want {
		e.t.Fatalf("totals of %s = %+v, want %+v", item, got, want)
	}
}

func rkMoveSignal(e rkEnv) {
	ctx := context.Background()
	item := rkItem(rkBill)
	from := e.signal(1, rkAlice, item, write.SignalSupport)
	e.must(e.ports.RequestReasons.Put(ctx, write.RequestReason{
		Key: from, Bill: rkBillRef(), Reason: "why", CreatedDay: sigDay(sigDayEarly),
	}))
	e.keys.Use(rkNew)
	to, moves, err := write.SignalKeyMoves(ctx, e.keys, 1, rkAlice, item)
	e.must(err)
	if len(moves) != 1 || moves[0] != (write.KeyMove{From: from, To: to}) {
		e.t.Fatalf("moves = %+v", moves)
	}
	if n := e.moveSignals(moves...); n != 1 {
		e.t.Fatalf("moved %d, want 1", n)
	}
	e.wantMoved(item, moves[0])
	if n := e.moveSignals(moves...); n != 0 {
		e.t.Fatalf("second move moved %d, want 0", n)
	}
	e.wantTotals(item, write.Totals{Support: 1})
}

// wantMoved fails unless the signal and its reason are under the new key only, otherwise unchanged.
func (e rkEnv) wantMoved(item data.ItemRef, m write.KeyMove) {
	e.t.Helper()
	ctx := context.Background()
	got, err := e.ports.Signals.Get(ctx, m.To)
	e.must(err)
	if got.Key != m.To || got.Item != item || got.Withdrawn || !got.CreatedDay.Equal(sigDay(sigDayEarly)) {
		e.t.Fatalf("moved signal = %+v", got)
	}
	if _, err := e.ports.Signals.Get(ctx, m.From); !errors.Is(err, data.ErrNotFound) {
		e.t.Fatalf("old key: %v, want ErrNotFound", err)
	}
	reasons, err := e.ports.RequestReasons.ListForBill(ctx, rkBillRef(), data.Page{})
	e.must(err)
	if len(reasons.Items) != 1 || reasons.Items[0].Key != m.To || reasons.Items[0].Reason != "why" {
		e.t.Fatalf("reasons = %+v", reasons.Items)
	}
}

func rkNewRowWins(e rkEnv) {
	item := rkItem(rkBill)
	from := e.signal(1, rkAlice, item, write.SignalSupport)
	e.keys.Use(rkNew)
	to := e.signal(rkNew, rkAlice, item, write.SignalOppose)
	if n := e.moveSignals(write.KeyMove{From: from, To: to}); n != 0 {
		e.t.Fatalf("moved %d, want 0", n)
	}
	e.wantTotals(item, write.Totals{Oppose: 1})
}

func rkTwoOldVersions(e rkEnv) {
	item := rkItem(rkBill)
	e.signal(1, rkAlice, item, write.SignalSupport)
	e.keys.Use(rkNew)
	e.signal(rkNew, rkAlice, item, write.SignalOppose)
	e.keys.Use(rkNewer)
	_, moves, err := write.SignalKeyMoves(context.Background(), e.keys, 1, rkAlice, item)
	e.must(err)
	slices.Reverse(moves) // the order given does not matter
	if n := e.moveSignals(moves...); n != 1 {
		e.t.Fatalf("moved %d, want 1", n)
	}
	// The newer of the two rows is the one kept.
	e.wantTotals(item, write.Totals{Oppose: 1})
}

func rkReviewerFirstDay(e rkEnv) {
	ctx := context.Background()
	from := e.reviewerKey(1, rkAlice, rkBill)
	e.keys.Use(rkNew)
	to := e.reviewerKey(rkNew, rkAlice, rkBill)
	revRecord(ctx, e.t, e.ports.Reviewers,
		write.Reviewer{Key: from, Bill: rkBill, FirstDay: sigDay(sigDayEarly)},
		write.Reviewer{Key: to, Bill: rkBill, FirstDay: sigDay(sigDayLate)},
	)
	_, err := e.ports.Rekeyer.MoveReviewers(ctx, []write.KeyMove{{From: from, To: to}})
	e.must(err)
	revWantCount(ctx, e.t, e.ports.Reviewers, rkBill, sigDayEarly, 1)
	revWantCount(ctx, e.t, e.ports.Reviewers, rkBill, sigDayLate, 1)
}

// identity resolves rkSubject at a version, offering the account id for a new account.
func (e rkEnv) identity(version int, id write.AccountID) (acct write.Account, created bool, key data.Keyed) {
	e.t.Helper()
	ctx := context.Background()
	key, err := e.keys.HMAC(ctx, write.KeyIdentity, version, write.JoinParts("google", rkSubject))
	e.must(err)
	acct, created, err = e.ports.Identities.Resolve(ctx, write.ProviderGoogle, key, e.account(id))
	e.must(err)
	return acct, created, key
}

func rkIdentity(e rkEnv) {
	ctx := context.Background()
	_, _, from := e.identity(1, rkAlice)
	e.keys.Use(rkNew)
	to, moves, err := write.KeyMoves(ctx, e.keys, write.KeyIdentity, 1, write.JoinParts("google", rkSubject))
	e.must(err)
	if len(moves) != 1 || moves[0].From != from {
		e.t.Fatalf("moves = %+v", moves)
	}
	for range 2 { // the second time there is nothing to move
		e.must(e.ports.Rekeyer.MoveIdentity(ctx, write.ProviderGoogle, moves[0]))
	}
	acct, created, _ := e.identity(rkNew, rkBob)
	if created || acct.ID != rkAlice {
		e.t.Fatalf("signed in to %q, created %v; want %q", acct.ID, created, rkAlice)
	}
	links, err := e.ports.Identities.ListForAccount(ctx, rkAlice)
	e.must(err)
	if len(links) != 1 || links[0].SubjectKey != to {
		e.t.Fatalf("links = %+v, want one at %v", links, to)
	}
	// A link already stored under the new key stays as it is.
	e.identity(1, rkBob)
	e.must(e.ports.Rekeyer.MoveIdentity(ctx, write.ProviderGoogle, moves[0]))
	if acct, _, _ := e.identity(rkNew, rkBob); acct.ID != rkAlice {
		e.t.Fatalf("the link under the new key now names %q", acct.ID)
	}
}

func rkInvalidMoves(e rkEnv) {
	ctx := context.Background()
	k := data.Keyed{Version: 1, Hex: "aa"}
	for name, m := range map[string]write.KeyMove{
		"empty": {}, "no target": {From: k}, "same version": {From: k, To: data.Keyed{Version: 1, Hex: "bb"}},
	} {
		_, err1 := e.ports.Rekeyer.MoveSignals(ctx, []write.KeyMove{m})
		_, err2 := e.ports.Rekeyer.MoveReviewers(ctx, []write.KeyMove{m})
		err3 := e.ports.Rekeyer.MoveIdentity(ctx, write.ProviderGoogle, m)
		for _, err := range []error{err1, err2, err3} {
			if !errors.Is(err, data.ErrInvalid) {
				e.t.Errorf("%s: %v, want ErrInvalid", name, err)
			}
		}
	}
}

// person stores what one person leaves behind at the first version: an
// account, a signal on each item with its list entry, and a reviewer record.
func (e rkEnv) person(a write.AccountID, bills ...string) {
	e.t.Helper()
	ctx := context.Background()
	e.must(e.ports.Accounts.Create(ctx, e.account(a)))
	for _, bill := range bills {
		e.signal(1, a, rkItem(bill), write.SignalSupport)
		e.must(e.ports.MySignals.Put(ctx, a, write.MySignalEntry{Item: rkItem(bill), Value: write.SignalSupport}))
		revRecord(ctx, e.t, e.ports.Reviewers, write.Reviewer{
			Key: e.reviewerKey(1, a, bill), Bill: bill, FirstDay: sigDay(sigDayEarly),
		})
	}
}

// job runs the re-keying job to version rkNew.
func (e rkEnv) job(dryRun bool) (rekey.Report, error) {
	return rekey.Run(context.Background(), e.ports, rekey.Options{ //nolint:wrapcheck // the caller checks the error
		Versions: write.KeyRange{Oldest: 1, Current: rkNew}, DryRun: dryRun,
	})
}

func rkWholeRotation(e rkEnv) {
	ctx := context.Background()
	e.person(rkAlice, rkBill, rkOtherTwo)
	e.person(rkBob, rkBill)
	e.must(e.ports.PushSubscriptions.Put(ctx, write.PushSubscription{
		ID: "sub-1", AccountID: rkAlice, Endpoint: rkEndpoint, P256DH: "p", Auth: "a",
		CreatedDay: sigDay(sigDayEarly), LastOKDay: sigDay(sigDayEarly),
	}))
	withdrawn := e.signal(1, rkBob, rkItem(rkOtherTwo), write.SignalSupport)
	e.must(e.ports.Signals.Withdraw(ctx, withdrawn))

	e.keys.Use(rkNew)
	rep, err := e.job(false)
	e.must(err)
	signals, people := len([]string{rkBill, rkOtherTwo, rkBill}), len([]write.AccountID{rkAlice, rkBob})
	want := rekey.Report{
		Version: rkNew, OldestVersion: 1, Accounts: people, SignalsMoved: signals, ReviewersMoved: signals,
		ListsResealed: people, PushResealed: 1, Done: true,
		Before: write.KeysLeft{
			Signals: signals, WithdrawnSignals: 1, Reviewers: signals, MySignals: people, PushSubscriptions: 1,
		},
		After: write.KeysLeft{WithdrawnSignals: 1},
	}
	if rep != want {
		e.t.Fatalf("report = %+v, want %+v", rep, want)
	}
	e.wantTotals(rkItem(rkBill), write.Totals{Support: people})
	e.wantTotals(rkItem(rkOtherTwo), write.Totals{Support: 1})
	e.wantAliceWhole()
	// A second run finds nothing to do.
	rep, err = e.job(false)
	e.must(err)
	again := rekey.Report{
		Version: rkNew, OldestVersion: 1, Accounts: people, Done: true, Before: want.After, After: want.After,
	}
	if rep != again {
		e.t.Fatalf("second run = %+v", rep)
	}
}

// wantAliceWhole fails unless alice's signals, own list, and subscription are all there at the new version.
func (e rkEnv) wantAliceWhole() {
	e.t.Helper()
	ctx := context.Background()
	for _, bill := range []string{rkBill, rkOtherTwo} {
		if _, err := e.ports.Signals.Get(ctx, e.signalKey(rkNew, rkAlice, rkItem(bill))); err != nil {
			e.t.Fatalf("signal on %s at the new version: %v", bill, err)
		}
	}
	mySigCheckList(ctx, e.t, e.ports.MySignals, rkAlice, []write.MySignalEntry{
		{Item: rkItem(rkBill), Value: write.SignalSupport}, {Item: rkItem(rkOtherTwo), Value: write.SignalSupport},
	})
	subs, err := e.ports.PushSubscriptions.ListForAccount(ctx, rkAlice)
	e.must(err)
	if len(subs) != 1 || subs[0].Endpoint != rkEndpoint || subs[0].P256DH != "p" || subs[0].Auth != "a" {
		e.t.Fatalf("subscriptions = %+v", subs)
	}
}

func rkUnlistedSignal(e rkEnv) {
	e.person(rkAlice, rkBill)
	// The ledger has the signal, the own list does not: the request failed in between.
	e.signal(1, rkAlice, rkItem(rkOtherTwo), write.SignalSupport)
	e.keys.Use(rkNew)
	rep, err := e.job(false)
	e.must(err)
	if rep.SignalsMoved != 2 || !rep.Done {
		e.t.Fatalf("report = %+v", rep)
	}
	// A signal of no known account cannot be moved, and the job says so.
	e.signal(1, rkBob, rkItem(rkBill), write.SignalSupport)
	if rep, err = e.job(false); !errors.Is(err, rekey.ErrRowsLeft) || rep.Done || rep.After.Signals != 1 {
		e.t.Fatalf("report = %+v, err = %v; want one signal left", rep, err)
	}
}

func rkDryRun(e rkEnv) {
	e.person(rkAlice, rkBill)
	e.keys.Use(rkNew)
	rep, err := e.job(true)
	e.must(err)
	if rep.Before != rep.After || rep.Before.Signals != 1 || rep.Done || rep.SignalsMoved != 0 {
		e.t.Fatalf("report = %+v", rep)
	}
	if _, err := e.ports.Signals.Get(context.Background(), e.signalKey(1, rkAlice, rkItem(rkBill))); err != nil {
		e.t.Fatalf("the signal moved in a dry run: %v", err)
	}
}

func rkWrongVersion(e rkEnv) {
	e.person(rkAlice, rkBill)
	if _, err := e.job(false); !errors.Is(err, data.ErrInvalid) {
		e.t.Fatalf("keys at version 1, job to version 2: %v, want ErrInvalid", err)
	}
}
