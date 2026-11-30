package writeapi_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// TestSuggestionLineLimit: without the steward role a suggested edit covers at
// most three lines, counted exactly as chosen (M2-24: nested lines are no longer
// added); a steward has no limit (M2-19, operator 2026-11-28).
func TestSuggestionLineLimit(t *testing.T) {
	t.Parallel()
	e, _ := modEnv(t)
	tester := newClient(t, e, subjTester)
	steward := newClient(t, e, subjSteward)
	body := func(from, to string) string {
		return `{"anchor":` + anchorAt(from, to) + `,"title":"Clearer","replacement":"words","reason":"plain"}`
	}

	// Line 1 of s4 starts a block of three lines; a suggested edit on line 1 alone is stored as line 1 alone.
	ok := tester.do(http.MethodPost, "/v1/suggestions", body("1", "1"), http.StatusCreated)
	if a, _ := ok["anchor"].(map[string]any); a["from"] != float64(1) || a["to"] != float64(1) {
		t.Fatalf("anchor was not kept exactly: %v", a)
	}
	// Any part of a block, in the middle or crossing its end, is kept as chosen (M2-24, operator round 4).
	for _, r := range [][2]string{{"2", "3"}, {"2", "2"}, {"3", "5"}, {"1", "3"}} {
		got := tester.do(http.MethodPost, "/v1/suggestions", body(r[0], r[1]), http.StatusCreated)
		a, _ := got["anchor"].(map[string]any)
		if a["from"].(float64) != atof(r[0]) || a["to"].(float64) != atof(r[1]) {
			t.Fatalf("lines %v stored as %v", r, a)
		}
	}
	// Four lines are more than the limit of three.
	refused := tester.do(http.MethodPost, "/v1/suggestions", body("1", "4"), http.StatusBadRequest)
	if d := str(refused, "detail"); !strings.Contains(d, "at most 3 lines") {
		t.Fatalf("the refusal does not say why: %q", d)
	}
	// A steward has no limit, and the lines are still exactly those chosen.
	long := steward.do(http.MethodPost, "/v1/suggestions", body("1", "4"), http.StatusCreated)
	if a, _ := long["anchor"].(map[string]any); a["to"] != float64(4) {
		t.Fatalf("steward anchor: %v", a)
	}
}

// TestSuggestionComments: a suggested edit has its own thread, open to every
// invited reviewer; the first comment creates it, it carries the suggestion's
// id, and a withdrawn suggestion takes no more comments.
func TestSuggestionComments(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	tester := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)
	sid := newModerationSuggestion(t, tester)

	first := other.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"Why not say hours?"}`, http.StatusCreated)
	second := tester.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"Good point"}`, http.StatusCreated)
	tid := "ts-" + sid
	if str(first, "thread_id") != tid || str(second, "thread_id") != tid {
		t.Fatalf("comments are not in the suggestion's thread %s: %v %v", tid, first, second)
	}
	th, err := store.GetThread(t.Context(), tid)
	if err != nil || th.SuggestionID != sid {
		t.Fatalf("thread: %+v, %v", th, err)
	}
	comments, _ := store.ListComments(t.Context(), tid, data.Page{})
	if len(comments.Items) != 2 {
		t.Fatalf("want 2 comments in the thread, got %d", len(comments.Items))
	}
	assertNoIdentity(t, th, comments)

	other.do(http.MethodPost, "/v1/suggestions/nosuch/comments", `{"body":"x"}`, http.StatusNotFound)
	other.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"  "}`, http.StatusBadRequest)
	// Another person's comment keeps the author from withdrawing (M2-22); once it is withdrawn, the author may.
	tester.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusConflict)
	other.do(http.MethodDelete, "/v1/comments/"+str(first, "id"), "", http.StatusNoContent)
	tester.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNoContent)
	other.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"too late"}`, http.StatusConflict)
}

