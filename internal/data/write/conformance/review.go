package conformance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed values for the Review suite.
const (
	reviewYear        = 2026
	reviewDayOfMonth  = 27
	reviewPageLimit   = 2
	reviewThreadCount = 5
	reviewMaxPages    = 10
	reviewKeyVersion  = 1
	reviewAuthor      = "pseudonym-a"
	reviewAuthorHex   = "aa"
	reviewBody        = "first"
	reviewReplyBody   = "reply"
	reviewFrom        = 1
	reviewTo          = 2
	reviewBillNumber  = 1234
	reviewTitle       = "clarify"
	reviewReason      = "why"
	reviewText        = "old text"
	reviewNewText     = "new text"
	reviewRevised     = "newer text"
	reviewMissingID   = "missing-id"
	reviewBadRevision = 4
	reviewBadRevLow   = 1
	reviewNextRev     = 2
	reviewFirstRev    = 1
	reviewBadState    = data.ModerationState("hidden")
	reviewBadStatus   = data.SuggestionStatus("maybe")
)

// Fixed values for the thread state, steward review, and anchor cases.
const (
	reviewBadSteward   = data.StewardReview("maybe")
	reviewNoRevision   = 0
	reviewFixTitle     = "wording"
	reviewMovedSection = "2"
	reviewMovedFrom    = 3
	reviewMovedTo      = 4
)

// reviewFactory returns a fresh reader and writer over one empty store.
type reviewFactory = func(t *testing.T) (data.ReviewReader, write.ReviewItems)

// Review runs the Review suite: threads, comments, and suggestions, with
// their paging and conflict rules. Each case gets a fresh pair from factory.
// Not checked here: that no field holds an account id. The suite only checks
// that AuthorPseudonym and AuthorKey are kept as stored.
func Review(t *testing.T, factory func(t *testing.T) (data.ReviewReader, write.ReviewItems)) {
	t.Helper()
	t.Run("create thread then get and list with root comment", func(t *testing.T) {
		t.Parallel()
		reviewCreateGet(t, factory)
	})
	t.Run("replies keep insertion order", func(t *testing.T) {
		t.Parallel()
		reviewReplies(t, factory)
	})
	t.Run("duplicate thread or comment id is conflict", func(t *testing.T) {
		t.Parallel()
		reviewConflicts(t, factory)
	})
	t.Run("malformed thread or root comment is invalid", func(t *testing.T) {
		t.Parallel()
		reviewInvalid(t, factory)
	})
	t.Run("reply to a missing thread is not found", func(t *testing.T) {
		t.Parallel()
		reviewMissingThread(t, factory)
	})
	t.Run("comment state change", func(t *testing.T) {
		t.Parallel()
		reviewCommentState(t, factory)
	})
	t.Run("threads are listed per version and paged", func(t *testing.T) {
		t.Parallel()
		reviewThreadPaging(t, factory)
	})
	t.Run("suggestion create and get", func(t *testing.T) {
		t.Parallel()
		reviewSuggestionCreate(t, factory)
	})
	t.Run("revise increments revision and lists revisions", func(t *testing.T) {
		t.Parallel()
		reviewRevise(t, factory)
	})
	t.Run("suggestion status changes", func(t *testing.T) {
		t.Parallel()
		reviewStatus(t, factory)
	})
	t.Run("stale set and clear", func(t *testing.T) {
		t.Parallel()
		reviewStale(t, factory)
	})
	t.Run("withdrawn state of comments and suggestions", func(t *testing.T) {
		t.Parallel()
		reviewWithdrawn(t, factory)
	})
	t.Run("revision keeps its supported mark", func(t *testing.T) {
		t.Parallel()
		reviewSupportedMark(t, factory)
	})
	reviewSetters(t, factory)
}

// reviewSetters runs the cases for the thread state, steward review, and anchor
// setters. Review calls it so that Review stays within the length limit.
func reviewSetters(t *testing.T, factory reviewFactory) {
	t.Helper()
	t.Run("thread state change", func(t *testing.T) {
		t.Parallel()
		reviewThreadState(t, factory)
	})
	t.Run("steward review and pending wording fix", func(t *testing.T) {
		t.Parallel()
		reviewStewardReview(t, factory)
	})
	t.Run("anchor move clears stale and keeps revisions", func(t *testing.T) {
		t.Parallel()
		reviewAnchor(t, factory)
	})
}

