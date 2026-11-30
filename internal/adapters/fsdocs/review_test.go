package fsdocs_test

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// reviewTestThread is the id of the thread the review tests use.
const reviewTestThread = "th-1"

// reviewTestVersion returns the version every review test anchors to.
func reviewTestVersion() data.VersionRef {
	return data.VersionRef{
		Bill:    data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 7},
		Version: "ih",
	}
}

// reviewTestDay returns the fixed UTC day of every review test record.
func reviewTestDay() time.Time {
	return time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
}

// reviewTestKey returns the fixed author key of every review test record.
func reviewTestKey() data.Keyed {
	return data.Keyed{Version: 1, Hex: "aa"}
}

// reviewTestAnchor returns a single-section anchor on the test version.
func reviewTestAnchor() data.Anchor {
	return data.Anchor{Version: reviewTestVersion(), Section: []string{"1"}, From: 1, To: 2}
}

// reviewTestComment returns a visible comment with the given id in the test thread.
func reviewTestComment(id, body string) data.Comment {
	return data.Comment{
		ID:              id,
		ThreadID:        reviewTestThread,
		AuthorPseudonym: "pseud-a",
		AuthorKey:       reviewTestKey(),
		Body:            body,
		Day:             reviewTestDay(),
		State:           data.ModerationVisible,
	}
}

// reviewTestThreadDoc returns a visible thread on the test anchor.
func reviewTestThreadDoc() data.Thread {
	return data.Thread{
		ID:              reviewTestThread,
		Anchor:          reviewTestAnchor(),
		AuthorPseudonym: "pseud-a",
		AuthorKey:       reviewTestKey(),
		Day:             reviewTestDay(),
		State:           data.ModerationVisible,
	}
}

// reviewFixture is the data of the restart test.
type reviewFixture struct {
	thread    data.Thread
	root      data.Comment
	reply     data.Comment
	sug       data.Suggestion
	revision  data.SuggestionRevision
	firstRevs []data.SuggestionRevision
}

// reviewFixtureFor returns the restart test data, without touching a store.
func reviewFixtureFor() reviewFixture {
	sug := data.Suggestion{
		ID:              "sg-1",
		Anchor:          reviewTestAnchor(),
		Title:           "t1",
		Replacement:     "new",
		Reason:          "r1",
		AuthorPseudonym: "pseud-a",
		AuthorKey:       reviewTestKey(),
		Day:             reviewTestDay(),
	}
	return reviewFixture{
		thread: reviewTestThreadDoc(),
		root:   reviewTestComment("c-1", "root"),
		reply:  reviewTestComment("c-2", "reply"),
		sug:    sug,
		revision: data.SuggestionRevision{
			SuggestionID: "sg-1",
			Revision:     2,
			Title:        "t2",
			Replacement:  "newer",
			Reason:       "r2",
			Day:          reviewTestDay(),
			Supported:    true,
		},
		firstRevs: []data.SuggestionRevision{
			{SuggestionID: "sg-1", Revision: 1, Title: "t1", Replacement: "new", Reason: "r1", Day: reviewTestDay()},
		},
	}
}

// writeReviewFixture stores f through wr: a thread with a reply, a suggestion
// with a second revision, a withdrawn reply, and a stale suggestion.
func writeReviewFixture(ctx context.Context, t *testing.T, wr write.ReviewItems, f reviewFixture) {
	t.Helper()
	if err := wr.CreateThread(ctx, f.thread, f.root); err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if err := wr.AddComment(ctx, f.reply); err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	if err := wr.CreateSuggestion(ctx, f.sug); err != nil {
		t.Fatalf("CreateSuggestion: %v", err)
	}
	if err := wr.ReviseSuggestion(ctx, f.revision); err != nil {
		t.Fatalf("ReviseSuggestion: %v", err)
	}
	if err := wr.SetCommentState(ctx, f.reply.ID, data.ModerationWithdrawn); err != nil {
		t.Fatalf("SetCommentState: %v", err)
	}
	if err := wr.SetStale(ctx, f.sug.ID, true); err != nil {
		t.Fatalf("SetStale: %v", err)
	}
}

