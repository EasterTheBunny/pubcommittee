package telemetry

import (
	"context"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// The review and snapshot read wrappers keep a nil port nil: an adapter that
// stores none leaves the port unset and readers answer not found.

func wrapReviewReader(t timer, n data.ReviewReader) data.ReviewReader {
	if n == nil {
		return nil
	}
	return timedReviewReader{t, n}
}

func wrapSnapshots(t timer, n data.Snapshots) data.Snapshots {
	if n == nil {
		return nil
	}
	return timedSnapshots{t, n}
}

type timedReviewReader struct {
	t timer
	n data.ReviewReader
}

func (w timedReviewReader) GetThread(ctx context.Context, id string) (r data.Thread, err error) {
	defer w.t.start(ctx, "ReviewReader", "GetThread", &err)()
	r, err = w.n.GetThread(ctx, id)
	return r, failed("review get thread", err)
}

func (w timedReviewReader) GetComment(ctx context.Context, id string) (r data.Comment, err error) {
	defer w.t.start(ctx, "ReviewReader", "GetComment", &err)()
	r, err = w.n.GetComment(ctx, id)
	return r, failed("review get comment", err)
}

func (w timedReviewReader) ListThreads(
	ctx context.Context, v data.VersionRef, p data.Page,
) (r data.Paged[data.Thread], err error) {
	defer w.t.start(ctx, "ReviewReader", "ListThreads", &err)()
	r, err = w.n.ListThreads(ctx, v, p)
	return r, failed("review list threads", err)
}

func (w timedReviewReader) ListComments(
	ctx context.Context, threadID string, p data.Page,
) (r data.Paged[data.Comment], err error) {
	defer w.t.start(ctx, "ReviewReader", "ListComments", &err)()
	r, err = w.n.ListComments(ctx, threadID, p)
	return r, failed("review list comments", err)
}

func (w timedReviewReader) GetSuggestion(ctx context.Context, id string) (r data.Suggestion, err error) {
	defer w.t.start(ctx, "ReviewReader", "GetSuggestion", &err)()
	r, err = w.n.GetSuggestion(ctx, id)
	return r, failed("review get suggestion", err)
}

func (w timedReviewReader) ListSuggestions(
	ctx context.Context, v data.VersionRef, p data.Page,
) (r data.Paged[data.Suggestion], err error) {
	defer w.t.start(ctx, "ReviewReader", "ListSuggestions", &err)()
	r, err = w.n.ListSuggestions(ctx, v, p)
	return r, failed("review list suggestions", err)
}

func (w timedReviewReader) ListRevisions(
	ctx context.Context, suggestionID string,
) (r []data.SuggestionRevision, err error) {
	defer w.t.start(ctx, "ReviewReader", "ListRevisions", &err)()
	r, err = w.n.ListRevisions(ctx, suggestionID)
	return r, failed("review list revisions", err)
}

type timedSnapshots struct {
	t timer
	n data.Snapshots
}

func (w timedSnapshots) LatestSnapshot(ctx context.Context, item data.ItemRef) (r data.CountSnapshot, err error) {
	defer w.t.start(ctx, "Snapshots", "LatestSnapshot", &err)()
	r, err = w.n.LatestSnapshot(ctx, item)
	return r, failed("snapshots latest", err)
}

func (w timedSnapshots) ListSnapshots(
	ctx context.Context, item data.ItemRef, p data.Page,
) (r data.Paged[data.CountSnapshot], err error) {
	defer w.t.start(ctx, "Snapshots", "ListSnapshots", &err)()
	r, err = w.n.ListSnapshots(ctx, item, p)
	return r, failed("snapshots list", err)
}

func (w timedSnapshots) ListBillSnapshots(
	ctx context.Context, bill string, kind data.ItemKind, p data.Page,
) (r data.Paged[data.CountSnapshot], err error) {
	defer w.t.start(ctx, "Snapshots", "ListBillSnapshots", &err)()
	r, err = w.n.ListBillSnapshots(ctx, bill, kind, p)
	return r, failed("snapshots list bill", err)
}