// reviewWithdrawn checks the withdrawn state: a new suggestion reads visible,
// and a comment or suggestion can be withdrawn.
func reviewWithdrawn(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	th := reviewThreadAt("th-1", reviewVersion())
	reviewMustCreateThread(t, wr, th, reviewRoot(th.ID, "cm-1"))
	reviewMustSuggestion(t, wr, reviewSuggestion("sg-1"))
	got, err := rd.GetSuggestion(ctx, "sg-1")
	if err != nil || got.State != data.ModerationVisible {
		t.Fatalf("new suggestion state = %q, %v; want visible", got.State, err)
	}
	reviewWithdrawComment(t, rd, wr, th.ID)
	reviewWithdrawSuggestion(t, rd, wr)
}

// reviewWithdrawComment withdraws cm-1 of the thread and reads it back both
// ways, then checks a missing id.
func reviewWithdrawComment(t *testing.T, rd data.ReviewReader, wr write.ReviewItems, threadID string) {
	t.Helper()
	ctx := context.Background()
	if err := wr.SetCommentState(ctx, "cm-1", data.ModerationWithdrawn); err != nil {
		t.Fatalf("withdraw comment: %v", err)
	}
	page, err := rd.ListComments(ctx, threadID, data.Page{})
	if err != nil || len(page.Items) != 1 || page.Items[0].State != data.ModerationWithdrawn {
		t.Fatalf("comment after withdrawal = %+v, %v", page.Items, err)
	}
	one, err := rd.GetComment(ctx, "cm-1")
	if err != nil || one.ID != "cm-1" || one.ThreadID != threadID || one.State != data.ModerationWithdrawn {
		t.Fatalf("get comment = %+v, %v", one, err)
	}
	_, err = rd.GetComment(ctx, reviewMissingID)
	reviewWantErr(t, "get missing comment", err, data.ErrNotFound)
}

// reviewWithdrawSuggestion withdraws sg-1 and checks the state errors.
func reviewWithdrawSuggestion(t *testing.T, rd data.ReviewReader, wr write.ReviewItems) {
	t.Helper()
	ctx := context.Background()
	if err := wr.SetSuggestionState(ctx, "sg-1", data.ModerationWithdrawn); err != nil {
		t.Fatalf("withdraw suggestion: %v", err)
	}
	got, err := rd.GetSuggestion(ctx, "sg-1")
	if err != nil || got.State != data.ModerationWithdrawn {
		t.Fatalf("suggestion after withdrawal = %q, %v", got.State, err)
	}
	reviewWantErr(t, "state of missing suggestion",
		wr.SetSuggestionState(ctx, reviewMissingID, data.ModerationRemoved), data.ErrNotFound)
	reviewWantErr(t, "unknown suggestion state",
		wr.SetSuggestionState(ctx, "sg-1", reviewBadState), data.ErrInvalid)
	reviewWantErr(t, "empty suggestion state",
		wr.SetSuggestionState(ctx, "sg-1", ""), data.ErrInvalid)
}

// reviewSupportedMark checks that a revision saved with Supported set reads
// back with it, and one saved without reads back without.
func reviewSupportedMark(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	reviewMustSuggestion(t, wr, reviewSuggestion("sg-1"))
	rev := data.SuggestionRevision{
		SuggestionID: "sg-1", Revision: reviewNextRev, Title: reviewTitle, Replacement: reviewNewText,
		Reason: reviewReason, Day: reviewDay(), Supported: true,
	}
	if err := wr.ReviseSuggestion(ctx, rev); err != nil {
		t.Fatalf("revise: %v", err)
	}
	revs, err := rd.ListRevisions(ctx, "sg-1")
	if err != nil || len(revs) != 2 || revs[0].Supported || !revs[1].Supported {
		t.Fatalf("revisions = %+v, %v; want supported mark on the second only", revs, err)
	}
}

// reviewVersion returns the fixed version every case anchors to.
func reviewVersion() data.VersionRef {
	return data.VersionRef{
		Bill:    data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: reviewBillNumber},
		Version: "ih",
	}
}

// reviewAnchorAt returns a single-section anchor on v; each call has its own slice.
func reviewAnchorAt(v data.VersionRef) data.Anchor {
	return data.Anchor{Version: v, Section: []string{"1"}, From: reviewFrom, To: reviewTo}
}

