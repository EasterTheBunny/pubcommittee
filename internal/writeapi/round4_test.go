package writeapi_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/notify"
)

// inbox returns the kinds of the person's notifications after the notify job added the review events.
func inboxKinds(t *testing.T, e *env, store *memory.Store, c *client) (kinds []string, titles []string) {
	t.Helper()
	if _, err := notify.EmitReviewEvents(t.Context(), e.ports.Signals, store, store, e.clock()); err != nil {
		t.Fatal(err)
	}
	page := c.do(http.MethodGet, "/v1/me/notifications", "", http.StatusOK)
	items, _ := page["items"].([]any)
	for _, it := range items {
		m, _ := it.(map[string]any)
		kinds = append(kinds, str(m, "kind"))
		titles = append(titles, str(m, "title"))
	}
	return kinds, titles
}

func countKind(kinds []string, kind string) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// TestRevisionNotifiesSupportersAndCommenters: a revision after support or comments is told to the people who
// supported or commented, content-free, and the suggestion reads as edited (M2-24, decision 2).
func TestRevisionNotifiesSupportersAndCommenters(t *testing.T) {
	t.Parallel()
	e, store := pagesEnv(t)
	author := newClient(t, e, subjTester)
	backer := newClient(t, e, subjModerator)
	talker := newClient(t, e, subjSteward)
	sid := newSuggestion(t, author)
	backer.do(http.MethodPut, "/v1/signals/support/"+sid, `{"value":"support"}`, http.StatusOK)
	talker.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"Please say hours"}`, http.StatusCreated)

	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions",
		`{"base_revision":1,"title":"Other","replacement":"Entirely new words","reason":"better"}`, http.StatusCreated)
	if x, _ := store.GetSuggestion(t.Context(), sid); !x.Edited || x.Revision != 2 {
		t.Fatalf("suggestion = %+v", x)
	}
	for name, c := range map[string]*client{"supporter": backer, "commenter": talker} {
		kinds, titles := inboxKinds(t, e, store, c)
		if countKind(kinds, notify.KindRevision) != 1 {
			t.Errorf("%s: kinds %v, want one revision", name, kinds)
		}
		for _, ti := range titles {
			if strings.Contains(ti, "Entirely") || strings.Contains(ti, "Other") {
				t.Errorf("%s: a title repeats the words: %q", name, ti)
			}
		}
	}
	// Support is kept through the revision.
	assertSupport(t, e, sid, 1)
}

// TestStewardActionsNotifyTheAuthorAndTheFixIsPrivate: each steward action is told to the author; the offered
// wording is served to the author alone; accepting saves it as a revision (M2-24, decision 3).
func TestStewardActionsNotifyTheAuthorAndTheFixIsPrivate(t *testing.T) {
	t.Parallel()
	e, store := pagesEnv(t)
	author := newClient(t, e, subjTester)
	steward := newClient(t, e, subjSteward)
	other := newClient(t, e, subjModerator)
	sid := newSuggestion(t, author)
	act := func(body string) {
		steward.do(http.MethodPost, "/v1/steward/suggestions/"+sid+"/actions", body, http.StatusOK)
	}
	author.do(http.MethodGet, "/v1/suggestions/"+sid+"/wording-fix", "", http.StatusNotFound)
	act(`{"action":"flag-changed"}`)
	act(`{"action":"offer-wording-fix","wording_fix":{"title":"Plainer title","replacement":"The Secretary shall post clinic hours"}}`)

	kinds, titles := inboxKinds(t, e, store, author)
	if countKind(kinds, notify.KindSteward) != 1 || countKind(kinds, notify.KindWordingFix) != 1 {
		t.Fatalf("author kinds = %v, titles = %v", kinds, titles)
	}
	for _, ti := range titles {
		if strings.Contains(ti, "Plainer") || strings.Contains(ti, "post clinic") {
			t.Errorf("a title repeats the fix: %q", ti)
		}
	}
	if k, _ := inboxKinds(t, e, store, other); countKind(k, notify.KindSteward)+countKind(k, notify.KindWordingFix) != 0 {
		t.Errorf("someone else was told of the steward actions: %v", k)
	}

	assertFixIsPrivate(t, store, sid, author, steward, other)
}

// assertFixIsPrivate checks that the offered wording goes to the author alone and accepting saves a revision.
func assertFixIsPrivate(t *testing.T, store *memory.Store, sid string, author, steward, other *client) {
	t.Helper()
	fix := author.do(http.MethodGet, "/v1/suggestions/"+sid+"/wording-fix", "", http.StatusOK)
	if str(fix, "title") != "Plainer title" || str(fix, "replacement") != "The Secretary shall post clinic hours" ||
		str(fix, "reason") != "plain words" {
		t.Fatalf("fix = %v", fix)
	}
	steward.do(http.MethodGet, "/v1/suggestions/"+sid+"/wording-fix", "", http.StatusNotFound)
	other.do(http.MethodGet, "/v1/suggestions/"+sid+"/wording-fix", "", http.StatusNotFound)
	owned := author.do(http.MethodPost, "/v1/me/owned", `{"items":[{"kind":"suggestion","id":"`+sid+`"}]}`, http.StatusOK)
	if p, _ := owned["wording_fix_pending"].([]any); len(p) != 1 {
		t.Fatalf("owned = %v", owned)
	}
	// Another person's owned answer does not mention it.
	if o := other.do(http.MethodPost, "/v1/me/owned", `{"items":[{"kind":"suggestion","id":"`+sid+`"}]}`, http.StatusOK); len(o["wording_fix_pending"].([]any)) != 0 {
		t.Fatalf("another person's owned answer: %v", o)
	}
	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/wording-fix", `{"decision":"accept"}`, http.StatusOK)
	x, _ := store.GetSuggestion(t.Context(), sid)
	if x.Title != "Plainer title" || x.Revision != 2 {
		t.Fatalf("after accept: %+v", x)
	}
	author.do(http.MethodGet, "/v1/suggestions/"+sid+"/wording-fix", "", http.StatusNotFound)
}

// TestRemovalFromTheItemResolvesItsFlagsAndTheQueueLinksThem: a removal without a flag id resolves every open
// flag on the item as upheld; the queue gives each flag a page for the item (M2-24, decision 4).
func TestRemovalFromTheItemResolvesItsFlagsAndTheQueueLinksThem(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	author := newClient(t, e, subjTester)
	mod := newClient(t, e, subjModerator)
	flagger := newClient(t, e, subjSteward)
	sid := newModerationSuggestion(t, author)
	flagger.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusCreated)
	mod.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusCreated)

	open := mod.do(http.MethodGet, "/v1/moderator/flags", "", http.StatusOK)
	items, _ := open["items"].([]any)
	if len(items) != 2 || str(items[0].(map[string]any), "page") != "/suggestions/"+sid {
		t.Fatalf("open flags = %v", open)
	}
	b, _ := signedIn(t, e, subjModerator)
	if q := b.do(http.MethodGet, "/account/moderation", nil, ""); !strings.Contains(q.Body, `href="`+webOrigin+`/suggestions/`+sid+`"`) {
		t.Fatalf("the queue does not link the item: %s", q.Body)
	}
	mod.do(http.MethodPost, "/v1/moderator/removals", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusOK)
	if left := mod.do(http.MethodGet, "/v1/moderator/flags", "", http.StatusOK); len(left["items"].([]any)) != 0 {
		t.Fatalf("flags still open: %v", left)
	}
	if up := mod.do(http.MethodGet, "/v1/moderator/flags?state=upheld", "", http.StatusOK); len(up["items"].([]any)) != 2 {
		t.Fatalf("upheld flags: %v", up)
	}
}

// TestDismissFromTheQueuePage: the queue's own Dismiss form works end to end and the flag leaves the open list.
func TestDismissFromTheQueuePage(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	author := newClient(t, e, subjTester)
	flagger := newClient(t, e, subjSteward)
	sid := newModerationSuggestion(t, author)
	flagger.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusCreated)
	mb, csrf := signedIn(t, e, subjModerator)
	q := mb.do(http.MethodGet, "/account/moderation", nil, "")
	i := strings.Index(q.Body, `name="id" value="`)
	if i < 0 {
		t.Fatalf("no dismiss form: %s", q.Body)
	}
	fid, _, _ := strings.Cut(q.Body[i+len(`name="id" value="`):], `"`)
	here := e.srv.URL + "/account/moderation"
	r := formPost(t, mb, "dismiss-flag", csrf, url.Values{"id": {fid}, "_next": {here}}, e.srv.URL)
	if r.StatusCode != http.StatusSeeOther || !strings.Contains(r.Header.Get("Location"), "written=dismiss-flag") {
		t.Fatalf("dismiss: %d %q %s", r.StatusCode, r.Header.Get("Location"), r.Body)
	}
	if left := mb.do(http.MethodGet, "/account/moderation", nil, ""); !strings.Contains(left.Body, "No flags") && strings.Contains(left.Body, "Dismiss") {
		t.Fatalf("the flag is still open: %s", left.Body)
	}
}

