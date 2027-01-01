package readapi

import (
	"errors"
	"fmt"
	"net/http"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// detailNoCounts is the generic detail when the adapter stores no snapshots.
const detailNoCounts = "published counts are not available"

// countItem is the public form of one snapshot. A suppressed count carries
// only `fewer_than`; no route returns anything else of an exact total.
func countItem(s data.CountSnapshot) apiv1.CountItem {
	out := apiv1.CountItem{
		Item:       apiv1.ItemRef{Kind: apiv1.ItemKind(s.Item.Kind), Id: s.Item.ID},
		Batch:      s.Batch.UTC(),
		Suppressed: s.Suppressed,
	}
	if s.Suppressed {
		if s.Threshold > 0 {
			n := s.Threshold
			out.FewerThan = &n
		}
		return out
	}
	n := s.Published
	out.Published = &n
	out.ShareBp = s.ShareBP
	if s.BriefEligible {
		yes := true
		out.BriefEligible = &yes
	}
	return out
}

// countValueOf is the value part of a snapshot's public form.
func countValueOf(s data.CountSnapshot) apiv1.CountValue {
	ci := countItem(s)
	return apiv1.CountValue{
		Published: ci.Published, Suppressed: ci.Suppressed, FewerThan: ci.FewerThan,
		BriefEligible: ci.BriefEligible, ShareBp: ci.ShareBp,
	}
}

// reviewersOf returns the reviewer total of a bill among its snapshots, or nil.
func reviewersOf(snaps []data.CountSnapshot, bill string) *apiv1.CountValue {
	want := data.ReviewersItem(bill)
	for _, s := range snaps {
		if s.Item == want {
			cv := countValueOf(s)
			return &cv
		}
	}
	return nil
}

// GetBillSnapshot serves the published counts of a bill's items from its
// latest batch, ordered by item kind then id. A bill with no batch yet is 404.
func (s *Server) GetBillSnapshot(
	w http.ResponseWriter, r *http.Request, bill apiv1.BillPath, p apiv1.GetBillSnapshotParams,
) {
	if s.ports.Snapshots == nil {
		notFound(w, detailNoCounts)
		return
	}
	if _, err := parseBillID(bill); err != nil {
		fail(w, r, err)
		return
	}
	pg, ok := billSnapshotPage(w, p)
	if !ok {
		return
	}
	id := bill
	page, err := s.ports.Snapshots.ListBillSnapshots(r.Context(), id, pg.kind, pg.page)
	if err != nil {
		fail(w, r, fmt.Errorf("list bill snapshots: %w", err))
		return
	}
	if len(page.Items) == 0 && pg.page.Cursor == "" {
		notFound(w, "no counts are published for this bill yet")
		return
	}
	out := apiv1.BillSnapshot{
		Version: 1, Provenance: apiv1.ProvenanceAuto, ContentClass: apiv1.TrustedContentClassPlatform,
		Bill: id, Items: make([]apiv1.CountItem, 0, len(page.Items)),
	}
	for _, snap := range page.Items {
		out.Items = append(out.Items, countItem(snap))
	}
	out.Reviewers = reviewersOf(page.Items, id)
	if len(page.Items) > 0 {
		// Every count of one batch has the same batch id and threshold.
		out.Batch, out.AsOf, out.Threshold = page.Items[0].Batch.UTC(), page.Items[0].Batch.UTC(), page.Items[0].Threshold
	}
	if page.Next != "" {
		out.Next = &page.Next
	}
	sendJSON(w, r, cacheBatch, out)
}

// GetItemSnapshot serves the latest published count of one item.
func (s *Server) GetItemSnapshot(w http.ResponseWriter, r *http.Request, kind apiv1.ItemKindPath, id apiv1.ItemIdPath) {
	if s.ports.Snapshots == nil {
		notFound(w, detailNoCounts)
		return
	}
	item := data.ItemRef{Kind: data.ItemKind(kind), ID: id}
	if err := item.Validate(); err != nil {
		notFound(w, "no such item")
		return
	}
	snap, err := s.ports.Snapshots.LatestSnapshot(r.Context(), item)
	if errors.Is(err, data.ErrNotFound) {
		notFound(w, "no count is published for this item yet")
		return
	}
	if err != nil {
		fail(w, r, fmt.Errorf("latest snapshot: %w", err))
		return
	}
	ci := countItem(snap)
	sendJSON(w, r, cacheBatch, apiv1.ItemSnapshot{
		Version: 1, AsOf: snap.Batch.UTC(), Provenance: apiv1.ProvenanceAuto,
		ContentClass: apiv1.TrustedContentClassPlatform,
		Item:         ci.Item, Batch: ci.Batch, Published: ci.Published, Suppressed: ci.Suppressed,
		FewerThan: ci.FewerThan, BriefEligible: ci.BriefEligible, ShareBp: ci.ShareBp,
	})
}

// billSnapshotQuery is the checked query of a bill's counts.
type billSnapshotQuery struct {
	kind data.ItemKind
	page data.Page
}

// billSnapshotPage checks the kind, cursor, and limit; it answers 400 and
// reports false when one is bad.
func billSnapshotPage(w http.ResponseWriter, p apiv1.GetBillSnapshotParams) (billSnapshotQuery, bool) {
	var q billSnapshotQuery
	limit, err := limitOf(p.Limit)
	if err != nil {
		invalid(w, "limit out of range")
		return q, false
	}
	q.page.Limit = limit
	if p.Kind != nil {
		if !p.Kind.Valid() {
			invalid(w, "unknown item kind")
			return q, false
		}
		q.kind = data.ItemKind(*p.Kind)
	}
	if p.Cursor != nil {
		q.page.Cursor = *p.Cursor
	}
	return q, true
}