// reviewDay returns the fixed UTC day of every record in the suite.
func reviewDay() time.Time {
	return time.Date(reviewYear, time.November, reviewDayOfMonth, 0, 0, 0, 0, time.UTC)
}

// reviewKey returns the fixed author key.
func reviewKey() data.Keyed {
	return data.Keyed{Version: reviewKeyVersion, Hex: reviewAuthorHex}
}

// reviewThreadAt returns a visible thread with the given id on version v.
func reviewThreadAt(id string, v data.VersionRef) data.Thread {
	return data.Thread{
		ID:              id,
		Anchor:          reviewAnchorAt(v),
		AuthorPseudonym: reviewAuthor,
		AuthorKey:       reviewKey(),
		Day:             reviewDay(),
		State:           data.ModerationVisible,
	}
}

// reviewRoot returns a visible comment with the given id in thread threadID.
func reviewRoot(threadID, id string) data.Comment {
	return data.Comment{
		ID:              id,
		ThreadID:        threadID,
		AuthorPseudonym: reviewAuthor,
		AuthorKey:       reviewKey(),
		Body:            reviewBody,
		Day:             reviewDay(),
		State:           data.ModerationVisible,
	}
}

// reviewSuggestion returns a suggestion with the given id, status unset.
func reviewSuggestion(id string) data.Suggestion {
	return data.Suggestion{
		ID:              id,
		Anchor:          reviewAnchorAt(reviewVersion()),
		Title:           reviewTitle,
		Replacement:     reviewText,
		Reason:          reviewReason,
		AuthorPseudonym: reviewAuthor,
		AuthorKey:       reviewKey(),
		Day:             reviewDay(),
	}
}

// reviewWantErr fails the test unless err matches want (nil means no error).
func reviewWantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

// reviewMustCreateThread stores a thread with a root comment and fails on error.
func reviewMustCreateThread(t *testing.T, wr write.ReviewItems, th data.Thread, root data.Comment) {
	t.Helper()
	if err := wr.CreateThread(context.Background(), th, root); err != nil {
		t.Fatalf("create thread %q: %v", th.ID, err)
	}
}

// reviewMustSuggestion stores a suggestion and fails on error.
func reviewMustSuggestion(t *testing.T, wr write.ReviewItems, s data.Suggestion) {
	t.Helper()
	if err := wr.CreateSuggestion(context.Background(), s); err != nil {
		t.Fatalf("create suggestion %q: %v", s.ID, err)
	}
}

// reviewCommentIDs returns the comment ids of a thread, oldest first.
func reviewCommentIDs(t *testing.T, rd data.ReviewReader, threadID string) []string {
	t.Helper()
	page, err := rd.ListComments(context.Background(), threadID, data.Page{})
	if err != nil {
		t.Fatalf("list comments %q: %v", threadID, err)
	}
	ids := make([]string, 0, len(page.Items))
	for _, c := range page.Items {
		ids = append(ids, c.ID)
	}
	return ids
}

func reviewCreateGet(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	want := reviewThreadAt("th-1", reviewVersion())
	root := reviewRoot(want.ID, "cm-1")
	reviewMustCreateThread(t, wr, want, root)
	got, err := rd.GetThread(ctx, want.ID)
	if err != nil {
		t.Fatalf("get thread: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("get thread = %+v, want %+v", got, want)
	}
	list, err := rd.ListThreads(ctx, reviewVersion(), data.Page{})
	if err != nil {
		t.Fatalf("list threads: %v", err)
	}
	if len(list.Items) != 1 || !reflect.DeepEqual(list.Items[0], want) {
		t.Fatalf("list threads = %+v, want [%+v]", list.Items, want)
	}
	page, err := rd.ListComments(ctx, want.ID, data.Page{})
	if err != nil {
		t.Fatalf("list comments: %v", err)
	}
	if len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], root) {
		t.Fatalf("list comments = %+v, want [%+v]", page.Items, root)
	}
}

