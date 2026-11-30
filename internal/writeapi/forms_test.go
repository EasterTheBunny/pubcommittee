package writeapi_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/review"
)

// formPost sends a form-encoded post as a page of the web host would.
func formPost(t *testing.T, b *browser, op, csrf string, v url.Values, origin string) *reply {
	t.Helper()
	if csrf != "" {
		v.Set("_csrf", csrf)
	}
	hdr := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	if origin != "" {
		hdr.Set("Origin", origin)
	}
	return b.do(http.MethodPost, "/forms/"+op, hdr, v.Encode())
}

func commentForm(body string) url.Values {
	return url.Values{
		"bill": {"us-119-hr-4127"}, "code": {"ih"}, "section": {"s4"}, "from": {"4"}, "to": {"4"},
		"body": {body}, "_next": {webOrigin + "/bills/us-119-hr-4127/v/ih"},
	}
}

// TestFormsShowTheWarningAndSignInChoice: a form page holds the public-content warning and the person's
// token; without a session it offers sign-in and keeps the way back.
func TestFormsShowTheWarningAndSignInChoice(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	out := e.browser()
	page := out.do(http.MethodGet, "/forms/comment?bill=us-119-hr-4127&code=ih&section=s4&from=4&to=4", nil, "")
	if page.StatusCode != http.StatusOK || !strings.Contains(page.Body, "signin-google") || strings.Contains(page.Body, `name="_csrf"`) {
		t.Fatalf("signed out: %d %s", page.StatusCode, page.Body)
	}
	b, csrf := signedIn(t, e, subjTester)
	page = b.do(http.MethodGet, "/forms/comment?bill=us-119-hr-4127&code=ih&section=s4&from=4&to=4", nil, "")
	if !strings.Contains(page.Body, `name="_csrf" value="`+csrf+`"`) {
		t.Errorf("the form lacks the person's token: %s", page.Body)
	}
	if !strings.Contains(page.Body, "Comments and suggested edits are public.") || !strings.Contains(review.PublicContentWarning, "Comments and suggested edits are public.") {
		t.Errorf("the public-content warning is not shown: %s", page.Body)
	}
	if got := b.do(http.MethodGet, "/forms/nope", nil, ""); got.StatusCode != http.StatusNotFound {
		t.Errorf("unknown form: %d", got.StatusCode)
	}
}

// TestFormPostRunsEveryBarrier: the translated request passes the same barriers as a JSON write.
func TestFormPostRunsEveryBarrier(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	b, csrf := signedIn(t, e, subjTester)
	if r := formPost(t, b, "comment", "", commentForm("hello"), webOrigin); r.StatusCode != http.StatusForbidden || !strings.Contains(r.Body, "expired") {
		t.Errorf("no token: %d %s", r.StatusCode, r.Body)
	}
	if r := formPost(t, b, "comment", "wrong", commentForm("hello"), webOrigin); r.StatusCode != http.StatusForbidden {
		t.Errorf("wrong token: %d", r.StatusCode)
	}
	if r := formPost(t, b, "comment", csrf, commentForm("hello"), "https://evil.example"); r.StatusCode != http.StatusForbidden {
		t.Errorf("foreign origin: %d", r.StatusCode)
	}
	if r := formPost(t, b, "comment", csrf, commentForm("hello"), ""); r.StatusCode != http.StatusForbidden {
		t.Errorf("no origin: %d", r.StatusCode)
	}
	out := e.browser()
	if r := formPost(t, out, "comment", csrf, commentForm("hello"), webOrigin); r.StatusCode != http.StatusOK || !strings.Contains(r.Body, "signin-google") {
		t.Errorf("no session: %d %s", r.StatusCode, r.Body)
	}
	if r := b.do(http.MethodPost, "/forms/comment", http.Header{"Origin": {webOrigin}, "Content-Type": {"application/json"}}, "{}"); r.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("json to a form route: %d", r.StatusCode)
	}
}

// TestFormsWriteAndLandOnTheItem: a comment and a suggested edit post as forms, answer 303 to the new item's
// page with a written marker (no count), and a bad field comes back with the person's words kept.
func TestFormsWriteAndLandOnTheItem(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	b, csrf := signedIn(t, e, subjTester)
	r := formPost(t, b, "comment", csrf, commentForm("A fair point"), webOrigin)
	loc := r.Header.Get("Location")
	if r.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, webOrigin+"/threads/") || !strings.HasSuffix(loc, "?written=comment") {
		t.Fatalf("comment: %d %q", r.StatusCode, loc)
	}
	sv := commentForm("")
	sv.Del("body")
	sv.Set("title", "Publish hours")
	sv.Set("replacement", "publish the hours online")
	sv.Set("reason", "People need them")
	r = formPost(t, b, "suggest", csrf, sv, webOrigin)
	loc = r.Header.Get("Location")
	if r.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, webOrigin+"/suggestions/") {
		t.Fatalf("suggest: %d %q", r.StatusCode, loc)
	}
	assertBadFields(t, b, csrf)
}

