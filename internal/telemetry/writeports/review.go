package writeports

import (
	"context"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// WrapReviewPorts wraps the review-item, flag, and snapshot-write ports so
// each operation records pubcommittee.data.operation.duration with the adapter
// name. A nil port stays nil: an adapter that stores none leaves the port unset.
func WrapReviewPorts(
	ins *telemetry.Instruments, adapter string,
	items write.ReviewItems, flags write.Flags, store write.SnapshotStore,
) (write.ReviewItems, write.Flags, write.SnapshotStore) {
	tm := timer{ins: ins, adapter: adapter}
	return wrapReviewItems(tm, items), wrapFlags(tm, flags), wrapSnapshotStore(tm, store)
}

func wrapReviewItems(t timer, n write.ReviewItems) write.ReviewItems {
	if n == nil {
		return nil
	}
	return timedReviewItems{t, n}
}

func wrapFlags(t timer, n write.Flags) write.Flags {
	if n == nil {
		return nil
	}
	return timedFlags{t, n}
}

func wrapSnapshotStore(t timer, n write.SnapshotStore) write.SnapshotStore {
	if n == nil {
		return nil
	}
	return timedSnapshotStore{t, n}
}

type timedReviewItems struct {
	t timer
	n write.ReviewItems
}

func (w timedReviewItems) CreateThread(ctx context.Context, th data.Thread, root data.Comment) (err error) {
	defer w.t.start(ctx, "ReviewItems", "CreateThread", &err)()
	return failed("review create thread", w.n.CreateThread(ctx, th, root))
}

func (w timedReviewItems) AddComment(ctx context.Context, c data.Comment) (err error) {
	defer w.t.start(ctx, "ReviewItems", "AddComment", &err)()
	return failed("review add comment", w.n.AddComment(ctx, c))
}

func (w timedReviewItems) SetCommentState(ctx context.Context, commentID string, s data.ModerationState) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetCommentState", &err)()
	return failed("review set comment state", w.n.SetCommentState(ctx, commentID, s))
}

func (w timedReviewItems) CreateSuggestion(ctx context.Context, s data.Suggestion) (err error) {
	defer w.t.start(ctx, "ReviewItems", "CreateSuggestion", &err)()
	return failed("review create suggestion", w.n.CreateSuggestion(ctx, s))
}

func (w timedReviewItems) ReviseSuggestion(ctx context.Context, rev data.SuggestionRevision) (err error) {
	defer w.t.start(ctx, "ReviewItems", "ReviseSuggestion", &err)()
	return failed("review revise suggestion", w.n.ReviseSuggestion(ctx, rev))
}

func (w timedReviewItems) SetSuggestionStatus(
	ctx context.Context, id string, s data.SuggestionStatus, combinedInto string,
) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetSuggestionStatus", &err)()
	return failed("review set suggestion status", w.n.SetSuggestionStatus(ctx, id, s, combinedInto))
}

func (w timedReviewItems) SetSuggestionState(ctx context.Context, id string, s data.ModerationState) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetSuggestionState", &err)()
	return failed("review set suggestion state", w.n.SetSuggestionState(ctx, id, s))
}

func (w timedReviewItems) SetStale(ctx context.Context, id string, stale bool) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetStale", &err)()
	return failed("review set stale", w.n.SetStale(ctx, id, stale))
}

func (w timedReviewItems) SetThreadState(ctx context.Context, threadID string, s data.ModerationState) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetThreadState", &err)()
	return failed("review set thread state", w.n.SetThreadState(ctx, threadID, s))
}

func (w timedReviewItems) SetStewardReview(
	ctx context.Context, id string, r data.StewardReview, fix *data.WordingFix,
) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetStewardReview", &err)()
	return failed("review set steward review", w.n.SetStewardReview(ctx, id, r, fix))
}

func (w timedReviewItems) SetAnchor(ctx context.Context, id string, a data.Anchor) (err error) {
	defer w.t.start(ctx, "ReviewItems", "SetAnchor", &err)()
	return failed("review set anchor", w.n.SetAnchor(ctx, id, a))
}

func (w timedReviewItems) NoteStewardAction(ctx context.Context, id string, a data.StewardAction) (err error) {
	defer w.t.start(ctx, "ReviewItems", "NoteStewardAction", &err)()
	return failed("review note steward action", w.n.NoteStewardAction(ctx, id, a))
}

type timedFlags struct {
	t timer
	n write.Flags
}

func (w timedFlags) Create(ctx context.Context, f write.Flag) (err error) {
	defer w.t.start(ctx, "Flags", "Create", &err)()
	return failed("flags create", w.n.Create(ctx, f))
}

func (w timedFlags) Get(ctx context.Context, id string) (f write.Flag, err error) {
	defer w.t.start(ctx, "Flags", "Get", &err)()
	f, err = w.n.Get(ctx, id)
	return f, failed("flags get", err)
}

func (w timedFlags) SetState(ctx context.Context, id string, s write.FlagState) (err error) {
	defer w.t.start(ctx, "Flags", "SetState", &err)()
	return failed("flags set state", w.n.SetState(ctx, id, s))
}

func (w timedFlags) ListByState(
	ctx context.Context, s write.FlagState, p data.Page,
) (r data.Paged[write.Flag], err error) {
	defer w.t.start(ctx, "Flags", "ListByState", &err)()
	r, err = w.n.ListByState(ctx, s, p)
	return r, failed("flags list by state", err)
}

type timedSnapshotStore struct {
	t timer
	n write.SnapshotStore
}

func (w timedSnapshotStore) PutSnapshot(ctx context.Context, s data.CountSnapshot) (err error) {
	defer w.t.start(ctx, "SnapshotStore", "PutSnapshot", &err)()
	return failed("snapshot put", w.n.PutSnapshot(ctx, s))
}
