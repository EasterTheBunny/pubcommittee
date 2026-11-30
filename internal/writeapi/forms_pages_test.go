package writeapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// pagesEnv has the review, moderation, and inbox routes on, so every form and page works.
func pagesEnv(t *testing.T) (*env, *memory.Store) {
	t.Helper()
	store := memory.New()
	if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
	mp := &writeapi.ModerationPorts{Flags: memwrite.NewFlags(), Log: store, Actions: memwrite.NewModActions()}
	np := &writeapi.NotifyPorts{Feed: store, PublicKey: testVAPIDPublic}
	return newEnv(t, envOpts{review: rp, moderation: mp, notify: np}), store
}

func subscriptionForm(t *testing.T, next string) url.Values {
	t.Helper()
	var sub struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.Unmarshal([]byte(subscriptionBody(t, "https://push.example.com/send/form")), &sub); err != nil {
		t.Fatal(err)
	}
	return url.Values{"endpoint": {sub.Endpoint}, "p256dh": {sub.Keys.P256dh}, "auth": {sub.Keys.Auth}, "_next": {next}}
}

// TestPushFormsSubscribeAndUnsubscribe: the device subscribes through a form; the answer hands back the
// subscription id so the page can turn it off later.
func TestPushFormsSubscribeAndUnsubscribe(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	b, csrf := signedIn(t, e, subjTester)
	next := webOrigin + "/inbox"
	r := formPost(t, b, "push-subscribe", csrf, subscriptionForm(t, next), webOrigin)
	loc, err := url.Parse(r.Header.Get("Location"))
	if err != nil || r.StatusCode != http.StatusSeeOther || loc.Query().Get("sub") == "" || loc.Query().Get("written") != "push-subscribe" {
		t.Fatalf("subscribe: %d %q %v", r.StatusCode, r.Header.Get("Location"), err)
	}
	r = formPost(t, b, "push-unsubscribe", csrf, url.Values{"id": {loc.Query().Get("sub")}, "_next": {next}}, webOrigin)
	if r.StatusCode != http.StatusSeeOther {
		t.Fatalf("unsubscribe: %d %s", r.StatusCode, r.Body)
	}
	bad := subscriptionForm(t, next)
	bad.Set("endpoint", "http://push.example.com/x")
	if r := formPost(t, b, "push-subscribe", csrf, bad, webOrigin); r.StatusCode != http.StatusBadRequest {
		t.Errorf("an unsafe endpoint: %d", r.StatusCode)
	}
}

// TestAccountInboxAndSignOut: the account page links the person's lists, the inbox shows an event with a
// template title and clears with a form, and sign out ends the session.
func TestAccountInboxAndSignOut(t *testing.T) {
	t.Parallel()
	e, store := pagesEnv(t)
	author := newClient(t, e, subjTester)
	sid := newSuggestion(t, author)
	feedEvent(t, store, "revision:"+sid+":r2", data.FeedRevision, sid)

	b, csrf := signedIn(t, e, subjTester)
	acct := b.do(http.MethodGet, "/account", nil, "")
	if acct.StatusCode != http.StatusOK || !strings.Contains(acct.Body, "/account/inbox") || !strings.Contains(acct.Body, "public-warning") {
		t.Errorf("account page: %d %s", acct.StatusCode, acct.Body)
	}
	inbox := b.do(http.MethodGet, "/account/inbox", nil, "")
	if !strings.Contains(inbox.Body, `data-testid="inbox"`) || !strings.Contains(inbox.Body, "/suggestions/"+sid) || !strings.Contains(inbox.Body, "Mark all as read") {
		t.Errorf("inbox page: %d %s", inbox.StatusCode, inbox.Body)
	}
	assertInboxLinksToPage(t, inbox.Body, sid)
	if out := e.browser().do(http.MethodGet, "/account/inbox", nil, ""); !strings.Contains(out.Body, "signin-google") {
		t.Errorf("signed out inbox must offer sign-in: %s", out.Body)
	}
	r := formPost(t, b, "signout", csrf, url.Values{"_next": {webOrigin + "/"}}, webOrigin)
	if r.StatusCode != http.StatusSeeOther {
		t.Fatalf("sign out: %d %s", r.StatusCode, r.Body)
	}
	if me := b.me(); me["signed_in"] != false {
		t.Errorf("still signed in after sign out: %v", me)
	}
}

// wantFormStatus fails unless the form answered the status and its body holds the words.
func wantFormStatus(t *testing.T, r *reply, status int, words string) {
	t.Helper()
	if r.StatusCode != status || !strings.Contains(r.Body, words) {
		t.Fatalf("form answered %d %s; want %d with %q", r.StatusCode, r.Body, status, words)
	}
}

// TestModeratorAndStewardForms: the role is checked per request; a tester is told so, a moderator sees the
// queue and dismisses a flag, a steward marks a suggested edit well formed without the re-anchor fields.
func TestModeratorAndStewardForms(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	author := newClient(t, e, subjTester)
	sid := newSuggestion(t, author)
	next := webOrigin + "/suggestions/" + sid

	tb, tcsrf := signedIn(t, e, subjTester)
	if r := tb.do(http.MethodGet, "/account/moderation", nil, ""); r.StatusCode != http.StatusForbidden {
		t.Errorf("a tester sees the queue: %d", r.StatusCode)
	}
	flag := url.Values{"target": {"suggestion/" + sid}, "rule": {"spam"}, "_next": {next}}
	// The author cannot flag their own suggested edit; the form says so and names no one (M2-23).
	wantFormStatus(t, formPost(t, tb, "flag", tcsrf, flag, webOrigin), http.StatusForbidden, "cannot flag your own")
	sb, scsrf := signedIn(t, e, subjSteward)
	wantFormStatus(t, formPost(t, sb, "flag", scsrf, flag, webOrigin), http.StatusSeeOther, "")
	if r := formPost(t, tb, "steward", tcsrf, url.Values{"id": {sid}, "action": {"mark-well-formed"}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusForbidden || !strings.Contains(r.Body, "not allowed") {
		t.Errorf("a tester steward action: %d %s", r.StatusCode, r.Body)
	}

	mb, mcsrf := signedIn(t, e, subjModerator)
	queue := mb.do(http.MethodGet, "/account/moderation", nil, "")
	if queue.StatusCode != http.StatusOK || !strings.Contains(queue.Body, "suggestion/"+sid) || !strings.Contains(queue.Body, "Dismiss") {
		t.Fatalf("queue: %d %s", queue.StatusCode, queue.Body)
	}
	i := strings.Index(queue.Body, `name="id" value="`)
	fid := queue.Body[i+len(`name="id" value="`):]
	fid, _, _ = strings.Cut(fid, `"`)
	if r := formPost(t, mb, "dismiss-flag", mcsrf, url.Values{"id": {fid}, "reason": {"fine"}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusSeeOther {
		t.Errorf("dismiss: %d %s", r.StatusCode, r.Body)
	}
	if r := formPost(t, sb, "steward", scsrf, url.Values{"id": {sid}, "action": {"mark-well-formed"}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusSeeOther {
		t.Errorf("steward action: %d %s", r.StatusCode, r.Body)
	}
}