func assertBadFields(t *testing.T, b *browser, csrf string) {
	t.Helper()
	bad := commentForm("")
	if r := formPost(t, b, "comment", csrf, bad, webOrigin); r.StatusCode != http.StatusBadRequest || !strings.Contains(r.Body, "is required") {
		t.Errorf("empty body: %d %s", r.StatusCode, r.Body)
	}
	bad.Set("from", "x")
	bad.Set("body", "kept words")
	if r := formPost(t, b, "comment", csrf, bad, webOrigin); r.StatusCode != http.StatusBadRequest || !strings.Contains(r.Body, "kept words") {
		t.Errorf("bad line: %d, words not kept: %s", r.StatusCode, r.Body)
	}
	off := commentForm("Elsewhere")
	off.Set("_next", "https://evil.example/x")
	if r := formPost(t, b, "comment", csrf, off, webOrigin); !strings.HasPrefix(r.Header.Get("Location"), webOrigin+"/threads/") {
		t.Errorf("a foreign next must not be followed: %q", r.Header.Get("Location"))
	}
}

// TestFormsSignalsAndRefusals: support and withdraw as forms; a revision of a supported suggested edit is
// accepted whatever it changes (M2-24), and a stale base revision shows the handler's own message.
func TestFormsSignalsAndRefusals(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	b, csrf := signedIn(t, e, subjTester)
	sv := commentForm("")
	sv.Del("body")
	sv.Set("title", "T")
	sv.Set("replacement", "publish the hours online")
	sv.Set("reason", "r")
	loc := formPost(t, b, "suggest", csrf, sv, webOrigin).Header.Get("Location")
	sid := strings.TrimSuffix(strings.TrimPrefix(loc, webOrigin+"/suggestions/"), "?written=suggest")

	next := webOrigin + "/suggestions/" + sid
	r := formPost(t, b, "support", csrf, url.Values{"id": {sid}, "_next": {next}}, webOrigin)
	if r.StatusCode != http.StatusSeeOther || !strings.HasSuffix(r.Header.Get("Location"), "?item="+sid+"&written=support") {
		t.Fatalf("support: %d %q %s", r.StatusCode, r.Header.Get("Location"), r.Body)
	}
	if page := b.do(http.MethodGet, "/account/signals", nil, ""); !strings.Contains(page.Body, sid) || !strings.Contains(page.Body, "Withdraw") {
		t.Errorf("the signals page lacks the support: %s", page.Body)
	}
	assertRevisions(t, b, csrf, sid, next)
	if r := formPost(t, b, "unsupport", csrf, url.Values{"id": {sid}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusSeeOther {
		t.Errorf("withdraw support: %d", r.StatusCode)
	}
	if page := b.do(http.MethodGet, "/account/signals", nil, ""); strings.Contains(page.Body, sid) {
		t.Errorf("a withdrawn support is still listed: %s", page.Body)
	}
	assertBillSignals(t, b, csrf, next)
	// Someone else cannot withdraw it.
	o, ocsrf := signedIn(t, e, subjSteward)
	if r := formPost(t, o, "withdraw-suggestion", ocsrf, url.Values{"id": {sid}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusNotFound {
		t.Errorf("another person's withdraw: %d", r.StatusCode)
	}
	if r := formPost(t, b, "withdraw-suggestion", csrf, url.Values{"id": {sid}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusSeeOther {
		t.Errorf("withdraw suggestion: %d %s", r.StatusCode, r.Body)
	}
}

// TestSignInReturnsToTheForm: sign-in with a next address on the web host or this service lands there.
func TestSignInReturnsToTheForm(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	for _, tc := range []struct{ next, want string }{
		{e.srv.URL + "/forms/comment?x=1", e.srv.URL + "/forms/comment?x=1"},
		{"https://evil.example/", webOrigin + "/"},
	} {
		b := e.browser()
		start := b.do(http.MethodGet, "/auth/google/start?next="+url.QueryEscape(tc.next), nil, "")
		authz, _ := url.Parse(start.Header.Get("Location"))
		q := authz.Query()
		q.Set("principal", subjTester)
		pick := b.do(http.MethodGet, e.srv.URL+"/standin/google/pick?"+q.Encode(), nil, "")
		done := b.do(http.MethodGet, pick.Header.Get("Location"), nil, "")
		if got := done.Header.Get("Location"); got != tc.want {
			t.Errorf("next %q landed on %q, want %q", tc.next, got, tc.want)
		}
	}
}

func assertRevisions(t *testing.T, b *browser, csrf, sid, next string) {
	t.Helper()
	rev := func(text string) *reply {
		return formPost(t, b, "revise", csrf, url.Values{
			"id": {sid}, "base_revision": {"1"}, "title": {"T"}, "replacement": {text}, "reason": {"r"}, "_next": {next},
		}, webOrigin)
	}
	if r := rev("post the hours online"); r.StatusCode != http.StatusSeeOther {
		t.Errorf("a rewrite after support: %d %s", r.StatusCode, r.Body)
	}
	// The same base revision again is stale: the page says why in the handler's own words, and keeps the words.
	if r := rev("publish the clinic hours online daily"); r.StatusCode != http.StatusConflict || !strings.Contains(r.Body, "base_revision is not the latest revision") || !strings.Contains(r.Body, "publish the clinic hours online daily") {
		t.Errorf("stale base: %d %s", r.StatusCode, r.Body)
	}
}

func assertBillSignals(t *testing.T, b *browser, csrf, next string) {
	t.Helper()
	// A bill signal switches directly between support and oppose.
	bill := "us-119-hr-4127"
	for _, name := range []string{"bill-support", "bill-oppose", "bill-withdraw"} {
		if r := formPost(t, b, name, csrf, url.Values{"id": {bill}, "_next": {next}}, webOrigin); r.StatusCode != http.StatusSeeOther {
			t.Errorf("%s: %d %s", name, r.StatusCode, r.Body)
		}
	}
}
