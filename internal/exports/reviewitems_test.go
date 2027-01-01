//go:build memory

package exports_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/exports"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
)

// TestReviewItemsIndexPassesContract: with review items exported, the index
// and the file are served and pass the contract harness. The index entry is
// platform metadata; the file keeps the user header.
func TestReviewItemsIndexPassesContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, d, refs := reviewFixture(t)
	run(ctx, t, d)
	hnd, err := readapi.Handler(readapi.New(s.PublicReadPorts()), readapi.Options{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(hnd)
	t.Cleanup(srv.Close)
	h, err := contract.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.Get(ctx, "/v1/exports", url.Values{"limit": {"200"}}, nil)
	if err != nil {
		t.Fatalf("GET /v1/exports: %v", err)
	}
	checkReviewIndex(t, res.Body)
	fr, err := h.Get(ctx, "/v1/exports/"+reviewID(refs[0]), nil, nil)
	if err != nil {
		t.Fatalf("GET review-items file: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(fr.Body, &m); err != nil || m["content_class"] != "user" {
		t.Errorf("file header = %v, %v", m, err)
	}
}

const (
	keyMarker  = "AUTHOR-KEY-HEX-MUST-NOT-APPEAR"
	reviewBody = "text of a comment"
)

// reviewFixture adds, to the seeded store, one thread with a reply and three
// suggestions (one with support, one without, one removed later) on the first
// version of each of two bills, written by the same tester under two
// pseudonyms.
func reviewFixture(t *testing.T) (*memory.Store, exports.Deps, [2]data.VersionRef) {
	t.Helper()
	ctx := context.Background()
	s, d := setup(t)
	day := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)
	key := data.Keyed{Version: 1, Hex: keyMarker}
	meta := data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceUserWritten, ContentClass: data.ContentUser}
	var refs [2]data.VersionRef
	for i, id := range []string{"us-119-hr-4127", "us-119-s-88"} {
		bill, err := data.ParseBillID(id)
		if err != nil {
			t.Fatal(err)
		}
		vs, err := s.ListVersions(ctx, bill)
		if err != nil || len(vs) == 0 {
			t.Fatalf("versions of %s = %v, %v", id, vs, err)
		}
		ref := vs[0].Ref
		refs[i] = ref
		pseudo := []string{"Quiet Heron 0001", "Amber Otter 0002"}[i]
		anchor := data.Anchor{Version: ref, Section: []string{"s1"}, From: 1, To: 1}
		th := data.Thread{ID: "t" + id, Anchor: anchor, AuthorPseudonym: pseudo, AuthorKey: key, Day: day, Meta: meta}
		root := data.Comment{
			ID: "c1" + id, ThreadID: th.ID, AuthorPseudonym: pseudo, AuthorKey: key, Body: reviewBody, Day: day, Meta: meta,
		}
		if err := s.CreateThread(ctx, th, root); err != nil {
			t.Fatal(err)
		}
		reply := root
		reply.ID, reply.Body = "c2"+id, "a reply"
		if err := s.AddComment(ctx, reply); err != nil {
			t.Fatal(err)
		}
		for _, sid := range []string{"supported", "alone", "gone"} {
			x := data.Suggestion{
				ID: sid + id, Anchor: anchor, Title: "title", Replacement: "new words", Reason: "because",
				AuthorPseudonym: pseudo, AuthorKey: key, Day: day, Meta: meta, Revision: 1,
			}
			if err := s.CreateSuggestion(ctx, x); err != nil {
				t.Fatal(err)
			}
		}
	}
	return s, d, refs
}