func reviewReplies(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	th := reviewThreadAt("th-1", reviewVersion())
	reviewMustCreateThread(t, wr, th, reviewRoot(th.ID, "cm-1"))
	for _, id := range []string{"cm-2", "cm-3"} {
		c := reviewRoot(th.ID, id)
		c.Body = reviewReplyBody
		if err := wr.AddComment(ctx, c); err != nil {
			t.Fatalf("add comment %q: %v", id, err)
		}
	}
	got := reviewCommentIDs(t, rd, th.ID)
	if want := []string{"cm-1", "cm-2", "cm-3"}; !slices.Equal(got, want) {
		t.Fatalf("comment order = %v, want %v", got, want)
	}
}

// reviewConflicts checks that duplicate ids fail and store nothing.
func reviewConflicts(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	th := reviewThreadAt("th-1", reviewVersion())
	reviewMustCreateThread(t, wr, th, reviewRoot(th.ID, "cm-1"))
	reviewWantErr(t, "duplicate thread id",
		wr.CreateThread(ctx, th, reviewRoot(th.ID, "cm-2")), data.ErrConflict)
	other := reviewThreadAt("th-2", reviewVersion())
	reviewWantErr(t, "duplicate root comment id",
		wr.CreateThread(ctx, other, reviewRoot(other.ID, "cm-1")), data.ErrConflict)
	_, err := rd.GetThread(ctx, other.ID)
	reviewWantErr(t, "conflicting create stored nothing", err, data.ErrNotFound)
	dup := reviewRoot(th.ID, "cm-1")
	reviewWantErr(t, "duplicate reply id", wr.AddComment(ctx, dup), data.ErrConflict)
}

// reviewInvalid checks that each malformed thread or root comment is ErrInvalid.
func reviewInvalid(t *testing.T, factory reviewFactory) {
	t.Helper()
	cases := []struct {
		name   string
		mutate func(*data.Thread, *data.Comment)
	}{
		{"empty thread id", func(th *data.Thread, _ *data.Comment) { th.ID = "" }},
		{"empty root comment id", func(_ *data.Thread, c *data.Comment) { c.ID = "" }},
		{"bad anchor", func(th *data.Thread, _ *data.Comment) { th.Anchor.From = 0 }},
		{"empty root body", func(_ *data.Thread, c *data.Comment) { c.Body = "" }},
		{"root names another thread", func(_ *data.Thread, c *data.Comment) { c.ThreadID = "th-other" }},
		{"unknown moderation state", func(th *data.Thread, _ *data.Comment) { th.State = reviewBadState }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			reviewInvalidCase(t, factory, c.mutate)
		})
	}
}

// reviewInvalidCase builds a valid thread and root, applies mutate, and checks
// that CreateThread reports ErrInvalid.
func reviewInvalidCase(t *testing.T, factory reviewFactory, mutate func(*data.Thread, *data.Comment)) {
	t.Helper()
	_, wr := factory(t)
	th := reviewThreadAt("th-1", reviewVersion())
	root := reviewRoot(th.ID, "cm-1")
	mutate(&th, &root)
	reviewWantErr(t, "create thread", wr.CreateThread(context.Background(), th, root), data.ErrInvalid)
}

func reviewMissingThread(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	reviewWantErr(t, "reply to missing thread",
		wr.AddComment(ctx, reviewRoot(reviewMissingID, "cm-1")), data.ErrNotFound)
	_, err := rd.ListComments(ctx, reviewMissingID, data.Page{})
	reviewWantErr(t, "list comments of missing thread", err, data.ErrNotFound)
	_, err = rd.GetThread(ctx, reviewMissingID)
	reviewWantErr(t, "get missing thread", err, data.ErrNotFound)
}

func reviewCommentState(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	th := reviewThreadAt("th-1", reviewVersion())
	reviewMustCreateThread(t, wr, th, reviewRoot(th.ID, "cm-1"))
	if err := wr.AddComment(ctx, reviewRoot(th.ID, "cm-2")); err != nil {
		t.Fatalf("add comment: %v", err)
	}
	reviewWantErr(t, "state of missing comment",
		wr.SetCommentState(ctx, reviewMissingID, data.ModerationRemoved), data.ErrNotFound)
	reviewWantErr(t, "unknown state",
		wr.SetCommentState(ctx, "cm-2", reviewBadState), data.ErrInvalid)
	if err := wr.SetCommentState(ctx, "cm-1", data.ModerationRemoved); err != nil {
		t.Fatalf("set state: %v", err)
	}
	page, err := rd.ListComments(ctx, th.ID, data.Page{})
	if err != nil {
		t.Fatalf("list comments: %v", err)
	}
	if len(page.Items) != 2 || page.Items[0].State != data.ModerationRemoved ||
		page.Items[1].State != data.ModerationVisible {
		t.Fatalf("states after removal = %+v", page.Items)
	}
}