// checkReviewThreadAndComments asserts the thread and its comments read back.
func checkReviewThreadAndComments(ctx context.Context, t *testing.T, rd data.ReviewReader, f reviewFixture) {
	t.Helper()
	gotThread, err := rd.GetThread(ctx, reviewTestThread)
	if err != nil {
		t.Fatalf("GetThread: %v", err)
	}
	if !reflect.DeepEqual(gotThread, f.thread) {
		t.Errorf("thread = %+v, want %+v", gotThread, f.thread)
	}
	comments, err := rd.ListComments(ctx, reviewTestThread, data.Page{})
	if err != nil {
		t.Fatalf("ListComments: %v", err)
	}
	wantReply := f.reply
	wantReply.State = data.ModerationWithdrawn
	wantComments := []data.Comment{f.root, wantReply}
	if !reflect.DeepEqual(comments.Items, wantComments) {
		t.Errorf("comments = %+v, want %+v", comments.Items, wantComments)
	}
}

// checkReviewSuggestion asserts the suggestion and its revisions read back.
func checkReviewSuggestion(ctx context.Context, t *testing.T, rd data.ReviewReader, f reviewFixture) {
	t.Helper()
	gotSug, err := rd.GetSuggestion(ctx, f.sug.ID)
	if err != nil {
		t.Fatalf("GetSuggestion: %v", err)
	}
	wantSug := f.sug
	wantSug.Title = f.revision.Title
	wantSug.Replacement = f.revision.Replacement
	wantSug.Reason = f.revision.Reason
	wantSug.Revision = f.revision.Revision
	wantSug.Status = data.SuggestionOpen
	wantSug.State = data.ModerationVisible
	wantSug.Stale = true
	wantSug.Edited = f.revision.Supported
	if !reflect.DeepEqual(gotSug, wantSug) {
		t.Errorf("suggestion = %+v, want %+v", gotSug, wantSug)
	}
	revs, err := rd.ListRevisions(ctx, f.sug.ID)
	if err != nil {
		t.Fatalf("ListRevisions: %v", err)
	}
	wantRevs := append(append([]data.SuggestionRevision{}, f.firstRevs...), f.revision)
	if !reflect.DeepEqual(revs, wantRevs) {
		t.Errorf("revisions = %+v, want %+v", revs, wantRevs)
	}
}

var _ write.ReviewItems = (*fsdocs.Store)(nil)

func TestReview(t *testing.T) {
	t.Parallel()
	conformance.Review(t, func(t *testing.T) (data.ReviewReader, write.ReviewItems) {
		t.Helper()
		s, err := fsdocs.New(fsdocs.Config{Root: t.TempDir()})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return s, s
	})
}

func TestReviewSurvivesRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	w, err := fsdocs.New(fsdocs.Config{Root: root})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	f := reviewFixtureFor()
	writeReviewFixture(ctx, t, w, f)

	// A new Store on the same root must read everything back.
	r, err := fsdocs.New(fsdocs.Config{Root: root})
	if err != nil {
		t.Fatalf("New reopen: %v", err)
	}
	checkReviewThreadAndComments(ctx, t, r, f)
	checkReviewSuggestion(ctx, t, r, f)
}

func TestReviewConcurrentReplies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := fsdocs.New(fsdocs.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.CreateThread(ctx, reviewTestThreadDoc(), reviewTestComment("c-root", "root")); err != nil {
		t.Fatalf("CreateThread: %v", err)
	}

	const replies = 20
	errs := make([]error, replies)
	var wg sync.WaitGroup
	for i := range replies {
		wg.Go(func() {
			id := fmt.Sprintf("c-%02d", i)
			errs[i] = s.AddComment(ctx, reviewTestComment(id, "reply "+id))
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("AddComment %d: %v", i, err)
		}
	}

	page, err := s.ListComments(ctx, reviewTestThread, data.Page{Limit: 100})
	if err != nil {
		t.Fatalf("ListComments: %v", err)
	}
	if len(page.Items) != replies+1 {
		t.Fatalf("comments = %d, want %d", len(page.Items), replies+1)
	}
	seen := map[string]bool{}
	for _, c := range page.Items {
		seen[c.ID] = true
	}
	if len(seen) != replies+1 {
		t.Errorf("distinct comment ids = %d, want %d", len(seen), replies+1)
	}
}