func readFile(t *testing.T, s *memory.Store, id string) (string, map[string]any) {
	t.Helper()
	e, body, err := s.GetExport(context.Background(), id)
	if err != nil {
		t.Fatalf("export %s: %v", id, err)
	}
	if e.Licence != data.LicenceCCBY || e.Meta.ContentClass != data.ContentPlatform {
		t.Errorf("entry %s licence %q class %q", id, e.Licence, e.Meta.ContentClass)
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	return string(body), m
}

func reviewID(ref data.VersionRef) string {
	return "review-items." + ref.Bill.ID() + "." + ref.Version + ".json"
}

func run(ctx context.Context, t *testing.T, d exports.Deps) exports.Report {
	t.Helper()
	rep, err := exports.Run(ctx, d, exports.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func feedByID(ctx context.Context, t *testing.T, s *memory.Store) map[string]data.FeedEntry {
	t.Helper()
	feed, err := s.ListFeed(ctx, time.Time{}, data.Page{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]data.FeedEntry{}
	for _, e := range feed.Items {
		have[e.ID] = e
	}
	return have
}

// checkReviewFile requires the header, the item counts, and no author key.
func checkReviewFile(t *testing.T, ref data.VersionRef, body string, m map[string]any) {
	t.Helper()
	if m["licence"] != data.LicenceCCBY || m["content_class"] != "user" ||
		!strings.Contains(m["notice"].(string), "CC BY 4.0") {
		t.Errorf("header of %s = %v", ref, m)
	}
	if len(m["threads"].([]any)) != 1 || len(m["suggestions"].([]any)) != 3 {
		t.Errorf("%s: want 1 thread and 3 suggestions: %.400s", ref, body)
	}
	if strings.Contains(body, keyMarker) || !strings.Contains(body, reviewBody) {
		t.Errorf("%s: author key leaked or text missing", ref)
	}
}

func TestReviewItemsExportPerBillPseudonymsAndHeader(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, d, refs := reviewFixture(t)
	batch := time.Date(2026, time.March, 25, 0, 0, 0, 0, time.UTC)
	for _, c := range []data.CountSnapshot{
		{Item: data.ItemRef{Kind: data.ItemSupport, ID: "supportedus-119-hr-4127"}, Batch: batch, Published: 12, Threshold: 5},
		{Item: data.ItemRef{Kind: data.ItemSupport, ID: "aloneus-119-hr-4127"}, Batch: batch, Suppressed: true, Threshold: 5},
	} {
		if err := s.PutSnapshot(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	run(ctx, t, d)
	bodies := make([]string, 2)
	for i, ref := range refs {
		body, m := readFile(t, s, reviewID(ref))
		bodies[i] = body
		checkReviewFile(t, ref, body, m)
	}
	if !strings.Contains(bodies[0], "Quiet Heron 0001") || strings.Contains(bodies[0], "Amber Otter 0002") ||
		!strings.Contains(bodies[1], "Amber Otter 0002") || strings.Contains(bodies[1], "Quiet Heron 0001") {
		t.Error("pseudonyms are not per bill")
	}
	if !strings.Contains(bodies[0], `"published":12`) || !strings.Contains(bodies[0], `"suppressed":true,"fewer_than":5`) {
		t.Errorf("counts not from snapshots with fewer_than: %s", bodies[0])
	}
}

// removeItems removes one suggestion, one reply, and one thread of the bill.
func removeItems(ctx context.Context, t *testing.T, s *memory.Store, bill string) {
	t.Helper()
	if err := s.SetSuggestionState(ctx, "gone"+bill, data.ModerationRemoved); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCommentState(ctx, "c2"+bill, data.ModerationRemoved); err != nil {
		t.Fatal(err)
	}
	if err := s.SetThreadState(ctx, "t"+bill, data.ModerationRemoved); err != nil {
		t.Fatal(err)
	}
}

// checkRemoved requires the suggestion to hold its address and state and nothing else.
func checkRemoved(t *testing.T, m map[string]any, id string) {
	t.Helper()
	var removed map[string]any
	for _, x := range m["suggestions"].([]any) {
		if x.(map[string]any)["id"] == id {
			removed = x.(map[string]any)
		}
	}
	if removed["state"] != "removed" || removed["title"] != nil || removed["pseudonym"] != nil ||
		removed["replacement"] != nil || removed["address"] != "/v1/suggestions/"+id {
		t.Errorf("removed suggestion = %v", removed)
	}
}

func TestRemovalDropsTextAndEmitsFeedEvent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, d, refs := reviewFixture(t)
	run(ctx, t, d)
	bill := refs[0].Bill.ID()
	if before, _ := readFile(t, s, reviewID(refs[0])); !strings.Contains(before, "new words") {
		t.Fatal("fixture text missing before removal")
	}
	removeItems(ctx, t, s, bill)
	d.Now = func() time.Time { return time.Date(2026, time.April, 3, 9, 30, 0, 0, time.UTC) }
	run(ctx, t, d)
	after, m := readFile(t, s, reviewID(refs[0]))
	if strings.Contains(after, reviewBody) || strings.Contains(after, "a reply") {
		t.Errorf("removed thread keeps text: %s", after)
	}
	checkRemoved(t, m, "gone"+bill)
	if strings.Count(after, "new words") != 4 {
		t.Errorf("want only the two other suggestions text, each twice: %s", after)
	}
	have := feedByID(ctx, t, s)
	for _, want := range []string{"removed:gone" + bill, "removed:c2" + bill, "removed:t" + bill} {
		e, ok := have[want]
		if !ok || e.Kind != data.FeedRemoved || !e.Updated.Equal(time.Date(2026, time.April, 3, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("feed entry %s = %+v, %v", want, e, ok)
		}
	}
}

func TestEveryReviewItemHasFeedEventsWithoutUserText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, d, refs := reviewFixture(t)
	id := refs[1].Bill.ID()
	rev := data.SuggestionRevision{
		SuggestionID: "alone" + id, Revision: 2, Title: "t2", Replacement: "r2", Reason: "x",
		Day: time.Date(2026, time.March, 21, 0, 0, 0, 0, time.UTC),
	}
	if err := s.ReviseSuggestion(ctx, rev); err != nil {
		t.Fatal(err)
	}
	run(ctx, t, d)
	have := feedByID(ctx, t, s)
	for _, e := range have {
		for _, banned := range []string{reviewBody, "new words", "Heron", "Otter", keyMarker} {
			if strings.Contains(e.Title+e.Address+e.ID, banned) {
				t.Errorf("entry %+v carries %q", e, banned)
			}
		}
	}
	for _, want := range []string{
		"thread:t" + id, "comment:c2" + id, "suggestion:alone" + id, "suggestion:supported" + id, "revision:alone" + id + ":r2",
	} {
		if _, ok := have[want]; !ok {
			t.Errorf("feed lacks %s", want)
		}
	}
	if e := have["comment:c2"+id]; e.Kind != data.FeedComment || e.Address != "/v1/threads/t"+id {
		t.Errorf("reply entry = %+v", e)
	}
	if rep := run(ctx, t, d); rep.FeedNew != 0 {
		t.Errorf("rerun added %d entries", rep.FeedNew)
	}
}

// checkReviewIndex requires the two review-items entries, labelled platform.
func checkReviewIndex(t *testing.T, body []byte) {
	t.Helper()
	var idx struct {
		Items []struct {
			ID           string `json:"id"`
			ContentClass string `json:"content_class"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &idx); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, it := range idx.Items {
		if strings.HasPrefix(it.ID, "review-items.") {
			found++
			if it.ContentClass != "platform" {
				t.Errorf("index entry %s class %q", it.ID, it.ContentClass)
			}
		}
	}
	if found != 2 {
		t.Errorf("want 2 review-items entries in the index, got %d", found)
	}
}