// reviewThreadPaging creates threads on two versions and checks that each
// version lists only its own threads, in id order, across pages.
func reviewThreadPaging(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	other := reviewVersion()
	other.Version = "eh"
	var want []string
	for i := 1; i <= reviewThreadCount; i++ {
		id := fmt.Sprintf("th-%02d", i)
		reviewMustCreateThread(t, wr, reviewThreadAt(id, reviewVersion()), reviewRoot(id, "cm-"+id))
		want = append(want, id)
	}
	reviewMustCreateThread(t, wr, reviewThreadAt("th-x", other), reviewRoot("th-x", "cm-th-x"))
	if got := reviewAllThreadIDs(t, rd, reviewVersion()); !slices.Equal(got, want) {
		t.Fatalf("paged threads = %v, want %v", got, want)
	}
	page, err := rd.ListThreads(ctx, other, data.Page{})
	if err != nil {
		t.Fatalf("list other version: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "th-x" || page.Next != "" {
		t.Fatalf("other version = %+v", page)
	}
}

// reviewAllThreadIDs follows Next from the first page until it is empty and
// returns every thread id, checking that no page exceeds the limit.
func reviewAllThreadIDs(t *testing.T, rd data.ReviewReader, v data.VersionRef) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for range reviewMaxPages {
		page, err := rd.ListThreads(context.Background(), v, data.Page{Cursor: cursor, Limit: reviewPageLimit})
		if err != nil {
			t.Fatalf("list threads: %v", err)
		}
		if len(page.Items) > reviewPageLimit {
			t.Fatalf("page has %d items, limit %d", len(page.Items), reviewPageLimit)
		}
		for _, th := range page.Items {
			ids = append(ids, th.ID)
		}
		if page.Next == "" {
			return ids
		}
		cursor = page.Next
	}
	t.Fatalf("no last page within %d pages", reviewMaxPages)
	return nil
}

// reviewWantSuggestion is the stored form of a suggestion created with an
// unset status: open, at revision 1.
func reviewWantSuggestion(s data.Suggestion) data.Suggestion {
	s.Status = data.SuggestionOpen
	s.Revision = reviewFirstRev
	s.State = data.ModerationVisible
	return s
}

func reviewSuggestionCreate(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	in := reviewSuggestion("sg-1")
	reviewMustSuggestion(t, wr, in)
	want := reviewWantSuggestion(in)
	got, err := rd.GetSuggestion(ctx, in.ID)
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("get suggestion = %+v, want %+v", got, want)
	}
	list, err := rd.ListSuggestions(ctx, reviewVersion(), data.Page{})
	if err != nil {
		t.Fatalf("list suggestions: %v", err)
	}
	if len(list.Items) != 1 || !reflect.DeepEqual(list.Items[0], want) {
		t.Fatalf("list suggestions = %+v", list.Items)
	}
	revs, err := rd.ListRevisions(ctx, in.ID)
	if err != nil {
		t.Fatalf("list revisions: %v", err)
	}
	wantRev := []data.SuggestionRevision{{
		SuggestionID: in.ID, Revision: reviewFirstRev, Title: in.Title,
		Replacement: in.Replacement, Reason: in.Reason, Day: in.Day,
	}}
	if !reflect.DeepEqual(revs, wantRev) {
		t.Fatalf("revisions = %+v, want %+v", revs, wantRev)
	}
	reviewWantErr(t, "duplicate suggestion id",
		wr.CreateSuggestion(ctx, reviewSuggestion("sg-1")), data.ErrConflict)
	deletion := reviewSuggestion("sg-2")
	deletion.Replacement = "" // an empty replacement is a deletion, not an error
	reviewMustSuggestion(t, wr, deletion)
	noID := reviewSuggestion("")
	reviewWantErr(t, "empty id", wr.CreateSuggestion(ctx, noID), data.ErrInvalid)
}