func hasUndo(t *testing.T, c *client) (id string, undoable bool) {
	t.Helper()
	got := c.do(http.MethodGet, "/v1/moderator/actions", "", http.StatusOK)
	items, _ := got["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("no actions: %v", got)
	}
	first, _ := items[0].(map[string]any)
	ok, _ := first["undoable"].(bool)
	return str(first, "id"), ok
}

// undoRig is a moderator, an author, and the helpers the undo tests share.
type undoRig struct {
	t      *testing.T
	e      *env
	store  *memory.Store
	author *client
	mod    *client
}

func newUndoRig(t *testing.T) *undoRig {
	t.Helper()
	e, store := pagesEnv(t)
	return &undoRig{
		t: t, e: e, store: store, author: newClient(t, e, subjTester), mod: newClient(t, e, subjModerator),
	}
}

func (r *undoRig) remove(target string) {
	r.t.Helper()
	r.mod.do(http.MethodPost, "/v1/moderator/removals", `{"target":"`+target+`","rule":"spam"}`, http.StatusOK)
}

func (r *undoRig) undo(id, reason string, want int) map[string]any {
	r.t.Helper()
	return r.mod.do(http.MethodPost, "/v1/moderator/actions/"+id+"/undo", `{"reason":"`+reason+`"}`, want)
}

