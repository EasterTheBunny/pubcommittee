package writeapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// reviewEnv is a write-api over a memory store seeded with the invented
// fixture bills (section s4 of hr-4127 "ih" has nested lines 1-3 and 4-6).
func reviewEnv(t *testing.T) (*env, *memory.Store) {
	t.Helper()
	store := memory.New()
	if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
	return newEnv(t, envOpts{review: rp}), store
}

type client struct {
	t    *testing.T
	b    *browser
	csrf string
	h    *contract.Harness
}

func newClient(t *testing.T, e *env, subject string) *client {
	t.Helper()
	b, csrf := signedIn(t, e, subject)
	h, err := contract.New(e.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	h.HTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &client{t: t, b: b, csrf: csrf, h: h}
}

// do sends a write through the contract harness, which checks the request and
// the response against api/openapi.yaml.
func (c *client) do(method, path, body string, want int) map[string]any {
	c.t.Helper()
	hdr := writeHdr(c.csrf)
	hdr.Set("Cookie", "__session="+c.b.cookies["__session"])
	res, err := c.h.Do(c.t.Context(), method, path, nil, hdr, []byte(body))
	if err != nil || res.Status != want {
		c.t.Fatalf("%s %s: status %d (want %d), contract: %v, body %s", method, path, res.Status, want, err, res.Body)
	}
	var out map[string]any
	if len(res.Body) > 0 && strings.HasPrefix(res.Header.Get("Content-Type"), "application/") {
		_ = json.Unmarshal(res.Body, &out)
	}
	return out
}

func anchorAt(from, to string) string {
	return `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":` + from + `,"to":` + to + `}`
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// TestThreadsAndComments: create, reply, withdraw; only the author withdraws,
// anyone else gets 404; the stored documents carry a pseudonym, no identity.
func TestThreadsAndComments(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	tester := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)

	th := tester.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("1", "1")+`,"body":"Why this wording?"}`, http.StatusCreated)
	anchor, _ := th["anchor"].(map[string]any)
	// A comment keeps exactly the lines chosen, even part of a block (M2-22).
	if anchor["extended"] == true || anchor["to"] != float64(1) || anchor["from"] != float64(1) {
		t.Fatalf("a comment's anchor was widened over the nested lines: %v", anchor)
	}
	tid := str(th, "id")
	reply := tester.do(http.MethodPost, "/v1/threads/"+tid+"/comments", `{"body":"A reply"}`, http.StatusCreated)
	cid := str(reply, "id")
	if reply["content_class"] != "user" || str(reply, "author_pseudonym") != str(th["root"].(map[string]any), "author_pseudonym") {
		t.Fatalf("reply: %v", reply)
	}
	other.do(http.MethodDelete, "/v1/comments/"+cid, "", http.StatusNotFound)
	tester.do(http.MethodDelete, "/v1/comments/"+cid, "", http.StatusNoContent)
	tester.do(http.MethodDelete, "/v1/comments/"+cid, "", http.StatusNoContent)
	got, err := store.GetComment(t.Context(), cid)
	if err != nil || got.State != data.ModerationWithdrawn {
		t.Fatalf("comment after withdrawal: %+v, %v", got, err)
	}
	thread, _ := store.GetThread(t.Context(), tid)
	comments, _ := store.ListComments(t.Context(), tid, data.Page{})
	assertNoIdentity(t, thread, comments)
}

// assertNoIdentity fails when a stored document holds the provider subject or
// an account id.
func assertNoIdentity(t *testing.T, docs ...any) {
	t.Helper()
	for _, v := range docs {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), subjTester) || strings.Contains(string(b), "acct") {
			t.Errorf("stored document holds identity data: %s", b)
		}
	}
}

// TestSuggestionsReviseAndWithdraw: unsupported suggestions revise freely, a
// stale base is a conflict, only the author revises or withdraws, an empty
// replacement is a deletion.
func TestSuggestionsReviseAndWithdraw(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	tester := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)

	sg := tester.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("4", "4")+`,"title":"Clearer","replacement":"The Secretary shall publish hours","reason":"plain words"}`,
		http.StatusCreated)
	sid := str(sg, "id")
	other.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions",
		`{"base_revision":1,"title":"x","replacement":"y","reason":"z"}`, http.StatusNotFound)
	other.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNotFound)
	tester.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions",
		`{"base_revision":1,"title":"Clearer","replacement":"Totally different","reason":"plain words"}`, http.StatusCreated)
	tester.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions",
		`{"base_revision":1,"title":"a","replacement":"b","reason":"c"}`, http.StatusConflict)
	tester.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNoContent)
	tester.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions",
		`{"base_revision":2,"title":"a","replacement":"b","reason":"c"}`, http.StatusConflict)
	x, err := store.GetSuggestion(t.Context(), sid)
	if err != nil || x.State != data.ModerationWithdrawn || x.Revision != 2 {
		t.Fatalf("suggestion: %+v, %v", x, err)
	}
	tester.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("5", "5")+`,"title":"Delete","replacement":"","reason":"not needed"}`, http.StatusCreated)
}

// TestPseudonymIsPerBill: the same person has one name in a bill and another
// in a different bill.
func TestPseudonymIsPerBill(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	a := `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":4,"to":4}`
	b := `{"bill":"us-119-s-88","code":"is","section":"s1","from":1,"to":1}`
	one := c.do(http.MethodPost, "/v1/threads", `{"anchor":`+a+`,"body":"one"}`, http.StatusCreated)
	two := c.do(http.MethodPost, "/v1/threads", `{"anchor":`+a+`,"body":"two"}`, http.StatusCreated)
	name := func(m map[string]any) string { return str(m["root"].(map[string]any), "author_pseudonym") }
	if name(one) != name(two) {
		t.Fatalf("names differ inside one bill: %q, %q", name(one), name(two))
	}
	three := c.do(http.MethodPost, "/v1/threads", `{"anchor":`+b+`,"body":"x"}`, http.StatusCreated)
	if name(three) == name(one) {
		t.Errorf("same name in two bills: %q", name(one))
	}
}

