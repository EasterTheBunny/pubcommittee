package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fakenotify"
	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/notify"
)

var errBusy = errors.New("push service busy")

const (
	alice write.AccountID = "acct-alice"
	bob   write.AccountID = "acct-bob"
	carol write.AccountID = "acct-carol"
	sugg1                 = "sugg-1"
	sugg2                 = "sugg-2"
	sugg3                 = "sugg-3"
)

func today() time.Time { return time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC) }

func billRef(n int) data.BillRef {
	return data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: n}
}

type env struct {
	t       *testing.T
	store   *memory.Store
	private write.PrivatePorts
	keys    write.Keys
	notif   *fakenotify.Notifier
	deps    notify.Deps
	subSeq  int
	sigNext int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat("k", 40))})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, store: memory.New(), keys: keys, notif: fakenotify.New()}
	e.private = memwrite.NewPrivatePorts(keys)
	e.deps = notify.Deps{
		Ports:     write.BatchPorts{PrivatePorts: e.private, Feed: e.store},
		Reviews:   e.store,
		FeedStore: e.store,
		Notifier:  e.notif,
		Now:       today,
	}
	return e
}

func (e *env) author(acct write.AccountID) data.Keyed {
	e.t.Helper()
	k, err := e.keys.HMAC(context.Background(), write.KeyAuthor, write.InitialKeyVer, write.JoinParts(string(acct)))
	if err != nil {
		e.t.Fatal(err)
	}
	return k
}

// suggestion stores a suggestion of bill 1 written by who (empty: nobody in the test).
func (e *env) suggestion(id string, who write.AccountID) {
	e.t.Helper()
	s := data.Suggestion{
		ID: id, Replacement: "x",
		Anchor: data.Anchor{Version: data.VersionRef{Bill: billRef(1), Version: "ih"}, Section: []string{"1"}, From: 1, To: 1},
	}
	if who != "" {
		s.AuthorKey = e.author(who)
	}
	if err := e.store.CreateSuggestion(context.Background(), s); err != nil {
		e.t.Fatal(err)
	}
}

// signal records a signal of the ledger (so the emitter sees the item) and
// the person's own list entry.
func (e *env) signal(acct write.AccountID, item data.ItemRef) {
	e.t.Helper()
	ctx := context.Background()
	e.sigNext++
	sig := write.Signal{
		Key: data.Keyed{Version: 1, Hex: fmt.Sprintf("k%04d", e.sigNext)}, Item: item, Value: write.SignalSupport,
		CreatedDay: today().Truncate(data.Day),
	}
	if err := e.private.Signals.Create(ctx, sig); err != nil {
		e.t.Fatal(err)
	}
	if err := e.private.MySignals.Put(ctx, acct, write.MySignalEntry{Item: item, Value: write.SignalSupport}); err != nil {
		e.t.Fatal(err)
	}
}

func support(id string) data.ItemRef { return data.ItemRef{Kind: data.ItemSupport, ID: id} }

