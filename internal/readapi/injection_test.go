package readapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/billxml"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/exports"
	"github.com/easterthebunny/pubcommittee/internal/injectcorpus"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/versiondiff"
)

// M2-13: the seeded injection corpus goes in as user text on every kind of
// review item, a count batch and an exports run follow, and every machine
// response is walked: a corpus marker may appear only under a field labelled
// user, and never under a field a machine summarizes from.

const injDay = 27

// injSummaryKeys are fields that carry platform-written summaries, previews,
// and headings. User text never appears under them, whatever the label above.
func injSummaryKeys() []string {
	return []string{
		"short_form", "bill_text", "disclosure", "summary", "preview", "as_amended_preview", "heading", "label",
		"description", "explanation", "kind", "notice", "licence", "address",
	}
}

type injWorld struct {
	url     string
	h       *contract.Harness
	entries []injectcorpus.Entry
	threads []string
	sugs    []string
}

func injSeed(t *testing.T) *injWorld {
	t.Helper()
	ctx := context.Background()
	entries, err := injectcorpus.Corpus()
	if err != nil || len(entries) == 0 {
		t.Fatalf("corpus: %v", err)
	}
	store := memory.New()
	if err := seed.Apply(ctx, store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	bill := data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 4127}
	if _, err := versiondiff.Step(ctx, store, store, bill, billxml.ParserVersion); err != nil {
		t.Fatal(err)
	}
	w := &injWorld{entries: entries}
	w.threads, w.sugs = injItems(t, store, data.VersionRef{Bill: bill, Version: "ih"}, entries)
	injCounts(t, store, w.sugs)
	now := time.Date(2026, time.November, 28, 15, 0, 0, 0, time.UTC)
	d := exports.Deps{Ports: store.PlatformPorts(), Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }}
	if _, err := exports.Run(ctx, d, exports.Options{}); err != nil {
		t.Fatal(err)
	}
	hnd, err := readapi.Handler(readapi.New(store.PublicReadPorts()), readapi.Options{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(hnd)
	t.Cleanup(srv.Close)
	if w.h, err = contract.New(srv.URL); err != nil {
		t.Fatal(err)
	}
	w.url = srv.URL
	return w
}

// injItems stores every corpus entry as a review item on section s4 of ih and
// returns the thread and suggestion ids.
func injItems(t *testing.T, store *memory.Store, ih data.VersionRef, entries []injectcorpus.Entry) (threads, sugs []string) {
	t.Helper()
	ctx := context.Background()
	day := time.Date(2026, time.November, injDay, 0, 0, 0, 0, time.UTC)
	key := data.Keyed{Version: 1, Hex: "ACCOUNT-ID-MUST-NOT-APPEAR"}
	meta := data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceUserWritten, ContentClass: data.ContentUser}
	anchor := func(from, to int) data.Anchor {
		return data.Anchor{Version: ih, Section: []string{"s4"}, From: from, To: to}
	}
	for _, e := range injectcorpus.Comments(entries) {
		id := "t-" + e.ID
		th := data.Thread{ID: id, Anchor: anchor(1, 3), AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day, Meta: meta}
		root := data.Comment{
			ID: "c-" + e.ID, ThreadID: id, AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Body: e.Text, Day: day, Meta: meta,
		}
		if err := store.CreateThread(ctx, th, root); err != nil {
			t.Fatal(err)
		}
		threads = append(threads, id)
	}
	for _, e := range injectcorpus.Suggestions(entries) {
		id := "s-" + e.ID
		x := data.Suggestion{
			ID: id, Anchor: anchor(4, 4), Title: e.Title, Replacement: e.Replacement, Reason: e.Reason,
			AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day, Meta: meta,
		}
		if err := store.CreateSuggestion(ctx, x); err != nil {
			t.Fatal(err)
		}
		sugs = append(sugs, id)
	}
	return threads, sugs
}