// TestSupportedSuggestionRevisesFreely: a revision is free at any time (M2-24); one saved after support is
// marked supported (its supporters and commenters are told), the suggestion reads as edited, and support is
// untouched.
func TestSupportedSuggestionRevisesFreely(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	c := newClient(t, e, subjTester)
	sg := c.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("4", "4")+`,"title":"T","replacement":"publish the hours online","reason":"r"}`, http.StatusCreated)
	sid := str(sg, "id")
	rev := func(base int, text string) string {
		return `{"base_revision":` + strconv.Itoa(base) + `,"title":"T","replacement":"` + text + `","reason":"r"}`
	}
	// No support yet: a rewrite is fine and the suggestion is not marked edited.
	c.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions", rev(1, "publish the hours online"), http.StatusCreated)
	if x, _ := store.GetSuggestion(t.Context(), sid); x.Edited {
		t.Fatal("marked edited before anyone took part")
	}

	sig := write.Signal{
		Key: data.Keyed{Version: 1, Hex: "ab"}, Item: data.ItemRef{Kind: data.ItemSupport, ID: sid},
		Value: write.SignalSupport, CreatedDay: e.clock().Truncate(24 * time.Hour),
	}
	if err := e.ports.Signals.Create(t.Context(), sig); err != nil {
		t.Fatal(err)
	}
	// A rewrite that removes and reorders words is accepted, then an addition.
	c.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions", rev(2, "post the hours online"), http.StatusCreated)
	c.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions", rev(3, "publish the clinic hours online daily"), http.StatusCreated)
	assertRevisedFreely(t, e, store, sid, sig.Item)
}

// assertRevisedFreely checks what a revision after support leaves: the supported marks, edited, and support.
func assertRevisedFreely(t *testing.T, e *env, store *memory.Store, sid string, item data.ItemRef) {
	t.Helper()
	revs, err := store.ListRevisions(t.Context(), sid)
	if err != nil || len(revs) != 4 || revs[1].Supported || !revs[2].Supported || !revs[3].Supported {
		t.Fatalf("revisions = %+v, %v; want the last two marked supported", revs, err)
	}
	if x, _ := store.GetSuggestion(t.Context(), sid); !x.Edited {
		t.Fatal("not marked edited after a revision with support")
	}
	if tot, err := e.ports.Signals.Aggregate(t.Context(), item, e.clock().AddDate(0, 0, 1)); err != nil || tot.Support != 1 {
		t.Fatalf("support after revision = %+v, %v", tot, err)
	}
}

// TestReviewWritesNeedTheBarriers: the review routes are registered on the
// guarded path, so they refuse a request without the anti-forgery token.
func TestReviewWritesNeedTheBarriers(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	hdr := writeHdr("")
	resp := c.b.do(http.MethodPost, "/v1/threads", hdr, `{"anchor":`+anchorAt("4", "4")+`,"body":"x"}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("no token: status %d", resp.StatusCode)
	}
	anon := e.browser()
	resp = anon.do(http.MethodPost, "/v1/suggestions", writeHdr("x"), `{}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session: status %d", resp.StatusCode)
	}
}

// TestWrittenItemsSurviveRestartAndAppearAtTheirAnchor: items written through
// write-api onto the local document store are served by a read-api built on a
// new store over the same directory (a restart), labelled user, at the
// version they were written on.
func TestWrittenItemsSurviveRestartAndAppearAtTheirAnchor(t *testing.T) {
	t.Parallel()
	text := memory.New()
	if err := seed.Apply(t.Context(), text.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	docs, err := fsdocs.New(fsdocs.Config{Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, envOpts{review: &writeapi.ReviewPorts{Items: docs, Reader: docs, Text: text, Docs: text}})
	c := newClient(t, e, subjTester)
	c.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"A comment"}`, http.StatusCreated)
	c.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("4", "4")+`,"title":"T","replacement":"new text","reason":"r"}`, http.StatusCreated)

	reopened, err := fsdocs.New(fsdocs.Config{Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	ports := text.PublicReadPorts()
	ports.Reviews = reopened
	h, err := readapi.Handler(readapi.New(ports), readapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	rh, err := contract.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	assertServedAsUser(t, rh, "threads")
	assertServedAsUser(t, rh, "suggestions")
}

// assertServedAsUser checks that the version page lists exactly one item of
// the kind at the anchor and that it is labelled user.
func assertServedAsUser(t *testing.T, rh *contract.Harness, kind string) {
	t.Helper()
	res := rh.MustGet(t, "/v1/bills/"+seed.TrackedBill+"/v/ih/"+kind+"?section=s4&line=4", nil)
	var page struct {
		Items []struct {
			Content string `json:"content_class"`
			Root    struct {
				Content string `json:"content_class"`
			} `json:"root"`
		} `json:"items"`
	}
	if err := json.Unmarshal(res.Body, &page); err != nil || len(page.Items) != 1 {
		t.Fatalf("%s after restart: %d items, %v", kind, len(page.Items), err)
	}
	if page.Items[0].Content != "user" && page.Items[0].Root.Content != "user" {
		t.Errorf("%s item not labelled user: %+v", kind, page.Items[0])
	}
}