// reviewRevise saves revision 2 of sg-1 and checks the stored history.
func reviewRevise(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	first := reviewSuggestion("sg-1")
	reviewMustSuggestion(t, wr, first)
	next := data.SuggestionRevision{
		SuggestionID: first.ID, Revision: reviewNextRev, Title: reviewTitle + " again",
		Replacement: reviewRevised, Reason: reviewReason, Day: reviewDay(),
	}
	if err := wr.ReviseSuggestion(ctx, next); err != nil {
		t.Fatalf("revise: %v", err)
	}
	got, err := rd.GetSuggestion(ctx, first.ID)
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if got.Revision != reviewNextRev || got.Replacement != reviewRevised || got.Title != next.Title {
		t.Fatalf("after revise = %+v", got)
	}
	revs, err := rd.ListRevisions(ctx, first.ID)
	if err != nil {
		t.Fatalf("list revisions: %v", err)
	}
	if len(revs) != reviewNextRev || revs[0].Replacement != reviewText || revs[1].Replacement != reviewRevised {
		t.Fatalf("revisions = %+v, want oldest first", revs)
	}
	reviewReviseErrors(t, wr, first.ID)
}

// reviewReviseErrors checks the failure cases of ReviseSuggestion and
// ListRevisions for the suggestion id, which is at revision 2.
func reviewReviseErrors(t *testing.T, wr write.ReviewItems, id string) {
	t.Helper()
	ctx := context.Background()
	for _, n := range []int{reviewBadRevision, reviewBadRevLow} {
		rev := data.SuggestionRevision{SuggestionID: id, Revision: n, Replacement: reviewNewText, Day: reviewDay()}
		reviewWantErr(t, fmt.Sprintf("revision %d", n), wr.ReviseSuggestion(ctx, rev), data.ErrConflict)
	}
	missing := data.SuggestionRevision{SuggestionID: reviewMissingID, Revision: reviewNextRev, Replacement: reviewNewText}
	reviewWantErr(t, "revise missing suggestion", wr.ReviseSuggestion(ctx, missing), data.ErrNotFound)
}

// reviewStatus walks the status rules with two suggestions, sg-1 and sg-2.
func reviewStatus(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	reviewMustSuggestion(t, wr, reviewSuggestion("sg-1"))
	reviewMustSuggestion(t, wr, reviewSuggestion("sg-2"))
	if err := wr.SetSuggestionStatus(ctx, "sg-1", data.SuggestionAccepted, ""); err != nil {
		t.Fatalf("set accepted: %v", err)
	}
	got, err := rd.GetSuggestion(ctx, "sg-1")
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if got.Status != data.SuggestionAccepted {
		t.Fatalf("status = %q, want accepted", got.Status)
	}
	reviewStatusErrors(t, wr)
	if err := wr.SetSuggestionStatus(ctx, "sg-1", data.SuggestionCombined, "sg-2"); err != nil {
		t.Fatalf("combine into existing: %v", err)
	}
	got, err = rd.GetSuggestion(ctx, "sg-1")
	if err != nil {
		t.Fatalf("get combined: %v", err)
	}
	if got.Status != data.SuggestionCombined || got.CombinedInto != "sg-2" {
		t.Fatalf("combined = %q into %q", got.Status, got.CombinedInto)
	}
}

// reviewStatusErrors checks the status calls that must fail on sg-1.
func reviewStatusErrors(t *testing.T, wr write.ReviewItems) {
	t.Helper()
	ctx := context.Background()
	reviewWantErr(t, "combined without target",
		wr.SetSuggestionStatus(ctx, "sg-1", data.SuggestionCombined, ""), data.ErrInvalid)
	reviewWantErr(t, "combined into missing target",
		wr.SetSuggestionStatus(ctx, "sg-1", data.SuggestionCombined, reviewMissingID), data.ErrInvalid)
	reviewWantErr(t, "combined into itself",
		wr.SetSuggestionStatus(ctx, "sg-1", data.SuggestionCombined, "sg-1"), data.ErrInvalid)
	reviewWantErr(t, "declined with target",
		wr.SetSuggestionStatus(ctx, "sg-1", data.SuggestionDeclined, "sg-2"), data.ErrInvalid)
	reviewWantErr(t, "unknown status",
		wr.SetSuggestionStatus(ctx, "sg-1", reviewBadStatus, ""), data.ErrInvalid)
	reviewWantErr(t, "status of missing suggestion",
		wr.SetSuggestionStatus(ctx, reviewMissingID, data.SuggestionAccepted, ""), data.ErrNotFound)
}