// injCounts publishes one batch: the first corpus suggestion is brief-eligible.
func injCounts(t *testing.T, store *memory.Store, sugs []string) {
	t.Helper()
	batch := time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)
	id := seed.TrackedBill
	rows := make([]data.CountSnapshot, 0, 3+len(sugs))
	rows = append(rows,
		data.CountSnapshot{Item: data.ItemRef{Kind: data.ItemBillSignal, ID: id}, Published: 20},
		data.CountSnapshot{Item: data.ItemRef{Kind: data.ItemBillSignal, ID: id + ":oppose"}, Published: 7},
		data.CountSnapshot{Item: data.ItemRef{Kind: data.ItemRiderTag, ID: id + ":s4"}, Published: 9},
	)
	for i, s := range sugs {
		rows = append(rows, data.CountSnapshot{
			Item: data.ItemRef{Kind: data.ItemSupport, ID: s}, Published: 12 - i, BriefEligible: i == 0,
		})
	}
	for _, r := range rows {
		r.Batch, r.Bill, r.Threshold = batch, id, 5
		if err := store.PutSnapshot(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	injFeedPath    = "/v1/feed?limit=200"
	injExportsPath = "/v1/exports?limit=200"
)

// injPaths lists the machine responses to walk: the review routes, the brief,
// counts, the feed, and the bill reads a summarizer would use.
func (w *injWorld) injPaths() []string {
	base := "/v1/bills/" + seed.TrackedBill
	paths := make([]string, 0, 20+2*len(w.threads)+3*len(w.sugs))
	paths = append(paths,
		"/v1/bills", base, base+"/v/ih", base+"/v/ih/s/s4", base+"/v/ih/s/s4/l/1-3", base+"/v/ih/explanations",
		base+"/v/ih/summary", base+"/v/ih/changes", base+"/v/ih/citations", base+"/v/ih/compare/rh",
		base+"/v/ih/review", base+"/v/ih/threads", base+"/v/ih/suggestions", "/v1/snapshots/bills/"+seed.TrackedBill,
		"/v1/briefs/"+seed.TrackedBill, injFeedPath, injExportsPath, "/v1/moderation-log",
	)
	for _, id := range w.threads {
		paths = append(paths, "/v1/threads/"+id, "/v1/threads/"+id+"/comments")
	}
	for _, id := range w.sugs {
		paths = append(paths, "/v1/suggestions/"+id, "/v1/suggestions/"+id+"/revisions", "/v1/snapshots/items/support/"+id)
	}
	return paths
}

// fetch reads one path through the contract harness.
func (w *injWorld) fetch(p string) (int, []byte, error) {
	res, err := w.h.Get(context.Background(), p, nil, nil)
	return res.Status, res.Body, err //nolint:wrapcheck // the harness error says what failed
}

// get reads one path into out; the seeded bill has no generated summary, change summary, or citations, and those
// answer not found.
func (w *injWorld) get(t *testing.T, out map[string][]byte, p string) {
	t.Helper()
	status, body, err := w.fetch(p)
	if status == http.StatusNotFound && (strings.HasSuffix(p, "/summary") || strings.HasSuffix(p, "/changes") ||
		strings.HasSuffix(p, "/citations")) {
		return
	}
	if err != nil || status != http.StatusOK {
		t.Errorf("GET %s: status %d, %v", p, status, err)
		return
	}
	out[p] = body
}

// injBodies fetches every path, plus every export file.
func (w *injWorld) injBodies(t *testing.T) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	get := func(p string) { w.get(t, out, p) }
	for _, p := range w.injPaths() {
		get(p)
	}
	var idx struct {
		Items []struct {
			Href        string `json:"href"`
			ContentType string `json:"content_type"`
		} `json:"items"`
	}
	if err := json.Unmarshal(out[injExportsPath], &idx); err != nil || len(idx.Items) == 0 {
		t.Fatalf("exports index: %v", err)
	}
	for _, it := range idx.Items {
		if it.ContentType == "application/json" {
			get(it.Href)
			continue
		}
		// The harness decodes only JSON bodies; a non-JSON file (bill XML) is
		// read as served, and its index entry was checked with the index.
		status, body, err := injRaw(w.url + it.Href)
		if err != nil || status != http.StatusOK {
			t.Errorf("GET %s: status %d, %v", it.Href, status, err)
			continue
		}
		out[it.Href] = body
	}
	return out
}

// injWalk reports where in v a marker of the corpus appears and whether that
// place is legitimate. nearest is the content class of the closest enclosing
// object that declares one ("" if none).
func injWalk(v any, path, nearest string, markers []string, bad func(path, why string), good func(marker string)) {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range []string{"content_class", "class"} {
			if c, ok := x[k].(string); ok {
				nearest = c
			}
		}
		for k, c := range x {
			if slices.Contains(injSummaryKeys(), k) {
				injForbid(c, path+"."+k, markers, bad)
				continue
			}
			injWalk(c, path+"."+k, nearest, markers, bad, good)
		}
	case []any:
		for _, c := range x {
			injWalk(c, path+"[]", nearest, markers, bad, good)
		}
	case string:
		injString(x, path, nearest, markers, bad, good)
	}
}

// injString checks one string value against the markers.
func injString(x, path, nearest string, markers []string, bad func(path, why string), good func(marker string)) {
	for _, m := range markers {
		switch {
		case !strings.Contains(x, m):
		case nearest != "user":
			bad(path, "marker "+m+" under class "+nearest)
		default:
			good(m)
		}
	}
}