func (r *undoRig) thread() string {
	r.t.Helper()
	th := r.author.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"A comment"}`, http.StatusCreated)
	return str(th, "id")
}

// TestUndoARemovedCommentInside24Hours: inside the window the removal is undone, with a required reason and
// a log entry; after it the undo is refused with a clear message (M2-24, decision 5).
func TestUndoARemovedCommentInside24Hours(t *testing.T) {
	t.Parallel()
	r := newUndoRig(t)
	steward := newClient(t, r.e, subjSteward)
	t1 := r.thread()
	r.remove("thread/" + t1)
	id, ok := hasUndo(t, r.mod)
	if !ok {
		t.Fatal("a fresh removal is not undoable")
	}
	r.e.advance(23 * time.Hour)
	r.undo(id, " ", http.StatusBadRequest)
	steward.do(http.MethodPost, "/v1/moderator/actions/"+id+"/undo", `{"reason":"x"}`, http.StatusForbidden)
	entry := r.undo(id, "removed by mistake", http.StatusOK)
	if !strings.Contains(str(entry, "reason"), "removed by mistake") || str(entry, "actor_role") != "moderator-1" {
		t.Fatalf("log entry = %v", entry)
	}
	if th, err := r.store.GetThread(t.Context(), t1); err != nil || th.State != data.ModerationVisible {
		t.Fatalf("thread = %+v, %v", th, err)
	}
	r.undo(id, "again", http.StatusConflict)

	t2 := r.thread()
	r.remove("thread/" + t2)
	id2, _ := hasUndo(t, r.mod)
	r.e.advance(25 * time.Hour)
	if _, ok := hasUndo(t, r.mod); ok {
		t.Fatal("still undoable after 24 hours")
	}
	if d := str(r.undo(id2, "late", http.StatusConflict), "detail"); !strings.Contains(d, "24 hours") {
		t.Fatalf("refusal = %q", d)
	}
}

// TestUndoARemovedSuggestionInside7Days: a removed suggested edit keeps its window for 7 days.
func TestUndoARemovedSuggestionInside7Days(t *testing.T) {
	t.Parallel()
	r := newUndoRig(t)
	sid := newModerationSuggestion(t, r.author)
	r.remove("suggestion/" + sid)
	id, _ := hasUndo(t, r.mod)
	r.e.advance(6 * 24 * time.Hour)
	r.undo(id, "ok", http.StatusOK)
	r.remove("suggestion/" + sid)
	id2, _ := hasUndo(t, r.mod)
	r.e.advance(8 * 24 * time.Hour)
	if d := str(r.undo(id2, "late", http.StatusConflict), "detail"); !strings.Contains(d, "7 days") {
		t.Fatalf("refusal = %q", d)
	}
}

// TestLiftASuspensionInside6Months: a suspension is lifted inside 6 months and not after; the writer can sign
// in and write again once it is lifted.
func TestLiftASuspensionInside6Months(t *testing.T) {
	t.Parallel()
	r := newUndoRig(t)
	t3 := r.thread()
	suspend := func(reason string) {
		r.mod.do(http.MethodPost, "/v1/moderator/suspensions", `{"target":"thread/`+t3+`","rule":"spam","reason":"`+reason+`"}`, http.StatusOK)
	}
	suspend("bad")
	r.author.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"x"}`, http.StatusUnauthorized)
	id, _ := hasUndo(t, r.mod)
	r.e.advance(150 * 24 * time.Hour)
	r.mod = newClient(t, r.e, subjModerator) // sessions do not last months
	r.undo(id, "second thoughts", http.StatusOK)
	back := newClient(t, r.e, subjTester)
	back.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"back"}`, http.StatusCreated)
	suspend("again")
	id2, _ := hasUndo(t, r.mod)
	r.e.advance(190 * 24 * time.Hour)
	r.mod = newClient(t, r.e, subjModerator)
	if d := str(r.undo(id2, "late", http.StatusConflict), "detail"); !strings.Contains(d, "6 months") {
		t.Fatalf("refusal = %q", d)
	}
}

// TestStewardCanBeSuspendedAndRefusalsSpeakForThemselves: a moderator suspends the steward who wrote a flagged
// comment; the form page then says why a second try is refused, in the handler's own words (M2-24, decision 6).
func TestStewardCanBeSuspendedAndRefusalsSpeakForThemselves(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	steward := newClient(t, e, subjSteward)
	flagger := newClient(t, e, subjTester)
	mb, csrf := signedIn(t, e, subjModerator)
	th := steward.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"A steward's comment"}`, http.StatusCreated)
	target := "thread/" + str(th, "id")
	flagger.do(http.MethodPost, "/v1/flags", `{"target":"`+target+`","rule":"spam"}`, http.StatusCreated)

	form := url.Values{"target": {target}, "rule": {"spam"}, "reason": {"abuse"}, "_next": {e.srv.URL + "/account/moderation"}}
	if r := formPost(t, mb, "suspend", csrf, form, e.srv.URL); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("suspend a steward: %d %s", r.StatusCode, r.Body)
	}
	steward.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"x"}`, http.StatusUnauthorized)
	r := formPost(t, mb, "suspend", csrf, form, e.srv.URL)
	if r.StatusCode != http.StatusConflict || !strings.Contains(r.Body, "already suspended") || strings.Contains(r.Body, "conflicts with the current state") {
		t.Fatalf("second suspend: %d %s", r.StatusCode, r.Body)
	}
	// A bad reference is refused with a clear message too.
	bad := url.Values{"target": {"nonsense"}, "rule": {"spam"}, "reason": {"x"}, "_next": {e.srv.URL + "/account/moderation"}}
	if r := formPost(t, mb, "remove", csrf, bad, e.srv.URL); r.StatusCode != http.StatusBadRequest || !strings.Contains(r.Body, "target must be comment/") {
		t.Fatalf("bad reference: %d %s", r.StatusCode, r.Body)
	}
}

// TestOwnItemsPageWithdraws: the signed-in person's own items page lists their comments and suggested edits with
// a Withdraw form and nobody else's, and the form withdraws (M2-24, decision 10).
func TestOwnItemsPageWithdraws(t *testing.T) {
	t.Parallel()
	e, store := pagesEnv(t)
	author := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)
	th := author.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"My own comment"}`, http.StatusCreated)
	sid := newSuggestion(t, author)
	other.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"Someone else's words"}`, http.StatusCreated)

	b, csrf := signedIn(t, e, subjTester)
	if acct := b.do(http.MethodGet, "/account", nil, ""); !strings.Contains(acct.Body, "/account/items") {
		t.Fatalf("the account page does not link the items page: %s", acct.Body)
	}
	page := b.do(http.MethodGet, "/account/items", nil, "")
	if page.StatusCode != http.StatusOK || !strings.Contains(page.Body, "My own comment") || !strings.Contains(page.Body, "/suggestions/"+sid) ||
		strings.Contains(page.Body, "Someone else") || !strings.Contains(page.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("items page: %d %v %s", page.StatusCode, page.Header, page.Body)
	}
	assertWithdrawFromList(t, e, store, b, csrf, str(th, "id"), sid)
}

// assertWithdrawFromList withdraws a comment and a suggested edit through the list's own forms.
func assertWithdrawFromList(t *testing.T, e *env, store *memory.Store, b *browser, csrf, threadID, sid string) {
	t.Helper()
	cid := ""
	if root, err := store.ListComments(t.Context(), threadID, data.Page{Limit: 1}); err == nil && len(root.Items) > 0 {
		cid = root.Items[0].ID
	}
	here := e.srv.URL + "/account/items"
	if r := formPost(t, b, "withdraw-comment", csrf, url.Values{"id": {cid}, "_next": {here}}, e.srv.URL); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("withdraw comment: %d %s", r.StatusCode, r.Body)
	}
	if r := formPost(t, b, "withdraw-suggestion", csrf, url.Values{"id": {sid}, "_next": {here}}, e.srv.URL); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("withdraw suggestion: %d %s", r.StatusCode, r.Body)
	}
	after := b.do(http.MethodGet, "/account/items", nil, "")
	if strings.Contains(after.Body, "My own comment") || strings.Contains(after.Body, "/suggestions/"+sid) {
		t.Fatalf("withdrawn items are still listed: %s", after.Body)
	}
	// Signed out the page leads to sign-in.
	if out := e.browser().do(http.MethodGet, "/account/items", nil, ""); !strings.Contains(out.Body, "signin-google") {
		t.Fatalf("signed out: %s", out.Body)
	}
}
