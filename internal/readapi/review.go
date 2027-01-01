package readapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/billxml"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/review"
	"github.com/easterthebunny/pubcommittee/internal/versiondiff"
)

// logKindSteward is the kind of the public log entry of a steward action (M2-25).
const logKindSteward = "steward"

// logScanPage is the page size of a read through the log for steward history.
const logScanPage = 100

// detailNoReview is the generic detail when the adapter stores no review items.
const detailNoReview = "review items are not available"

// reviewPageSize is the page size used to read every item of one version
// from the port; the route's own page is cut from the filtered list.
const reviewPageSize = 200

// reviewReady answers 404 and reports false when no review port is wired.
func (s *Server) reviewReady(w http.ResponseWriter) bool {
	if s.ports.Reviews == nil {
		notFound(w, detailNoReview)
		return false
	}
	return true
}

// GetReviewIndex serves the review state of one version and links to its items.
func (s *Server) GetReviewIndex(w http.ResponseWriter, r *http.Request, bill apiv1.BillPath, n apiv1.VersionPath) {
	res, err := s.resolve(r.Context(), bill, n, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	state := apiv1.ReviewIndexReviewStateOpen
	if b, err := s.ports.PublicDocs.GetBill(r.Context(), res.ref); err == nil && b.ReviewState == data.ReviewClosed {
		state = apiv1.ReviewIndexReviewStateClosed
	}
	base := versionPath(res.id, res.code)
	out := apiv1.ReviewIndex{
		Version: 1, AsOf: time.Now().UTC(), Provenance: apiv1.ProvenanceSource,
		ContentClass: apiv1.TrustedContentClassPlatform,
		Bill:         res.id, Code: res.code, ReviewState: state,
		Links: []apiv1.ResourceLink{
			{Rel: "threads", Href: base + "/threads", Title: "Line comments"},
			{Rel: "suggestions", Href: base + "/suggestions", Title: "Suggested edits"},
			{Rel: "counts", Href: "/v1/snapshots/bills/" + res.id, Title: "Published counts"},
		},
	}
	sendJSONAt(w, r, res.class(), res.location(base+"/review"), out)
}

// collectAll reads every page of a port list.
func collectAll[T any](fetch func(data.Page) (data.Paged[T], error)) ([]T, error) {
	var all []T
	for cur := ""; ; {
		pg, err := fetch(data.Page{Cursor: cur, Limit: reviewPageSize})
		if err != nil {
			return nil, err
		}
		all = append(all, pg.Items...)
		if pg.Next == "" {
			return all, nil
		}
		cur = pg.Next
	}
}

// mapAll maps every item, stopping at the first error.
func mapAll[T, U any](items []T, f func(T) (U, error)) ([]U, error) {
	out := make([]U, 0, len(items))
	for _, it := range items {
		v, err := f(it)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// ListThreads serves the threads of one version, optionally narrowed to a
// section or a line, ordered by id.
func (s *Server) ListThreads(
	w http.ResponseWriter, r *http.Request, bill apiv1.BillPath, n apiv1.VersionPath, p apiv1.ListThreadsParams,
) {
	if !s.reviewReady(w) {
		return
	}
	ctx := r.Context()
	res, err := s.resolve(ctx, bill, n, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	ver := data.VersionRef{Bill: res.ref, Version: res.code}
	all, err := collectAll(func(pg data.Page) (data.Paged[data.Thread], error) {
		return s.ports.Reviews.ListThreads(ctx, ver, pg)
	})
	if err != nil {
		fail(w, r, fmt.Errorf("list threads: %w", err))
		return
	}
	// The comment thread of a suggested edit is not a line comment: it shows on the suggestion and thread pages only.
	keep := slices.DeleteFunc(all, func(t data.Thread) bool {
		return t.SuggestionID != "" || !anchorCovers(t.Anchor, p.Section, p.Line)
	})
	page, next, err := slicePage(keep, p.Cursor, p.Limit)
	if err != nil {
		invalid(w, detailInvalidCur)
		return
	}
	items, err := mapAll(page, func(t data.Thread) (apiv1.Thread, error) { return s.toThread(ctx, t) })
	if err != nil {
		fail(w, r, err)
		return
	}
	sendJSONAt(w, r, cacheShort, res.location(versionPath(res.id, res.code)+"/threads"),
		apiv1.ThreadPage{Items: items, Next: next})
}

// ListSuggestions serves the suggested edits of one version, optionally
// narrowed by section, line, or steward status, ordered by id.
func (s *Server) ListSuggestions(
	w http.ResponseWriter, r *http.Request, bill apiv1.BillPath, n apiv1.VersionPath, p apiv1.ListSuggestionsParams,
) {
	if !s.reviewReady(w) {
		return
	}
	ctx := r.Context()
	res, err := s.resolve(ctx, bill, n, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	ver := data.VersionRef{Bill: res.ref, Version: res.code}
	all, err := collectAll(func(pg data.Page) (data.Paged[data.Suggestion], error) {
		return s.ports.Reviews.ListSuggestions(ctx, ver, pg)
	})
	if err != nil {
		fail(w, r, fmt.Errorf("list suggestions: %w", err))
		return
	}
	keep := slices.DeleteFunc(all, func(x data.Suggestion) bool {
		return !anchorCovers(x.Anchor, p.Section, p.Line) || (p.Status != nil && string(*p.Status) != string(x.Status))
	})
	page, next, err := slicePage(keep, p.Cursor, p.Limit)
	if err != nil {
		invalid(w, detailInvalidCur)
		return
	}
	hist, err := s.stewardHistory(ctx, page)
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := mapAll(page, func(x data.Suggestion) (apiv1.Suggestion, error) {
		out, err := s.toSuggestion(ctx, x)
		if h := hist[x.ID]; len(h) > 0 {
			out.StewardActions = &h
		}
		return out, err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	sendJSONAt(w, r, cacheShort, res.location(versionPath(res.id, res.code)+"/suggestions"),
		apiv1.SuggestionPage{Items: items, Next: next})
}

// GetThread serves one thread with its root comment.
func (s *Server) GetThread(w http.ResponseWriter, r *http.Request, id apiv1.IdPath) {
	if !s.reviewReady(w) {
		return
	}
	t, err := s.ports.Reviews.GetThread(r.Context(), id)
	if err != nil {
		fail(w, r, fmt.Errorf("get thread: %w", err))
		return
	}
	out, err := s.toThread(r.Context(), t)
	if err != nil {
		fail(w, r, err)
		return
	}
	sendJSON(w, r, cacheShort, out)
}

// ListComments serves the comments of one thread, oldest first.
func (s *Server) ListComments(w http.ResponseWriter, r *http.Request, id apiv1.IdPath, p apiv1.ListCommentsParams) {
	if !s.reviewReady(w) {
		return
	}
	all, err := collectAll(func(pg data.Page) (data.Paged[data.Comment], error) {
		return s.ports.Reviews.ListComments(r.Context(), id, pg)
	})
	if err != nil {
		fail(w, r, fmt.Errorf("list comments: %w", err))
		return
	}
	page, next, err := slicePage(all, p.Cursor, p.Limit)
	if err != nil {
		invalid(w, detailInvalidCur)
		return
	}
	items := make([]apiv1.Comment, 0, len(page))
	for _, c := range page {
		items = append(items, review.Comment(c, time.Now()))
	}
	sendJSON(w, r, cacheShort, apiv1.CommentPage{Items: items, Next: next})
}

// GetSuggestion serves one suggested edit at its latest revision.
func (s *Server) GetSuggestion(w http.ResponseWriter, r *http.Request, id apiv1.IdPath) {
	if !s.reviewReady(w) {
		return
	}
	x, err := s.ports.Reviews.GetSuggestion(r.Context(), id)
	if err != nil {
		fail(w, r, fmt.Errorf("get suggestion: %w", err))
		return
	}
	out, err := s.toSuggestion(r.Context(), x)
	if err != nil {
		fail(w, r, err)
		return
	}
	hist, err := s.stewardHistory(r.Context(), []data.Suggestion{x})
	if err != nil {
		fail(w, r, err)
		return
	}
	if h := hist[x.ID]; len(h) > 0 {
		out.StewardActions = &h
	}
	sendJSON(w, r, cacheShort, out)
}

// stewardHistory finds the public log entries of the steward actions on the suggestions, by suggestion id, oldest
// first (M2-25). It reads the log only when one of them has had a steward action, and stops once every action
// is found. A removed or withdrawn suggestion has no history: its page shows no text.
func (s *Server) stewardHistory(
	ctx context.Context, xs []data.Suggestion,
) (map[string][]apiv1.StewardHistoryEntry, error) {
	want, need := stewardSubjects(xs)
	out := map[string][]apiv1.StewardHistoryEntry{}
	if len(want) == 0 || s.ports.PublicDocs == nil {
		return out, nil
	}
	found := 0
	for page := (data.Page{Limit: logScanPage}); found < need; {
		got, err := s.ports.PublicDocs.ListLog(ctx, page)
		if err != nil {
			return nil, fmt.Errorf("list log: %w", err)
		}
		for _, e := range got.Items {
			if e.Kind == logKindSteward && want[e.Subject] {
				id := strings.TrimPrefix(e.Subject, "suggestion/")
				out[id] = append(out[id], review.StewardHistoryEntry(e))
				found += stewardCount(e)
			}
		}
		if got.Next == "" {
			break
		}
		page.Cursor = got.Next
	}
	for _, h := range out {
		slices.Reverse(h)
	}
	return out, nil
}

// stewardCount is 1 for a steward's own entry and 0 for the author's decision (no role id): a decision follows
// the offer it decides, so only the steward's entries tell the scan it has gone back far enough (M2-26).
func stewardCount(e data.LogEntry) int {
	if e.ActorRole == "" {
		return 0
	}
	return 1
}

// stewardSubjects names the log subjects of the visible suggestions that had a steward action, and how many
// actions they had in all.
func stewardSubjects(xs []data.Suggestion) (map[string]bool, int) {
	want, need := map[string]bool{}, 0
	for _, x := range xs {
		if len(x.StewardActions) > 0 && (x.State == "" || x.State == data.ModerationVisible) {
			want["suggestion/"+x.ID] = true
			need += len(x.StewardActions)
		}
	}
	return want, need
}

// ListSuggestionRevisions serves every revision of a suggested edit, oldest
// first. A removed or withdrawn suggestion keeps its revision numbers and
// days but no text.
func (s *Server) ListSuggestionRevisions(w http.ResponseWriter, r *http.Request, id apiv1.IdPath) {
	if !s.reviewReady(w) {
		return
	}
	x, err := s.ports.Reviews.GetSuggestion(r.Context(), id)
	if err != nil {
		fail(w, r, fmt.Errorf("get suggestion: %w", err))
		return
	}
	revs, err := s.ports.Reviews.ListRevisions(r.Context(), id)
	if err != nil {
		fail(w, r, fmt.Errorf("list revisions: %w", err))
		return
	}
	shown := review.State(x.State) == apiv1.ItemStateVisible
	items := make([]apiv1.SuggestionRevision, 0, len(revs))
	for _, v := range revs {
		items = append(items, review.Revision(v, shown, time.Now()))
	}
	sendJSON(w, r, cacheShort, apiv1.RevisionPage{Items: items})
}

// toThread maps a stored thread, its root comment, and its stale state.
func (s *Server) toThread(ctx context.Context, t data.Thread) (apiv1.Thread, error) {
	comments, err := collectAll(func(pg data.Page) (data.Paged[data.Comment], error) {
		return s.ports.Reviews.ListComments(ctx, t.ID, pg)
	})
	if err != nil {
		return apiv1.Thread{}, fmt.Errorf("thread comments: %w", err)
	}
	if len(comments) == 0 {
		return apiv1.Thread{}, fmt.Errorf("thread %q has no root comment: %w", t.ID, data.ErrUnavailable)
	}
	stale, err := s.anchorStale(ctx, t.Anchor)
	if err != nil {
		return apiv1.Thread{}, err
	}
	return review.Thread(t, comments[0], len(comments)-1, stale, time.Now()), nil
}

// toSuggestion maps a stored suggestion. Stale is the stored mark or what the
// stored comparison with the latest version says.
func (s *Server) toSuggestion(ctx context.Context, x data.Suggestion) (apiv1.Suggestion, error) {
	stale, err := s.anchorStale(ctx, x.Anchor)
	if err != nil {
		return apiv1.Suggestion{}, err
	}
	return review.Suggestion(x, stale, time.Now()), nil
}

// anchorStale reports whether the anchored lines changed or were removed in
// the latest version, from the stored comparison. A bill whose versions
// cannot be listed is not stale: nothing is known.
func (s *Server) anchorStale(ctx context.Context, a data.Anchor) (bool, error) {
	if s.ports.Comparisons == nil {
		return false, nil
	}
	vs, err := s.ports.BillText.ListVersions(ctx, a.Version.Bill)
	if err != nil || len(vs) == 0 {
		return false, nil //nolint:nilerr // no version list: nothing is known to have changed
	}
	stale, err := review.Stale(
		ctx, s.ports.Comparisons, a, vs[len(vs)-1].Ref.Version, versiondiff.Method(billxml.ParserVersion),
	)
	if err != nil {
		return false, fmt.Errorf("stale: %w", err)
	}
	return stale, nil
}

// anchorCovers reports whether the anchor is in section (when given) and
// covers line (when given).
func anchorCovers(a data.Anchor, section *string, line *int) bool {
	if section != nil {
		want, err := parseSection(*section)
		if err != nil || !slices.Equal(want, a.Section) {
			return false
		}
	}
	return line == nil || (*line >= a.From && *line <= a.To)
}
