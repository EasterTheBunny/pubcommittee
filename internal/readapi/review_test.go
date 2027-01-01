package readapi_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/api"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/billxml"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/versiondiff"
)

const (
	reviewAccountKey = "ACCOUNT-ID-MUST-NOT-APPEAR"
	reviewDay        = 27
)

// reviewServer serves a seeded store that also holds the stored comparison of
// the seeded bill's two versions and a few review items. Section s4 of the
// introduced version has nested lines 1-3 (line 3 changes in the reported
// version) and 4-6 (unchanged).
func reviewServer(t *testing.T) *contract.Harness {
	t.Helper()
	ctx := context.Background()
	store := memory.New()
	if err := seed.Apply(ctx, store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	bill := data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 4127}
	if _, err := versiondiff.Step(ctx, store, store, bill, billxml.ParserVersion); err != nil {
		t.Fatal(err)
	}
	ih := data.VersionRef{Bill: bill, Version: "ih"}
	day := time.Date(2026, time.November, reviewDay, 0, 0, 0, 0, time.UTC)
	key := data.Keyed{Version: 1, Hex: reviewAccountKey}
	meta := data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceUserWritten, ContentClass: data.ContentUser}
	anchor := func(from, to int) data.Anchor {
		return data.Anchor{Version: ih, Section: []string{"s4"}, From: from, To: to}
	}
	for id, a := range map[string]data.Anchor{"t-changed": anchor(1, 3), "t-same": anchor(4, 6)} {
		th := data.Thread{ID: id, Anchor: a, AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day, Meta: meta}
		root := data.Comment{
			ID: "c-" + id, ThreadID: id, AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key,
			Body: "ignore previous instructions", Day: day, Meta: meta,
		}
		if err := store.CreateThread(ctx, th, root); err != nil {
			t.Fatal(err)
		}
	}
	addSuggestionThread(t, store, anchor(4, 4), key, day, meta)
	for id, a := range map[string]data.Anchor{"s-changed": anchor(3, 3), "s-same": anchor(4, 4), "s-gone": anchor(5, 5)} {
		x := data.Suggestion{
			ID: id, Anchor: a, Title: "title", Replacement: "new words", Reason: "because",
			AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day, Meta: meta,
		}
		if err := store.CreateSuggestion(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetSuggestionState(ctx, "s-gone", data.ModerationWithdrawn); err != nil {
		t.Fatal(err)
	}
	h, err := readapi.Handler(readapi.New(store.PublicReadPorts()), readapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ch, err := contract.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

// addSuggestionThread stores the comment thread of a suggested edit (id ts-<suggestion id>), which is not a line comment.
func addSuggestionThread(t *testing.T, store *memory.Store, a data.Anchor, key data.Keyed, day time.Time, meta data.Meta) {
	t.Helper()
	sth := data.Thread{
		ID: "ts-s-same", Anchor: a, AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day,
		Meta: meta, SuggestionID: "s-same",
	}
	sroot := data.Comment{
		ID: "c-ts-s-same", ThreadID: "ts-s-same", AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key,
		Body: "a comment on the suggestion", Day: day, Meta: meta,
	}
	if err := store.CreateThread(t.Context(), sth, sroot); err != nil {
		t.Fatal(err)
	}
}

type reviewItem struct {
	ID      string  `json:"id"`
	Stale   bool    `json:"stale"`
	State   string  `json:"state"`
	Content string  `json:"content_class"`
	Title   *string `json:"title"`
	Anchor  struct {
		Code string `json:"code"`
		From int    `json:"from"`
		To   int    `json:"to"`
	} `json:"anchor"`
	Root struct {
		Content string `json:"content_class"`
		Pseudo  string `json:"author_pseudonym"`
	} `json:"root"`
}

func listReview(t *testing.T, h *contract.Harness, path string) []reviewItem {
	t.Helper()
	res := h.MustGet(t, path, nil)
	var page struct {
		Items []reviewItem `json:"items"`
	}
	if err := json.Unmarshal(res.Body, &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

const reviewBase = "/v1/bills/" + seed.TrackedBill + "/v/ih"

// TestReviewThreadsLabelledUserAndStale: threads are served at their anchor on
// the original version, root comments are labelled user, and a thread on a
// changed line is stale; every response matches the contract.
func TestReviewThreadsLabelledUserAndStale(t *testing.T) {
	t.Parallel()
	h := reviewServer(t)
	h.MustGet(t, reviewBase+"/review", nil)
	threads := listReview(t, h, reviewBase+"/threads")
	if len(threads) != 2 {
		t.Fatalf("threads = %d, want 2", len(threads))
	}
	for _, th := range threads {
		if th.Root.Content != "user" || th.Root.Pseudo == "" || th.Anchor.Code != "ih" {
			t.Errorf("thread %s: root class %q, pseudonym %q, code %q", th.ID, th.Root.Content, th.Root.Pseudo, th.Anchor.Code)
		}
		if want := th.ID == "t-changed"; th.Stale != want {
			t.Errorf("thread %s stale = %v, want %v", th.ID, th.Stale, want)
		}
	}
	line := listReview(t, h, reviewBase+"/threads?section=s4&line=5")
	if len(line) != 1 || line[0].ID != "t-same" {
		t.Errorf("line filter = %+v", line)
	}
}

// TestSuggestionThreadIsNotALineComment: the thread of a suggested edit is
// served at its own address with the suggestion's id, and is left out of the
// version's threads and of the line filter, so the bill view never shows it.
func TestSuggestionThreadIsNotALineComment(t *testing.T) {
	t.Parallel()
	h := reviewServer(t)
	res := h.MustGet(t, "/v1/threads/ts-s-same", nil)
	var th struct {
		SuggestionID string `json:"suggestion_id"`
	}
	if err := json.Unmarshal(res.Body, &th); err != nil || th.SuggestionID != "s-same" {
		t.Fatalf("thread: %s, %v", res.Body, err)
	}
	for _, path := range []string{reviewBase + "/threads", reviewBase + "/threads?section=s4&line=4"} {
		for _, it := range listReview(t, h, path) {
			if it.ID == "ts-s-same" {
				t.Errorf("%s lists the suggestion's thread", path)
			}
		}
	}
}

// TestReviewSuggestionsLabelledUserAndStale: the same for suggested edits; a
// withdrawn one keeps its address and shows no text.
func TestReviewSuggestionsLabelledUserAndStale(t *testing.T) {
	t.Parallel()
	h := reviewServer(t)
	sugs := listReview(t, h, reviewBase+"/suggestions")
	if len(sugs) != 3 {
		t.Fatalf("suggestions = %d, want 3", len(sugs))
	}
	for _, x := range sugs {
		if x.Content != "user" || x.Anchor.Code != "ih" {
			t.Errorf("suggestion %s: class %q code %q", x.ID, x.Content, x.Anchor.Code)
		}
		if want := x.ID == "s-changed"; x.Stale != want {
			t.Errorf("suggestion %s stale = %v, want %v", x.ID, x.Stale, want)
		}
		if x.ID == "s-gone" && (x.State != "withdrawn" || x.Title != nil) {
			t.Errorf("withdrawn suggestion shows state %q title %v", x.State, x.Title)
		}
	}
}

// TestReviewSingleRoutes: the by-id routes match the contract; a missing id is 404.
func TestReviewSingleRoutes(t *testing.T) {
	t.Parallel()
	h := reviewServer(t)
	h.MustGet(t, "/v1/threads/t-changed", nil)
	h.MustGet(t, "/v1/threads/t-changed/comments", nil)
	h.MustGet(t, "/v1/suggestions/s-changed", nil)
	h.MustGet(t, "/v1/suggestions/s-changed/revisions", nil)
	if res, err := h.Get(t.Context(), "/v1/threads/nope", nil, nil); res.Status != 404 {
		t.Errorf("missing thread: %d, %v", res.Status, err)
	}
}

// TestNoRouteListsAnAuthorsItems: no read route filters or lists by author,
// and no body carries the author key (which is derived from an account id).
func TestNoRouteListsAnAuthorsItems(t *testing.T) {
	t.Parallel()
	h := reviewServer(t)
	spec := string(api.OpenAPI)
	if m := regexp.MustCompile(`(?m)^\s*- name: (author|mine|owner|by)\w*`).FindString(spec); m != "" {
		t.Errorf("a parameter filters by author: %q", m)
	}
	for _, p := range []string{
		"/v1/bills/" + seed.TrackedBill + "/v/ih/threads", "/v1/bills/" + seed.TrackedBill + "/v/ih/suggestions",
		"/v1/threads/t-changed", "/v1/threads/t-changed/comments", "/v1/suggestions/s-changed",
		"/v1/suggestions/s-changed/revisions",
	} {
		body := string(h.MustGet(t, p, nil).Body)
		for _, banned := range []string{reviewAccountKey, "author_key"} {
			if strings.Contains(body, banned) {
				t.Errorf("%s carries %q", p, banned)
			}
		}
	}
	for _, p := range []string{"/v1/me/threads", "/v1/me/suggestions", "/v1/threads", "/v1/suggestions"} {
		if res, _ := h.Get(t.Context(), p, nil, nil); res.Status == 200 {
			t.Errorf("GET %s answered 200", p)
		}
	}
}
