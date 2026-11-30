package readapi_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
)

const (
	briefThreshold = 5
	briefWords     = "UNIQUE-USER-REPLACEMENT-WORDS"
	briefAccount   = "ACCOUNT-ID-MUST-NOT-APPEAR"
)

func briefBatch() time.Time { return time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC) }

// briefServer serves the seeded bill with one batch of counts: a bill signal
// pair, a published and a suppressed rider tag, a brief-eligible suggested
// edit, a competing one that is not eligible, a suppressed one, and an older
// batch that must not show. Section s4 has two threads; the one with a reply
// is the top concern.
func briefServer(t *testing.T, withBatch bool) *contract.Harness {
	t.Helper()
	ctx := context.Background()
	store := memory.New()
	if err := seed.Apply(ctx, store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	bill := data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 4127}
	ih := data.VersionRef{Bill: bill, Version: "ih"}
	day := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	meta := data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceUserWritten, ContentClass: data.ContentUser}
	key := data.Keyed{Version: 1, Hex: briefAccount}
	anchor := func(from, to int) data.Anchor {
		return data.Anchor{Version: ih, Section: []string{"s4"}, From: from, To: to}
	}
	comment := func(id, thread, body string) data.Comment {
		return data.Comment{
			ID: id, ThreadID: thread, AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Body: body, Day: day, Meta: meta,
		}
	}
	for id, body := range map[string]string{"t-quiet": "one comment", "t-busy": "the busiest concern"} {
		th := data.Thread{ID: id, Anchor: anchor(1, 3), AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day, Meta: meta}
		if err := store.CreateThread(ctx, th, comment("c-"+id, id, body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.AddComment(ctx, comment("c-reply", "t-busy", "a reply")); err != nil {
		t.Fatal(err)
	}
	for id, a := range map[string]data.Anchor{"s-top": anchor(3, 3), "s-rival": anchor(2, 4), "s-few": anchor(6, 6)} {
		x := data.Suggestion{
			ID: id, Anchor: a, Title: "title", Replacement: briefWords, Reason: "because",
			AuthorPseudonym: "Quiet Heron 0001", AuthorKey: key, Day: day, Meta: meta,
		}
		if err := store.CreateSuggestion(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if withBatch {
		putBriefCounts(t, store)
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

func putBriefCounts(t *testing.T, store *memory.Store) {
	t.Helper()
	id := seed.TrackedBill
	rows := []data.CountSnapshot{
		{Item: data.ReviewersItem(id), Published: 40},
		{Item: data.ItemRef{Kind: data.ItemBillSignal, ID: id}, Published: 20, ShareBP: new(5000)},
		{Item: data.ItemRef{Kind: data.ItemBillSignal, ID: id + ":oppose"}, Published: 7, ShareBP: new(1750)},
		{Item: data.ReasonItem(id, data.ReasonTooComplex), Published: 6, ShareBP: new(8571)},
		{Item: data.ReasonItem(id, data.ReasonUnrelatedRiders), Suppressed: true},
		{Item: data.ItemRef{Kind: data.ItemRiderTag, ID: id + ":s4"}, Published: 9, ShareBP: new(5000)},
		{Item: data.ItemRef{Kind: data.ItemRiderTag, ID: id + ":s5"}, Suppressed: true},
		{Item: data.ItemRef{Kind: data.ItemSupport, ID: "s-top"}, Published: 12, BriefEligible: true},
		{Item: data.ItemRef{Kind: data.ItemSupport, ID: "s-rival"}, Published: 8},
		{Item: data.ItemRef{Kind: data.ItemSupport, ID: "s-few"}, Suppressed: true},
	}
	for _, r := range rows {
		r.Batch, r.Bill, r.Threshold = briefBatch(), id, briefThreshold
		if err := store.PutSnapshot(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	old := data.CountSnapshot{
		Item: data.ItemRef{Kind: data.ItemSupport, ID: "s-few"}, Batch: briefBatch().Add(-time.Hour), Published: 99,
		BriefEligible: true, Bill: id, Threshold: briefThreshold,
	}
	if err := store.PutSnapshot(context.Background(), old); err != nil {
		t.Fatal(err)
	}
}

type briefCount struct {
	Published  *int `json:"published"`
	Suppressed bool `json:"suppressed"`
	FewerThan  *int `json:"fewer_than"`
	ShareBP    *int `json:"share_bp"`
}

type briefText struct {
	Class string `json:"content_class"`
	Text  string `json:"text"`
}

type briefDoc struct {
	Batch      time.Time  `json:"batch"`
	Threshold  int        `json:"threshold"`
	Reviewers  briefCount `json:"reviewers"`
	BillSignal struct {
		Support briefCount `json:"support"`
		Oppose  briefCount `json:"oppose"`
	} `json:"bill_signal"`
	Reasons []struct {
		Reason string     `json:"reason"`
		Count  briefCount `json:"count"`
	} `json:"oppose_reasons"`
	Riders []struct {
		SectionID string     `json:"section_id"`
		Tags      briefCount `json:"tags"`
	} `json:"rider_sections"`
	Suggestions []struct {
		ID          string     `json:"suggestion_id"`
		ShortForm   briefText  `json:"short_form"`
		BillText    briefText  `json:"bill_text"`
		Replacement briefText  `json:"replacement"`
		TopConcern  briefText  `json:"top_concern"`
		Support     briefCount `json:"support"`
		Competing   []struct {
			ID      string     `json:"suggestion_id"`
			Support briefCount `json:"support"`
		} `json:"competing"`
	} `json:"suggestions"`
	Disclosure briefText `json:"disclosure"`
}

func getBrief(t *testing.T, h *contract.Harness) (briefDoc, []byte) {
	t.Helper()
	res := h.MustGet(t, "/v1/briefs/"+seed.TrackedBill, nil)
	var b briefDoc
	if err := json.Unmarshal(res.Body, &b); err != nil {
		t.Fatal(err)
	}
	return b, res.Body
}

// TestBriefIsTheLatestBatch: the brief lists only the brief-eligible edit, its
// counts and the bill totals are the latest batch's rows, a suppressed count
// says only "fewer than N", and the response matches the contract.
func TestBriefIsTheLatestBatch(t *testing.T) {
	t.Parallel()
	b, _ := getBrief(t, briefServer(t, true))
	if !b.Batch.Equal(briefBatch()) || b.Threshold != briefThreshold {
		t.Errorf("batch %v threshold %d", b.Batch, b.Threshold)
	}
	checkBriefTotals(t, b)
	if len(b.Suggestions) != 1 || b.Suggestions[0].ID != "s-top" {
		t.Fatalf("suggestions = %+v", b.Suggestions)
	}
	checkTopBriefSuggestion(t, b)
	if b.Disclosure.Class != "platform" || !strings.Contains(b.Disclosure.Text, "tracked bills") {
		t.Errorf("disclosure = %+v", b.Disclosure)
	}
}

// checkBriefRiders checks that the published rider section comes first and
// the suppressed one is listed last, as fewer than N, with no number.
func checkBriefRiders(t *testing.T, b briefDoc) {
	t.Helper()
	if len(b.Riders) != 2 || b.Riders[0].SectionID != "s4" || b.Riders[1].SectionID != "s5" {
		t.Fatalf("riders = %+v", b.Riders)
	}
	wantCount(t, "rider s4", b.Riders[0].Tags, 9, new(5000))
	wantSuppressed(t, "rider s5", b.Riders[1].Tags)
	checkBriefReasons(t, b)
}

// checkBriefReasons checks that each of the three reasons is listed in order: one published with its share of the
// opposers, one suppressed, and one nobody cited, which reads as fewer than N too.
func checkBriefReasons(t *testing.T, b briefDoc) {
	t.Helper()
	if len(b.Reasons) != 3 || b.Reasons[0].Reason != "too-complex" || b.Reasons[1].Reason != "unrelated-riders" ||
		b.Reasons[2].Reason != "disagree-with-policy" {
		t.Fatalf("reasons = %+v", b.Reasons)
	}
	wantCount(t, "too-complex", b.Reasons[0].Count, 6, new(8571))
	for _, r := range b.Reasons[1:] {
		wantSuppressed(t, "reason "+r.Reason, r.Count)
	}
}

// wantSuppressed fails unless the count reads as fewer than N, with no number and no share.
func wantSuppressed(t *testing.T, name string, c briefCount) {
	t.Helper()
	if !c.Suppressed || c.Published != nil || c.ShareBP != nil || c.FewerThan == nil || *c.FewerThan != briefThreshold {
		t.Errorf("%s = %+v, want fewer than N with no number or share", name, c)
	}
}

// wantCount fails unless the count is published as n with the share (nil for none).
func wantCount(t *testing.T, name string, c briefCount, n int, share *int) {
	t.Helper()
	if c.Published == nil || *c.Published != n || (share == nil) != (c.ShareBP == nil) ||
		(share != nil && *share != *c.ShareBP) {
		t.Errorf("%s = %+v, want %d with share %v", name, c, n, share)
	}
}

func checkBriefTotals(t *testing.T, b briefDoc) {
	t.Helper()
	wantCount(t, "reviewers", b.Reviewers, 40, nil)
	wantCount(t, "support", b.BillSignal.Support, 20, new(5000))
	wantCount(t, "oppose", b.BillSignal.Oppose, 7, new(1750))
	checkBriefRiders(t, b)
}

func checkTopBriefSuggestion(t *testing.T, b briefDoc) {
	t.Helper()
	x := b.Suggestions[0]
	if *x.Support.Published != 12 || x.BillText.Class != "official" || x.BillText.Text == "" {
		t.Errorf("suggestion = %+v", x)
	}
	if len(x.Competing) != 1 || x.Competing[0].ID != "s-rival" || *x.Competing[0].Support.Published != 8 {
		t.Errorf("competing = %+v", x.Competing)
	}
	if x.TopConcern.Class != "user" || x.TopConcern.Text != "the busiest concern" {
		t.Errorf("top concern = %+v", x.TopConcern)
	}
}

// TestBriefSummaryFieldsCarryNoUserText: user words appear only in fields
// labelled user, never in short_form, bill_text, or the disclosure; and no
// account key leaks.
func TestBriefSummaryFieldsCarryNoUserText(t *testing.T) {
	t.Parallel()
	b, body := getBrief(t, briefServer(t, true))
	x := b.Suggestions[0]
	if x.Replacement.Class != "user" || x.Replacement.Text != briefWords {
		t.Errorf("replacement = %+v", x.Replacement)
	}
	for name, text := range map[string]string{
		"short_form": x.ShortForm.Text, "bill_text": x.BillText.Text, "disclosure": b.Disclosure.Text,
	} {
		if strings.Contains(text, briefWords) || strings.Contains(text, "busiest") {
			t.Errorf("%s carries user text: %q", name, text)
		}
	}
	if strings.Contains(string(body), briefAccount) || strings.Contains(string(body), "author_key") {
		t.Error("the brief carries an author key")
	}
}

// TestBriefWithoutABatchIsNotFound: no published counts, no brief.
func TestBriefWithoutABatchIsNotFound(t *testing.T) {
	t.Parallel()
	h := briefServer(t, false)
	if res, _ := h.Get(t.Context(), "/v1/briefs/"+seed.TrackedBill, nil, nil); res.Status != 404 {
		t.Errorf("status = %d, want 404", res.Status)
	}
}