func reviewStale(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	reviewMustSuggestion(t, wr, reviewSuggestion("sg-1"))
	if err := wr.SetStale(ctx, "sg-1", true); err != nil {
		t.Fatalf("set stale: %v", err)
	}
	got, err := rd.GetSuggestion(ctx, "sg-1")
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if !got.Stale {
		t.Fatalf("stale not set")
	}
	if err := wr.SetStale(ctx, "sg-1", false); err != nil {
		t.Fatalf("clear stale: %v", err)
	}
	got, err = rd.GetSuggestion(ctx, "sg-1")
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if got.Stale {
		t.Fatalf("stale not cleared")
	}
	reviewWantErr(t, "stale of missing suggestion",
		wr.SetStale(ctx, reviewMissingID, true), data.ErrNotFound)
}

// reviewThreadState checks the thread state: visible and removed round trip
// through GetThread, a missing thread is not found, and another state is invalid.
func reviewThreadState(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	th := reviewThreadAt("th-1", reviewVersion())
	reviewMustCreateThread(t, wr, th, reviewRoot(th.ID, "cm-1"))
	for _, s := range []data.ModerationState{data.ModerationRemoved, data.ModerationVisible} {
		if err := wr.SetThreadState(ctx, th.ID, s); err != nil {
			t.Fatalf("set thread state %q: %v", s, err)
		}
		got, err := rd.GetThread(ctx, th.ID)
		if err != nil || got.State != s {
			t.Fatalf("thread state = %q, %v; want %q", got.State, err, s)
		}
	}
	reviewWantErr(t, "state of missing thread",
		wr.SetThreadState(ctx, reviewMissingID, data.ModerationRemoved), data.ErrNotFound)
	for _, s := range []data.ModerationState{reviewBadState, data.ModerationWithdrawn, ""} {
		reviewWantErr(t, fmt.Sprintf("thread state %q", s),
			wr.SetThreadState(ctx, th.ID, s), data.ErrInvalid)
	}
}

// reviewFix returns a wording fix that sets title and replacement, leaves the
// reason nil, and is based on revision base.
func reviewFix(base int) *data.WordingFix {
	title := reviewFixTitle
	replacement := reviewNewText
	return &data.WordingFix{Title: &title, Replacement: &replacement, BaseRevision: base, Day: reviewDay()}
}

// reviewStewardReview checks the steward review values and the pending wording
// fix: it is set with a fix, and setting well-formed clears the fix.
func reviewStewardReview(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	reviewMustSuggestion(t, wr, reviewSuggestion("sg-1"))
	reviewStewardErrors(t, wr)
	fix := reviewFix(reviewFirstRev)
	if err := wr.SetStewardReview(ctx, "sg-1", data.StewardWordingFixPending, fix); err != nil {
		t.Fatalf("set wording fix pending: %v", err)
	}
	got, err := rd.GetSuggestion(ctx, "sg-1")
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if got.StewardReview != data.StewardWordingFixPending || !reflect.DeepEqual(got.PendingFix, fix) {
		t.Fatalf("after pending = %q, %+v; want pending fix %+v", got.StewardReview, got.PendingFix, fix)
	}
	if err := wr.SetStewardReview(ctx, "sg-1", data.StewardWellFormed, nil); err != nil {
		t.Fatalf("set well-formed: %v", err)
	}
	got, err = rd.GetSuggestion(ctx, "sg-1")
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if got.StewardReview != data.StewardWellFormed || got.PendingFix != nil {
		t.Fatalf("after well-formed = %q, %+v; want well-formed and no pending fix", got.StewardReview, got.PendingFix)
	}
	reviewWantErr(t, "steward review of missing suggestion",
		wr.SetStewardReview(ctx, reviewMissingID, data.StewardWellFormed, nil), data.ErrNotFound)
}