// TestOwnedAnswersOnlyForTheCaller: the ownership call returns the subset of
// the asked items the signed-in person wrote, never caches, and says nothing
// about another person's items: they are absent, like items that do not exist.
func TestOwnedAnswersOnlyForTheCaller(t *testing.T) {
	t.Parallel()
	e, _ := modEnv(t)
	tester := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)

	sid := newModerationSuggestion(t, tester)
	th := tester.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"A comment"}`, http.StatusCreated)
	tid, cid := str(th, "id"), str(th["root"].(map[string]any), "id")
	items := `{"items":[{"kind":"suggestion","id":"` + sid + `"},{"kind":"thread","id":"` + tid + `"},` +
		`{"kind":"comment","id":"` + cid + `"},{"kind":"comment","id":"nosuch"}]}`

	mine := tester.do(http.MethodPost, "/v1/me/owned", items, http.StatusOK)
	if got, _ := mine["items"].([]any); len(got) != 3 {
		t.Fatalf("the author should own 3 of the 4 items: %v", mine)
	}
	theirs := other.do(http.MethodPost, "/v1/me/owned", items, http.StatusOK)
	if got, _ := theirs["items"].([]any); len(got) != 0 {
		t.Fatalf("another person must own none of them: %v", theirs)
	}
	// The answer for an item another person wrote equals the answer for one that does not exist.
	absent := other.do(http.MethodPost, "/v1/me/owned", `{"items":[{"kind":"comment","id":"nosuch"}]}`, http.StatusOK)
	if got, _ := absent["items"].([]any); len(got) != 0 {
		t.Fatalf("absent: %v", absent)
	}

	res, err := tester.h.Do(t.Context(), http.MethodPost, "/v1/me/owned", nil, ownedHeader(tester), []byte(items))
	if err != nil || res.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("cache control %q, err %v", res.Header.Get("Cache-Control"), err)
	}
}

// TestOwnedRefusesWhatIsNotAnOwnershipQuestion: a bad id, too many items, and a
// request without the anti-forgery token are refused.
func TestOwnedRefusesWhatIsNotAnOwnershipQuestion(t *testing.T) {
	t.Parallel()
	e, _ := modEnv(t)
	tester := newClient(t, e, subjTester)
	hdr := ownedHeader(tester)
	if got := rawOwned(t, e.srv.URL, `{"items":[{"kind":"comment","id":"bad id"}]}`, hdr); got != http.StatusBadRequest {
		t.Fatalf("a bad id: status %d", got)
	}
	many := `{"items":[` + strings.Repeat(`{"kind":"comment","id":"c1"},`, 100) + `{"kind":"comment","id":"c1"}]}`
	if got := rawOwned(t, e.srv.URL, many, hdr); got != http.StatusBadRequest {
		t.Fatalf("101 items: status %d", got)
	}
	noCSRF := hdr.Clone()
	noCSRF.Del("X-Csrf-Token")
	if got := rawOwned(t, e.srv.URL, `{"items":[]}`, noCSRF); got != http.StatusForbidden {
		t.Fatalf("without the token: status %d", got)
	}
}

// ownedHeader is the headers of a signed-in write: the cookie, Origin, and token.
func ownedHeader(c *client) http.Header {
	hdr := writeHdr(c.csrf)
	hdr.Set("Cookie", "__session="+c.b.cookies["__session"])
	return hdr
}

// rawOwned posts to the ownership call by plain HTTP: the contract harness refuses bodies the contract does
// not allow before they are sent, and these tests send some.
func rawOwned(t *testing.T, base, body string, h http.Header) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/v1/me/owned", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// TestSuggestionLineLimitIsConfiguration: the limit is a setting (SUGGESTION_MAX_LINES): the default is 3, another
// value changes where the refusal falls and what the message says, 0 is no limit, and GET /v1/me publishes it to
// signed-in and signed-out pages alike so the app uses the same one.
func TestSuggestionLineLimitIsConfiguration(t *testing.T) {
	t.Parallel()
	body := `{"anchor":` + anchorAt("1", "6") + `,"title":"T","replacement":"w","reason":"r"}` // six lines
	for _, tc := range []struct {
		name  string
		lines int
		want  int
		msg   string
	}{
		{"default", 0, http.StatusBadRequest, "at most 3 lines"},
		{"four", 4, http.StatusBadRequest, "at most 4 lines"},
		{"six", 6, http.StatusCreated, ""},
		{"none", -1, http.StatusCreated, ""},
	} {
		e, _ := modEnvLines(t, tc.lines)
		tester := newClient(t, e, subjTester)
		got := tester.do(http.MethodPost, "/v1/suggestions", body, tc.want)
		if d := str(got, "detail"); tc.msg != "" && !strings.Contains(d, tc.msg) {
			t.Errorf("%s: detail %q lacks %q", tc.name, d, tc.msg)
		}
		me := tester.do(http.MethodGet, "/v1/me", "", http.StatusOK)
		want := float64(tc.lines)
		switch {
		case tc.lines == 0:
			want = 3
		case tc.lines < 0:
			want = 0
		}
		if me["suggestion_max_lines"] != want {
			t.Errorf("%s: /v1/me says %v, want %v", tc.name, me["suggestion_max_lines"], want)
		}
	}
}

// TestSuggestionLimitIsPublishedSignedOut: a signed-out page learns the limit from GET /v1/me too.
func TestSuggestionLimitIsPublishedSignedOut(t *testing.T) {
	t.Parallel()
	e, _ := modEnvLines(t, 0)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.srv.URL+"/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var signedOut map[string]any
	err = json.NewDecoder(out.Body).Decode(&signedOut)
	_ = out.Body.Close()
	if err != nil || signedOut["suggestion_max_lines"] != float64(3) {
		t.Fatalf("signed out: %v, %v", signedOut, err)
	}
}

// atof reads a small line number for a float comparison against decoded JSON.
func atof(v string) float64 {
	n, _ := strconv.Atoi(v)
	return float64(n)
}