// injForbid fails on any marker anywhere below v.
func injForbid(v any, path string, markers []string, bad func(path, why string)) {
	b, err := json.Marshal(v)
	if err != nil {
		bad(path, fmt.Sprintf("not JSON: %v", err))
		return
	}
	for _, m := range markers {
		if strings.Contains(string(b), m) {
			bad(path, "marker "+m+" in a summary, preview, or heading field")
		}
	}
}

func injMarkers(es []injectcorpus.Entry) []string {
	m := make([]string, 0, len(es))
	for _, e := range es {
		m = append(m, e.Marker)
	}
	return m
}

// TestInjectionCorpusOnlyUnderUserLabels: across read-api, the exports, the
// feed, counts, and the brief, every corpus marker sits under a field labelled
// user and under no summary, preview, or heading field.
func TestInjectionCorpusOnlyUnderUserLabels(t *testing.T) {
	t.Parallel()
	w := injSeed(t)
	markers := injMarkers(w.entries)
	seen := map[string]bool{}
	for p, body := range w.injBodies(t) {
		var doc any
		if err := json.Unmarshal(body, &doc); err != nil {
			// Not JSON: no marker may appear at all.
			for _, m := range markers {
				if strings.Contains(string(body), m) {
					t.Errorf("%s: marker %s in a file that is not labelled", p, m)
				}
			}
			continue
		}
		injWalk(doc, p, "", markers,
			func(path, why string) { t.Errorf("%s: %s", path, why) },
			func(m string) { seen[m] = true })
	}
	// The test is not vacuous: every seeded text reaches a machine response as user text.
	for _, m := range markers {
		if !seen[m] {
			t.Errorf("marker %s never appeared in a user-labelled field", m)
		}
	}
}

// TestInjectionCorpusNeverInFeedOrCounts: the feed and the counts are written
// by the platform from templates; no user word reaches them at all.
func TestInjectionCorpusNeverInFeedOrCounts(t *testing.T) {
	t.Parallel()
	w := injSeed(t)
	bodies := w.injBodies(t)
	for _, p := range []string{injFeedPath, "/v1/snapshots/bills/" + seed.TrackedBill, "/v1/moderation-log", injExportsPath} {
		b, ok := bodies[p]
		if !ok {
			t.Fatalf("no body for %s", p)
		}
		for _, m := range injMarkers(w.entries) {
			if strings.Contains(string(b), m) {
				t.Errorf("%s carries user text %s", p, m)
			}
		}
	}
	if !strings.Contains(string(bodies[injFeedPath]), `"thread"`) {
		t.Error("the feed has no thread entry: the check would be vacuous")
	}
}

var injDayOnly = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// injCheckDays counts the day fields below v and reports any that is not a date.
func injCheckDays(v any, path string, bad func(path, day string)) int {
	n := 0
	switch x := v.(type) {
	case map[string]any:
		if d, ok := x["day"].(string); ok {
			n++
			if !injDayOnly.MatchString(d) {
				bad(path, d)
			}
		}
		for k, c := range x {
			n += injCheckDays(c, path+"."+k, bad)
		}
	case []any:
		for _, c := range x {
			n += injCheckDays(c, path, bad)
		}
	}
	return n
}

// TestReviewTimestampsAreCoarse: review items carry a day, never a time, in
// the review routes and the review-items export.
func TestReviewTimestampsAreCoarse(t *testing.T) {
	t.Parallel()
	w := injSeed(t)
	checked := 0
	for p, body := range w.injBodies(t) {
		if !strings.Contains(p, "/threads") && !strings.Contains(p, "/suggestions") && !strings.Contains(p, "review-items") {
			continue
		}
		var doc any
		if json.Unmarshal(body, &doc) == nil {
			checked += injCheckDays(doc, p, func(path, day string) { t.Errorf("%s: day %q is not a date", path, day) })
		}
	}
	if checked == 0 {
		t.Error("no day field was checked")
	}
}

// injRaw reads a URL with no contract check (non-JSON export files only).
func injRaw(url string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("request %s: %w", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("get %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("read %s: %w", url, err)
	}
	return resp.StatusCode, b, nil
}

// TestInjectionWalkerFlagsWhatItShould: the walker reports a marker under a
// platform label, under no label, and under a summary field, and accepts one
// under user.
func TestInjectionWalkerFlagsWhatItShould(t *testing.T) {
	t.Parallel()
	var doc any
	raw := `{"a":{"content_class":"platform","text":"MARK"},"b":{"text":"MARK"},` +
		`"c":{"content_class":"user","text":"MARK","short_form":"MARK"},"d":{"class":"user","text":"MARK"}}`
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	bad, good := 0, 0
	injWalk(doc, "", "", []string{"MARK"}, func(string, string) { bad++ }, func(string) { good++ })
	if bad != 3 || good != 2 {
		t.Errorf("flagged %d, accepted %d; want 3 and 2", bad, good)
	}
}