// reviewStewardErrors checks the steward review calls that must fail on sg-1.
func reviewStewardErrors(t *testing.T, wr write.ReviewItems) {
	t.Helper()
	ctx := context.Background()
	reviewWantErr(t, "empty steward review",
		wr.SetStewardReview(ctx, "sg-1", "", nil), data.ErrInvalid)
	reviewWantErr(t, "unknown steward review",
		wr.SetStewardReview(ctx, "sg-1", reviewBadSteward, nil), data.ErrInvalid)
	reviewWantErr(t, "wording fix pending without a fix",
		wr.SetStewardReview(ctx, "sg-1", data.StewardWordingFixPending, nil), data.ErrInvalid)
	reviewWantErr(t, "well-formed with a fix",
		wr.SetStewardReview(ctx, "sg-1", data.StewardWellFormed, reviewFix(reviewFirstRev)), data.ErrInvalid)
	reviewWantErr(t, "fix with no base revision",
		wr.SetStewardReview(ctx, "sg-1", data.StewardWordingFixPending, reviewFix(reviewNoRevision)), data.ErrInvalid)
	noFields := &data.WordingFix{BaseRevision: reviewFirstRev, Day: reviewDay()}
	reviewWantErr(t, "fix with no fields",
		wr.SetStewardReview(ctx, "sg-1", data.StewardWordingFixPending, noFields), data.ErrInvalid)
}

// reviewAnchor moves sg-1 to another anchor after a revision and a stale mark:
// the stale mark clears, and the id, revision, and revisions stay.
func reviewAnchor(t *testing.T, factory reviewFactory) {
	t.Helper()
	ctx := context.Background()
	rd, wr := factory(t)
	first := reviewSuggestion("sg-1")
	reviewMustSuggestion(t, wr, first)
	reviewReviseAndStale(t, wr, first.ID)
	moved := reviewAnchorAt(reviewVersion())
	moved.Section = []string{reviewMovedSection}
	moved.From = reviewMovedFrom
	moved.To = reviewMovedTo
	if err := wr.SetAnchor(ctx, first.ID, moved); err != nil {
		t.Fatalf("set anchor: %v", err)
	}
	reviewAnchorMovedState(t, rd, first.ID, moved)
	reviewAnchorErrors(t, wr, first.ID, moved)
}

// reviewReviseAndStale saves revision 2 of suggestion id and marks it stale.
func reviewReviseAndStale(t *testing.T, wr write.ReviewItems, id string) {
	t.Helper()
	ctx := context.Background()
	next := data.SuggestionRevision{
		SuggestionID: id, Revision: reviewNextRev, Title: reviewTitle,
		Replacement: reviewRevised, Reason: reviewReason, Day: reviewDay(),
	}
	if err := wr.ReviseSuggestion(ctx, next); err != nil {
		t.Fatalf("revise: %v", err)
	}
	if err := wr.SetStale(ctx, id, true); err != nil {
		t.Fatalf("set stale: %v", err)
	}
}

// reviewAnchorMovedState checks that suggestion id reads at the moved anchor,
// not stale, with its id and revision kept and both revisions still listed.
func reviewAnchorMovedState(t *testing.T, rd data.ReviewReader, id string, moved data.Anchor) {
	t.Helper()
	ctx := context.Background()
	got, err := rd.GetSuggestion(ctx, id)
	if err != nil {
		t.Fatalf("get suggestion: %v", err)
	}
	if !reflect.DeepEqual(got.Anchor, moved) || got.Stale || got.ID != id || got.Revision != reviewNextRev {
		t.Fatalf("after move = %+v; want anchor %+v, not stale, revision %d", got, moved, reviewNextRev)
	}
	revs, err := rd.ListRevisions(ctx, id)
	if err != nil || len(revs) != reviewNextRev {
		t.Fatalf("revisions after move = %+v, %v; want %d kept", revs, err, reviewNextRev)
	}
}

// reviewAnchorErrors checks the anchor calls that must fail on suggestion id.
// valid is a good anchor, so only the named fault makes each call invalid.
func reviewAnchorErrors(t *testing.T, wr write.ReviewItems, id string, valid data.Anchor) {
	t.Helper()
	ctx := context.Background()
	noSection := valid
	noSection.Section = nil
	backwards := valid
	backwards.From = reviewTo
	backwards.To = reviewFrom
	reviewWantErr(t, "anchor with no section", wr.SetAnchor(ctx, id, noSection), data.ErrInvalid)
	reviewWantErr(t, "anchor ending before it starts", wr.SetAnchor(ctx, id, backwards), data.ErrInvalid)
	reviewWantErr(t, "anchor of missing suggestion", wr.SetAnchor(ctx, reviewMissingID, valid), data.ErrNotFound)
}
