package readapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
)

const (
	countsBill      = "us-119-hr-4127"
	countsThreshold = 5
	countsPublished = 12
	countsReviewers = 48
	countsShareBP   = 2500 // 12 of 48
)

// countsBatch() is the batch the counts tests serve.
func countsBatch() time.Time { return time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC) }

// countsServer serves a store holding one batch of a bill's counts: a
// published suggested edit that is brief-eligible, a suppressed markup
// request, and an older batch of the edit that must not be listed.
func countsServer(t *testing.T) *contract.Harness {
	t.Helper()
	store := memory.New()
	put := func(s data.CountSnapshot) {
		t.Helper()
		if err := store.PutSnapshot(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	edit := data.ItemRef{Kind: data.ItemSupport, ID: "s-1"}
	put(data.CountSnapshot{
		Item: edit, Batch: countsBatch(), Published: countsPublished, Bill: countsBill, BriefEligible: true,
		Threshold: countsThreshold, ShareBP: new(countsShareBP),
	})
	put(data.CountSnapshot{
		Item: data.ReviewersItem(countsBill), Batch: countsBatch(), Published: countsReviewers, Bill: countsBill,
		Threshold: countsThreshold,
	})
	put(data.CountSnapshot{
		Item: data.ItemRef{Kind: data.ItemMarkupRequest, ID: countsBill}, Batch: countsBatch(), Suppressed: true,
		Bill: countsBill, Threshold: countsThreshold,
	})
	put(data.CountSnapshot{
		Item: edit, Batch: countsBatch().Add(-time.Hour), Published: 1, Bill: countsBill, Threshold: countsThreshold,
	})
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

type countItem struct {
	Item struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"item"`
	Batch         time.Time `json:"batch"`
	Published     *int      `json:"published"`
	Suppressed    bool      `json:"suppressed"`
	FewerThan     *int      `json:"fewer_than"`
	BriefEligible *bool     `json:"brief_eligible"`
	ShareBP       *int      `json:"share_bp"`
}

// TestBillSnapshotListsTheLatestBatch: one batch id for every count, a
// suppressed count says only "fewer than N", and no exact total leaks.
func TestBillSnapshotListsTheLatestBatch(t *testing.T) {
	t.Parallel()
	h := countsServer(t)
	res := h.MustGet(t, "/v1/snapshots/bills/"+countsBill, nil)
	var got struct {
		Batch     time.Time   `json:"batch"`
		Threshold int         `json:"threshold"`
		Items     []countItem `json:"items"`
		Reviewers *countItem  `json:"reviewers"`
	}
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Batch.Equal(countsBatch()) || got.Threshold != countsThreshold || len(got.Items) != 3 {
		t.Fatalf("snapshot = %+v", got)
	}
	// Ordered by kind then id: bill_signal (the reviewer total), markup_request, support.
	checkReviewers(t, got.Reviewers)
	checkSuppressed(t, got.Items[1])
	checkPublished(t, got.Items[2])
	for _, it := range got.Items {
		if !it.Batch.Equal(countsBatch()) {
			t.Errorf("item %s batch = %s, want %s", it.Item.ID, it.Batch, countsBatch())
		}
	}
	if res.Header.Get("Cache-Control") == "" || res.Header.Get("ETag") == "" {
		t.Errorf("headers = %v, want cache headers", res.Header)
	}
	checkKindFilter(t, h)
}

// checkReviewers fails unless the bill's reviewer total is published, with no share.
func checkReviewers(t *testing.T, rv *countItem) {
	t.Helper()
	if rv == nil || rv.Published == nil || *rv.Published != countsReviewers || rv.ShareBP != nil {
		t.Errorf("reviewers = %+v", rv)
	}
}

// checkKindFilter fails unless ?kind= keeps only that kind.
func checkKindFilter(t *testing.T, h *contract.Harness) {
	t.Helper()
	filtered := h.MustGet(t, "/v1/snapshots/bills/"+countsBill, url.Values{"kind": {"support"}})
	if !strings.Contains(string(filtered.Body), `"support"`) || strings.Contains(string(filtered.Body), "markup_request") {
		t.Errorf("kind filter = %s", filtered.Body)
	}
}

// checkSuppressed fails unless the count says only "fewer than N".
func checkSuppressed(t *testing.T, it countItem) {
	t.Helper()
	if it.Item.Kind != "markup_request" || !it.Suppressed || it.Published != nil || it.BriefEligible != nil {
		t.Errorf("markup = %+v, want suppressed with no number", it)
	}
	if it.FewerThan == nil || *it.FewerThan != countsThreshold {
		t.Errorf("markup = %+v, want fewer_than %d", it, countsThreshold)
	}
}

// checkPublished fails unless the count is the published, brief-eligible one.
func checkPublished(t *testing.T, it countItem) {
	t.Helper()
	if it.Published == nil || *it.Published != countsPublished || it.Suppressed || it.FewerThan != nil {
		t.Errorf("edit = %+v, want published %d", it, countsPublished)
	}
	if it.BriefEligible == nil || !*it.BriefEligible {
		t.Errorf("edit = %+v, want brief-eligible", it)
	}
	if it.ShareBP == nil || *it.ShareBP != countsShareBP {
		t.Errorf("edit = %+v, want share %d bp", it, countsShareBP)
	}
}

func TestItemSnapshotIsTheLatestBatch(t *testing.T) {
	t.Parallel()
	h := countsServer(t)
	res := h.MustGet(t, "/v1/snapshots/items/support/s-1", nil)
	var got countItem
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Batch.Equal(countsBatch()) || got.Published == nil || *got.Published != countsPublished {
		t.Fatalf("item snapshot = %+v", got)
	}
}

func TestSnapshotsOfNothingAreNotFound(t *testing.T) {
	t.Parallel()
	h := countsServer(t)
	for _, path := range []string{
		"/v1/snapshots/bills/us-119-hr-9", "/v1/snapshots/items/support/nope", "/v1/snapshots/items/rider_tag/us-119-hr-9:1",
	} {
		res, err := h.Get(t.Context(), path, nil, nil)
		if err != nil || res.Status != http.StatusNotFound {
			t.Errorf("%s = %+v, %v; want 404", path, res.Status, err)
		}
	}
}