// device gives the account a device subscription and starts its cursor at the feed head.
func (e *env) device(acct write.AccountID) string {
	e.t.Helper()
	e.subSeq++
	endpoint := fmt.Sprintf("https://push.example.com/%d", e.subSeq)
	err := e.private.PushSubscriptions.Put(context.Background(), write.PushSubscription{
		ID: fmt.Sprintf("sub-%d", e.subSeq), AccountID: acct, Endpoint: endpoint, P256DH: "k", Auth: "a",
		CreatedDay: today().Truncate(data.Day),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return endpoint
}

func (e *env) feed(entries ...data.FeedEntry) {
	e.t.Helper()
	if _, err := e.store.AppendFeed(context.Background(), entries); err != nil {
		e.t.Fatal(err)
	}
}

func feedEntry(id, kind, addr string) data.FeedEntry {
	d := today().Truncate(data.Day)
	return data.FeedEntry{
		ID: id, Updated: d, Title: "t", Kind: kind, Address: addr,
		Meta: data.Meta{Version: 1, AsOf: d, Provenance: data.ProvenanceAuto, ContentClass: data.ContentPlatform},
	}
}

func (e *env) match(acct write.AccountID, after int) []notify.Notification {
	e.t.Helper()
	ctx := context.Background()
	feed, err := notify.ReadFeed(ctx, e.store, after)
	if err != nil {
		e.t.Fatal(err)
	}
	p, err := notify.Interests(ctx, e.private.MySignals, e.keys, acct)
	if err != nil {
		e.t.Fatal(err)
	}
	hits, err := notify.Match(ctx, e.store, p, feed.Entries)
	if err != nil {
		e.t.Fatal(err)
	}
	return hits
}

func TestInboxListsEventsOnItemsTheyTookPartIn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.suggestion(sugg1, "")
	e.suggestion(sugg2, "")
	e.signal(alice, support(sugg1))
	e.signal(bob, support(sugg2))
	e.feed(
		feedEntry("revision:sugg-1:r2", data.FeedRevision, notify.SuggestionAddress(sugg1)),
		feedEntry("stale:sugg-2:r1", data.FeedStale, notify.SuggestionAddress(sugg2)),
		feedEntry("policy:1", data.FeedPolicy, "/v1/selection-policy/1"),
	)
	got := e.match(alice, 0)
	if len(got) != 1 || got[0].Kind != notify.KindRevision || got[0].Address != notify.SuggestionAddress(sugg1) {
		t.Fatalf("alice: %+v", got)
	}
	if got[0].Cursor != "1" || got[0].Title == "" || strings.Contains(got[0].Title, sugg1) {
		t.Errorf("notification %+v", got[0])
	}
	e.wantKinds(bob, 0, notify.KindStale)
	e.wantKinds(carol, 0)
	e.wantKinds(alice, 1)
}

// wantKinds fails unless the person's matches after the cursor have exactly these kinds.
func (e *env) wantKinds(acct write.AccountID, after int, kinds ...string) {
	e.t.Helper()
	got := e.match(acct, after)
	if len(got) != len(kinds) {
		e.t.Fatalf("%s after %d: %+v, want kinds %v", acct, after, got, kinds)
	}
	for i, k := range kinds {
		if got[i].Kind != k {
			e.t.Errorf("%s: kind %q, want %q", acct, got[i].Kind, k)
		}
	}
}

func TestAuthorsHearAboutTheirOwnSuggestions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.suggestion(sugg3, carol)
	e.feed(feedEntry("removed:sugg-3", data.FeedRemoved, notify.SuggestionAddress(sugg3)))
	e.wantKinds(carol, 0, notify.KindRemoved)
	e.wantKinds(alice, 0)
}

func TestNewVersionReachesBillSignalsAndSupportersOfItsSuggestions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.suggestion(sugg1, "")
	e.signal(alice, support(sugg1))
	e.signal(bob, data.ItemRef{Kind: data.ItemBillSignal, ID: billRef(1).ID()})
	e.signal(carol, data.ItemRef{Kind: data.ItemBillSignal, ID: billRef(2).ID()})
	e.feed(feedEntry("version:"+billRef(1).ID()+"@rh", data.FeedVersion, "/v1/bills/"+billRef(1).ID()+"/v/rh"))
	for _, acct := range []write.AccountID{alice, bob} {
		if got := e.match(acct, 0); len(got) != 1 || got[0].Kind != notify.KindNewVersion {
			t.Errorf("%s: %+v", acct, got)
		}
	}
	if got := e.match(carol, 0); len(got) != 0 {
		t.Errorf("carol signalled another bill: %+v", got)
	}
}

func TestEmitFindsRevisionStaleAndRemovedOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	e.suggestion(sugg1, "")
	e.suggestion(sugg2, "") // no signal: never examined
	e.signal(alice, support(sugg1))
	rev := data.SuggestionRevision{SuggestionID: sugg1, Revision: 2, Replacement: "xy", Day: today(), Supported: true}
	e.must(e.store.ReviseSuggestion(ctx, rev))
	e.must(e.store.SetStale(ctx, sugg1, true))
	e.must(e.store.SetSuggestionState(ctx, sugg1, data.ModerationRemoved))
	if n := e.emit(); n != 3 {
		t.Fatalf("added %d, want revision, stale, removed", n)
	}
	if n := e.emit(); n != 0 {
		t.Fatalf("a rerun added %d", n)
	}
	if got := e.match(alice, 0); len(got) != 3 {
		t.Fatalf("alice sees %+v", got)
	}
	page, err := e.store.ListFeed(ctx, time.Time{}, data.Page{})
	e.must(err)
	for _, f := range page.Items {
		if !strings.HasPrefix(f.Address, "/v1/suggestions/") || strings.Contains(f.Title, "xy") || !f.Updated.Equal(f.Updated.Truncate(data.Day)) {
			t.Errorf("feed entry %+v", f)
		}
	}
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// emit adds the review events and returns how many were new.
func (e *env) emit() int {
	e.t.Helper()
	n, err := notify.EmitReviewEvents(context.Background(), e.private.Signals, e.store, e.store, today())
	e.must(err)
	return n
}

// subscribed returns the number of devices left for the account.
func (e *env) subscribed(acct write.AccountID) int {
	e.t.Helper()
	subs, err := e.private.PushSubscriptions.ListForAccount(context.Background(), acct)
	if err != nil {
		e.t.Fatal(err)
	}
	return len(subs)
}

func (e *env) cursor(acct write.AccountID) string {
	e.t.Helper()
	st, err := e.private.NotifyStates.Get(context.Background(), acct)
	if err != nil {
		e.t.Fatal(err)
	}
	return st.LastEventCursor
}

func (e *env) run() notify.Report {
	e.t.Helper()
	rep, err := notify.Run(context.Background(), e.deps, notify.Options{})
	if err != nil {
		e.t.Fatalf("run: %v (%+v)", err, rep)
	}
	return rep
}

func TestRunSendsOneContentFreePushPerDeviceAndDeletesGoneOnes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.suggestion(sugg1, "")
	e.suggestion(sugg2, "")
	e.signal(alice, support(sugg1))
	e.signal(bob, support(sugg2))
	okDevice := e.device(alice)
	goneDevice := e.device(alice)
	e.device(bob)
	e.notif.MarkGone(goneDevice)
	e.feed(feedEntry("revision:sugg-1:r2", data.FeedRevision, notify.SuggestionAddress(sugg1)))

	rep := e.run()
	if rep.Accounts != 2 || rep.Sent != 1 || rep.Gone != 1 || rep.NothingNew != 1 || rep.Errors != 0 {
		t.Fatalf("report %+v", rep)
	}
	e.wantOnlyPushTo(okDevice)
	e.wantAfterRun()
	if again := e.run(); again.Sent != 0 || again.NothingNew != 2 {
		t.Errorf("rerun %+v", again)
	}
	e.reportHoldsNoIdentity(rep)
}

// wantOnlyPushTo checks one push was recorded, to the endpoint, with the content-free payload.
func (e *env) wantOnlyPushTo(endpoint string) {
	e.t.Helper()
	sent := e.notif.Sent()
	if len(sent) != 1 || sent[0].Endpoint != endpoint || sent[0].Payload != `{"kind":"updates"}` {
		e.t.Fatalf("sent %+v", sent)
	}
}

// wantAfterRun checks the gone device was deleted and both cursors moved to the feed head.
func (e *env) wantAfterRun() {
	e.t.Helper()
	if e.subscribed(alice) != 1 {
		e.t.Errorf("the gone subscription was not deleted")
	}
	if e.cursor(alice) != "1" || e.cursor(bob) != "1" {
		e.t.Errorf("cursors %q %q", e.cursor(alice), e.cursor(bob))
	}
}

// reportHoldsNoIdentity fails when the JSON of the report names an account, an item, or an endpoint.
func (e *env) reportHoldsNoIdentity(rep notify.Report) {
	e.t.Helper()
	out, err := json.Marshal(rep)
	e.must(err)
	for _, banned := range []string{string(alice), sugg1, "push.example.com"} {
		if strings.Contains(string(out), banned) {
			e.t.Errorf("report holds %q", banned)
		}
	}
}

func TestTransientFailureKeepsTheCursorAndDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.suggestion(sugg1, "")
	e.signal(alice, support(sugg1))
	device := e.device(alice)
	e.notif.FailWith(device, errBusy)
	e.feed(feedEntry("revision:sugg-1:r2", data.FeedRevision, notify.SuggestionAddress(sugg1)))

	if rep, err := notify.Run(context.Background(), e.deps, notify.Options{DryRun: true}); err != nil || rep.Sent != 1 {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	if len(e.notif.Sent()) != 0 || e.cursor(alice) != "" {
		t.Fatalf("a dry run changed something")
	}
	rep, err := notify.Run(context.Background(), e.deps, notify.Options{})
	if !errors.Is(err, notify.ErrIncomplete) || rep.Errors != 1 || e.cursor(alice) != "" {
		t.Fatalf("failure: %+v %v cursor %q", rep, err, e.cursor(alice))
	}
	e.notif.FailWith(device, nil)
	if rep := e.run(); rep.Sent != 1 || e.cursor(alice) != "1" {
		t.Fatalf("retry: %+v cursor %q", rep, e.cursor(alice))
	}
}

func TestRunEmitsEventsThenNotifies(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.suggestion(sugg1, "")
	e.signal(alice, support(sugg1))
	e.device(alice)
	if err := e.store.SetStale(context.Background(), sugg1, true); err != nil {
		t.Fatal(err)
	}
	rep := e.run()
	if rep.Events != 1 || rep.Sent != 1 {
		t.Fatalf("report %+v", rep)
	}
	if got, want := e.cursor(alice), strconv.Itoa(1); got != want {
		t.Errorf("cursor %q", got)
	}
}
