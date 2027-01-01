package fsdocs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

const (
	colThreads     = "review_threads"
	colSuggestions = "review_suggestions"

	// reviewFirstRevision is the number of a suggestion's first revision.
	reviewFirstRevision = 1
)

// write.ReviewItems is asserted in review_test.go: read-api must not link package write.
var _ data.ReviewReader = (*Store)(nil)

// threadDoc is the stored form of a thread: the thread and its comments,
// oldest first, root comment first.
type threadDoc struct {
	Thread   data.Thread
	Comments []data.Comment
}

// suggestionDoc is the stored form of a suggestion: its latest state and
// every revision, oldest first.
type suggestionDoc struct {
	Suggestion data.Suggestion
	Revisions  []data.SuggestionRevision
}

// GetThread returns one thread; ErrNotFound if none.
func (s *Store) GetThread(ctx context.Context, id string) (data.Thread, error) {
	if err := ctxErr(ctx, "get thread"); err != nil {
		return data.Thread{}, err
	}
	td, err := s.readThread(id)
	if err != nil {
		return data.Thread{}, fmt.Errorf("get thread %q: %w", id, err)
	}
	return td.Thread, nil
}

// GetComment returns one comment by id; ErrNotFound if none.
func (s *Store) GetComment(ctx context.Context, id string) (data.Comment, error) {
	if err := ctxErr(ctx, "get comment"); err != nil {
		return data.Comment{}, err
	}
	docs, err := readDocs[threadDoc](s, colThreads)
	if err != nil {
		return data.Comment{}, fmt.Errorf("get comment %q: %w", id, err)
	}
	for _, td := range docs {
		for _, c := range td.Comments {
			if c.ID == id {
				return c, nil
			}
		}
	}
	return data.Comment{}, fmt.Errorf("get comment %q: %w", id, data.ErrNotFound)
}

// ListThreads pages through the threads of one version, sorted by id.
func (s *Store) ListThreads(ctx context.Context, v data.VersionRef, p data.Page) (data.Paged[data.Thread], error) {
	if err := ctxErr(ctx, "list threads"); err != nil {
		return data.Paged[data.Thread]{}, err
	}
	out, err := reviewListVersion(s, colThreads, v, p,
		func(d threadDoc) (data.VersionRef, data.Thread) { return d.Thread.Anchor.Version, d.Thread },
		func(t data.Thread) string { return t.ID })
	if err != nil {
		return data.Paged[data.Thread]{}, fmt.Errorf("list threads: %w", err)
	}
	return out, nil
}

// ListComments pages through the comments of one thread, oldest first;
// ErrNotFound if the thread does not exist.
func (s *Store) ListComments(ctx context.Context, threadID string, p data.Page) (data.Paged[data.Comment], error) {
	if err := ctxErr(ctx, "list comments"); err != nil {
		return data.Paged[data.Comment]{}, err
	}
	td, err := s.readThread(threadID)
	if err != nil {
		return data.Paged[data.Comment]{}, fmt.Errorf("list comments %q: %w", threadID, err)
	}
	start, err := commentStart(td.Comments, p)
	if err != nil {
		return data.Paged[data.Comment]{}, fmt.Errorf("list comments: %w", err)
	}
	return reviewCut(td.Comments, start, p, func(c data.Comment) string { return c.ID })
}

// commentStart returns the index after the comment named by the cursor of p,
// or 0 for the first page. Comments are kept in insertion order, so the cursor
// names a comment rather than a sort key.
func commentStart(items []data.Comment, p data.Page) (int, error) {
	if p.Cursor == "" {
		return 0, nil
	}
	after, err := reviewAfter(p)
	if err != nil {
		return 0, err
	}
	idx := slices.IndexFunc(items, func(c data.Comment) bool { return c.ID == after })
	if idx < 0 {
		return 0, fmt.Errorf("cursor %q: %w", after, data.ErrInvalid)
	}
	return idx + 1, nil
}

// GetSuggestion returns one suggestion at its latest revision.
func (s *Store) GetSuggestion(ctx context.Context, id string) (data.Suggestion, error) {
	if err := ctxErr(ctx, "get suggestion"); err != nil {
		return data.Suggestion{}, err
	}
	sd, err := s.readSuggestion(id)
	if err != nil {
		return data.Suggestion{}, fmt.Errorf("get suggestion %q: %w", id, err)
	}
	return sd.Suggestion, nil
}

// ListSuggestions pages through the suggestions of one version, sorted by id.
func (s *Store) ListSuggestions(
	ctx context.Context, v data.VersionRef, p data.Page,
) (data.Paged[data.Suggestion], error) {
	if err := ctxErr(ctx, "list suggestions"); err != nil {
		return data.Paged[data.Suggestion]{}, err
	}
	out, err := reviewListVersion(s, colSuggestions, v, p,
		func(d suggestionDoc) (data.VersionRef, data.Suggestion) {
			return d.Suggestion.Anchor.Version, d.Suggestion
		},
		func(x data.Suggestion) string { return x.ID })
	if err != nil {
		return data.Paged[data.Suggestion]{}, fmt.Errorf("list suggestions: %w", err)
	}
	return out, nil
}

// ListRevisions returns every revision of a suggestion, oldest first;
// ErrNotFound if the suggestion does not exist.
func (s *Store) ListRevisions(ctx context.Context, suggestionID string) ([]data.SuggestionRevision, error) {
	if err := ctxErr(ctx, "list revisions"); err != nil {
		return nil, err
	}
	sd, err := s.readSuggestion(suggestionID)
	if err != nil {
		return nil, fmt.Errorf("list revisions %q: %w", suggestionID, err)
	}
	return append([]data.SuggestionRevision{}, sd.Revisions...), nil
}

// CreateThread stores a thread and its root comment together. ErrConflict if
// either id exists; ErrInvalid for a bad anchor, empty ids, or an empty body.
func (s *Store) CreateThread(ctx context.Context, t data.Thread, root data.Comment) error {
	if err := ctxErr(ctx, "create thread"); err != nil {
		return err
	}
	if err := reviewValidateThread(t, root); err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	defer unlock()
	exists, err := s.docExists(colThreads, t.ID)
	if err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	if exists {
		return fmt.Errorf("create thread %q: %w", t.ID, data.ErrConflict)
	}
	owner, err := commentThreadID(s, root.ID)
	if err != nil {
		return fmt.Errorf("create thread: %w", err)
	}
	if owner != "" {
		return fmt.Errorf("create thread: comment %q: %w", root.ID, data.ErrConflict)
	}
	t = reviewCloneThread(t)
	t.State = reviewDefaultState(t.State)
	root.State = reviewDefaultState(root.State)
	if err := s.write(colThreads, t.ID, threadDoc{Thread: t, Comments: []data.Comment{root}}); err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	return nil
}

// reviewValidateThread checks the input of CreateThread.
func reviewValidateThread(t data.Thread, root data.Comment) error {
	if t.ID == "" || root.ID == "" {
		return fmt.Errorf("create thread %q: empty id: %w", t.ID, data.ErrInvalid)
	}
	if err := t.Anchor.Validate(); err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	if root.Body == "" || root.ThreadID != t.ID {
		return fmt.Errorf("create thread %q: root comment %q: %w", t.ID, root.ID, data.ErrInvalid)
	}
	if err := reviewCheckState(t.State); err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	return reviewCheckState(root.State)
}

// AddComment appends a reply. ErrNotFound if the thread does not exist,
// ErrConflict if the comment id exists, ErrInvalid for an empty id or body.
func (s *Store) AddComment(ctx context.Context, c data.Comment) error {
	if err := ctxErr(ctx, "add comment"); err != nil {
		return err
	}
	if c.ID == "" || c.Body == "" {
		return fmt.Errorf("add comment %q: empty id or body: %w", c.ID, data.ErrInvalid)
	}
	if err := reviewCheckState(c.State); err != nil {
		return fmt.Errorf("add comment %q: %w", c.ID, err)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("add comment %q: %w", c.ID, err)
	}
	defer unlock()
	td, err := s.readThread(c.ThreadID)
	if err != nil {
		return fmt.Errorf("add comment %q: thread %q: %w", c.ID, c.ThreadID, err)
	}
	owner, err := commentThreadID(s, c.ID)
	if err != nil {
		return fmt.Errorf("add comment %q: %w", c.ID, err)
	}
	if owner != "" {
		return fmt.Errorf("add comment %q: %w", c.ID, data.ErrConflict)
	}
	c.State = reviewDefaultState(c.State)
	td.Comments = append(td.Comments, c)
	if err := s.write(colThreads, c.ThreadID, td); err != nil {
		return fmt.Errorf("add comment %q: %w", c.ID, err)
	}
	return nil
}

// SetCommentState changes a comment's moderation state. ErrNotFound if the
// comment does not exist; ErrInvalid for a state other than visible or removed.
func (s *Store) SetCommentState(ctx context.Context, commentID string, st data.ModerationState) error {
	if err := ctxErr(ctx, "set comment state"); err != nil {
		return err
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set comment state %q: %w", commentID, err)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set comment state %q: %w", commentID, err)
	}
	defer unlock()
	docs, err := readDocs[threadDoc](s, colThreads)
	if err != nil {
		return fmt.Errorf("set comment state %q: %w", commentID, err)
	}
	for _, td := range docs {
		for j := range td.Comments {
			if td.Comments[j].ID != commentID {
				continue
			}
			td.Comments[j].State = st
			if err := s.write(colThreads, td.Thread.ID, td); err != nil {
				return fmt.Errorf("set comment state %q: %w", commentID, err)
			}
			return nil
		}
	}
	return fmt.Errorf("set comment state %q: %w", commentID, data.ErrNotFound)
}

// CreateSuggestion stores a suggestion as revision 1. ErrConflict if the id
// exists; ErrInvalid for a bad anchor, empty id, or empty replacement.
func (s *Store) CreateSuggestion(ctx context.Context, sug data.Suggestion) error {
	if err := ctxErr(ctx, "create suggestion"); err != nil {
		return err
	}
	if err := reviewValidateSuggestion(sug); err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	defer unlock()
	exists, err := s.docExists(colSuggestions, sug.ID)
	if err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	if exists {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, data.ErrConflict)
	}
	sug = reviewCloneSuggestion(sug)
	sug.Revision = reviewFirstRevision
	sug.State = reviewDefaultState(sug.State)
	if sug.Status == "" {
		sug.Status = data.SuggestionOpen
	}
	rev := data.SuggestionRevision{
		SuggestionID: sug.ID,
		Revision:     reviewFirstRevision,
		Title:        sug.Title,
		Replacement:  sug.Replacement,
		Reason:       sug.Reason,
		Day:          sug.Day,
	}
	doc := suggestionDoc{Suggestion: sug, Revisions: []data.SuggestionRevision{rev}}
	if err := s.write(colSuggestions, sug.ID, doc); err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	return nil
}

// reviewValidateSuggestion checks the input of CreateSuggestion.
func reviewValidateSuggestion(sug data.Suggestion) error {
	if sug.ID == "" { // an empty replacement is a deletion
		return fmt.Errorf("create suggestion: empty id: %w", data.ErrInvalid)
	}
	if err := sug.Anchor.Validate(); err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	if err := reviewCheckState(sug.State); err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	switch sug.Status {
	case "", data.SuggestionOpen, data.SuggestionAccepted, data.SuggestionCombined, data.SuggestionDeclined:
		return nil
	}
	return fmt.Errorf("create suggestion %q: status %q: %w", sug.ID, sug.Status, data.ErrInvalid)
}

// ReviseSuggestion saves a new revision, which becomes the suggestion's text.
// rev.Revision must be the latest plus one, else ErrConflict; ErrNotFound if
// the suggestion does not exist; ErrInvalid for an empty replacement.
func (s *Store) ReviseSuggestion(ctx context.Context, rev data.SuggestionRevision) error {
	if err := ctxErr(ctx, "revise suggestion"); err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("revise suggestion %q: %w", rev.SuggestionID, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(rev.SuggestionID)
	if err != nil {
		return fmt.Errorf("revise suggestion %q: %w", rev.SuggestionID, err)
	}
	if rev.Revision != sd.Suggestion.Revision+1 {
		return fmt.Errorf("revise suggestion %q: revision %d after %d: %w",
			rev.SuggestionID, rev.Revision, sd.Suggestion.Revision, data.ErrConflict)
	}
	sd.Suggestion.Title = rev.Title
	sd.Suggestion.Replacement = rev.Replacement
	sd.Suggestion.Reason = rev.Reason
	sd.Suggestion.Revision = rev.Revision
	sd.Suggestion.Edited = sd.Suggestion.Edited || rev.Supported
	sd.Revisions = append(sd.Revisions, rev)
	if err := s.write(colSuggestions, rev.SuggestionID, sd); err != nil {
		return fmt.Errorf("revise suggestion %q: %w", rev.SuggestionID, err)
	}
	return nil
}

// SetSuggestionStatus sets the steward status. combinedInto is required, and
// must name an existing other suggestion, for SuggestionCombined, and must be
// empty otherwise; else ErrInvalid. ErrNotFound if the suggestion does not exist.
func (s *Store) SetSuggestionStatus(
	ctx context.Context, id string, st data.SuggestionStatus, combinedInto string,
) error {
	if err := ctxErr(ctx, "set suggestion status"); err != nil {
		return err
	}
	if err := reviewValidateStatus(id, st, combinedInto); err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set suggestion status %q: %w", id, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(id)
	if err != nil {
		return fmt.Errorf("set suggestion status %q: %w", id, err)
	}
	if st == data.SuggestionCombined {
		exists, err := s.docExists(colSuggestions, combinedInto)
		if err != nil {
			return fmt.Errorf("set suggestion status %q: %w", id, err)
		}
		if !exists || combinedInto == id {
			return fmt.Errorf("set suggestion status %q: combined into %q: %w", id, combinedInto, data.ErrInvalid)
		}
	}
	sd.Suggestion.Status = st
	sd.Suggestion.CombinedInto = combinedInto
	if err := s.write(colSuggestions, id, sd); err != nil {
		return fmt.Errorf("set suggestion status %q: %w", id, err)
	}
	return nil
}

// reviewValidateStatus checks the status and combinedInto arguments alone.
func reviewValidateStatus(id string, st data.SuggestionStatus, combinedInto string) error {
	switch st {
	case data.SuggestionCombined:
		if combinedInto == "" {
			return fmt.Errorf("set suggestion status %q: combined needs a target: %w", id, data.ErrInvalid)
		}
	case data.SuggestionOpen, data.SuggestionAccepted, data.SuggestionDeclined:
		if combinedInto != "" {
			return fmt.Errorf("set suggestion status %q: %q takes no target: %w", id, st, data.ErrInvalid)
		}
	default:
		return fmt.Errorf("set suggestion status %q: status %q: %w", id, st, data.ErrInvalid)
	}
	return nil
}

// SetSuggestionState sets the moderation state. ErrNotFound if the suggestion
// does not exist; ErrInvalid for an empty or unknown state.
func (s *Store) SetSuggestionState(ctx context.Context, id string, st data.ModerationState) error {
	if err := ctxErr(ctx, "set suggestion state"); err != nil {
		return err
	}
	if st == "" {
		return fmt.Errorf("set suggestion state %q: empty state: %w", id, data.ErrInvalid)
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set suggestion state %q: %w", id, err)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set suggestion state %q: %w", id, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(id)
	if err != nil {
		return fmt.Errorf("set suggestion state %q: %w", id, err)
	}
	sd.Suggestion.State = st
	if err := s.write(colSuggestions, id, sd); err != nil {
		return fmt.Errorf("set suggestion state %q: %w", id, err)
	}
	return nil
}

// SetStale sets or clears the stale state; ErrNotFound if the suggestion does
// not exist.
func (s *Store) SetStale(ctx context.Context, id string, stale bool) error {
	if err := ctxErr(ctx, "set stale"); err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set stale %q: %w", id, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(id)
	if err != nil {
		return fmt.Errorf("set stale %q: %w", id, err)
	}
	sd.Suggestion.Stale = stale
	if err := s.write(colSuggestions, id, sd); err != nil {
		return fmt.Errorf("set stale %q: %w", id, err)
	}
	return nil
}

// SetThreadState sets a thread's moderation state. ErrNotFound if the thread
// does not exist; ErrInvalid for an empty or unknown state.
func (s *Store) SetThreadState(ctx context.Context, threadID string, st data.ModerationState) error {
	if err := ctxErr(ctx, "set thread state"); err != nil {
		return err
	}
	if st == "" || st == data.ModerationWithdrawn {
		return fmt.Errorf("set thread state %q: state %q: %w", threadID, st, data.ErrInvalid)
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set thread state %q: %w", threadID, err)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set thread state %q: %w", threadID, err)
	}
	defer unlock()
	td, err := s.readThread(threadID)
	if err != nil {
		return fmt.Errorf("set thread state %q: %w", threadID, err)
	}
	td.Thread.State = st
	if err := s.write(colThreads, threadID, td); err != nil {
		return fmt.Errorf("set thread state %q: %w", threadID, err)
	}
	return nil
}

// SetStewardReview sets the steward review value and the pending wording fix.
// fix must be non-nil exactly when r is wording-fix-pending, and nil otherwise
// (it clears the pending fix); a non-nil fix needs a BaseRevision of at least 1
// and at least one of Title, Replacement, or Reason. ErrInvalid otherwise.
// ErrNotFound if the suggestion does not exist.
func (s *Store) SetStewardReview(ctx context.Context, id string, r data.StewardReview, fix *data.WordingFix) error {
	if err := ctxErr(ctx, "set steward review"); err != nil {
		return err
	}
	if err := reviewValidateSteward(id, r, fix); err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set steward review %q: %w", id, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(id)
	if err != nil {
		return fmt.Errorf("set steward review %q: %w", id, err)
	}
	sd.Suggestion.StewardReview = r
	sd.Suggestion.PendingFix = reviewCloneFix(fix)
	if err := s.write(colSuggestions, id, sd); err != nil {
		return fmt.Errorf("set steward review %q: %w", id, err)
	}
	return nil
}

// reviewValidateSteward checks the review and fix arguments of SetStewardReview.
func reviewValidateSteward(id string, r data.StewardReview, fix *data.WordingFix) error {
	if !r.Valid() {
		return fmt.Errorf("set steward review %q: review %q: %w", id, r, data.ErrInvalid)
	}
	if (r == data.StewardWordingFixPending) != (fix != nil) {
		return fmt.Errorf("set steward review %q: review %q needs a fix: %w", id, r, data.ErrInvalid)
	}
	if fix == nil {
		return nil
	}
	if fix.BaseRevision < reviewFirstRevision {
		return fmt.Errorf("set steward review %q: base revision %d: %w", id, fix.BaseRevision, data.ErrInvalid)
	}
	if fix.Title == nil && fix.Replacement == nil && fix.Reason == nil {
		return fmt.Errorf("set steward review %q: fix changes no field: %w", id, data.ErrInvalid)
	}
	return nil
}

// SetAnchor moves a suggestion to another anchor and clears its stale mark.
// ErrNotFound if the suggestion does not exist; ErrInvalid for a bad anchor.
func (s *Store) SetAnchor(ctx context.Context, id string, a data.Anchor) error {
	if err := ctxErr(ctx, "set anchor"); err != nil {
		return err
	}
	if err := a.Validate(); err != nil {
		return fmt.Errorf("set anchor %q: %w", id, err)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set anchor %q: %w", id, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(id)
	if err != nil {
		return fmt.Errorf("set anchor %q: %w", id, err)
	}
	a.Section = slices.Clone(a.Section)
	sd.Suggestion.Anchor = a
	sd.Suggestion.Stale = false
	if err := s.write(colSuggestions, id, sd); err != nil {
		return fmt.Errorf("set anchor %q: %w", id, err)
	}
	return nil
}

// readThread returns the thread document of id; ErrNotFound if none.
func (s *Store) readThread(id string) (threadDoc, error) {
	var td threadDoc
	if err := s.read(colThreads, id, &td); err != nil {
		return threadDoc{}, err
	}
	return td, nil
}

// readSuggestion returns the suggestion document of id; ErrNotFound if none.
func (s *Store) readSuggestion(id string) (suggestionDoc, error) {
	var sd suggestionDoc
	if err := s.read(colSuggestions, id, &sd); err != nil {
		return suggestionDoc{}, err
	}
	return sd, nil
}

// docExists reports whether the document of id exists in col.
func (s *Store) docExists(col, id string) (bool, error) {
	_, err := os.Stat(s.docPath(col, id))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	default:
		return false, mapErr(col+"/"+id, err)
	}
}

// commentThreadID returns the id of the thread holding comment commentID, or
// "" when no thread holds it. It reads every thread document; the caller
// holds the lock.
func commentThreadID(s *Store, commentID string) (string, error) {
	docs, err := readDocs[threadDoc](s, colThreads)
	if err != nil {
		return "", err
	}
	for _, td := range docs {
		for _, c := range td.Comments {
			if c.ID == commentID {
				return td.Thread.ID, nil
			}
		}
	}
	return "", nil
}

// readDocs decodes every document of a collection; a missing collection is empty.
func readDocs[T any](s *Store, col string) ([]T, error) {
	ids, err := s.list(col)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(ids))
	for _, id := range ids {
		var v T
		if err := s.read(col, id, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// reviewListVersion returns the page of one version's items of collection col,
// sorted by id. open returns the anchored version and the item of a document.
func reviewListVersion[D, T any](
	s *Store, col string, v data.VersionRef, p data.Page,
	open func(D) (data.VersionRef, T), idOf func(T) string,
) (data.Paged[T], error) {
	docs, err := readDocs[D](s, col)
	if err != nil {
		return data.Paged[T]{}, err
	}
	items := []T{}
	for _, d := range docs {
		if ver, x := open(d); ver == v {
			items = append(items, x)
		}
	}
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(idOf(a), idOf(b)) })
	return reviewPage(items, p, idOf)
}

// reviewPage returns the page of items sorted by id that follows the cursor
// of p. items must be sorted by id.
func reviewPage[T any](items []T, p data.Page, idOf func(T) string) (data.Paged[T], error) {
	after, err := reviewAfter(p)
	if err != nil {
		return data.Paged[T]{}, err
	}
	start := slices.IndexFunc(items, func(x T) bool { return idOf(x) > after })
	if start < 0 {
		start = len(items)
	}
	return reviewCut(items, start, p, idOf)
}

// reviewAfter returns the decoded cursor of p: the id of the last item of the
// previous page, or "" for the first page.
func reviewAfter(p data.Page) (string, error) {
	var after string
	if p.Cursor == "" {
		return after, nil
	}
	if err := decodeCursor(p.Cursor, &after); err != nil {
		return "", err
	}
	return after, nil
}

// reviewCut returns the page of items that starts at start and holds at most
// p.Limit items. Next is the cursor (an encoded id) of the last item returned
// when more items follow.
func reviewCut[T any](items []T, start int, p data.Page, idOf func(T) string) (data.Paged[T], error) {
	limit, err := limitOf(p)
	if err != nil {
		return data.Paged[T]{}, err
	}
	end := min(start+limit, len(items))
	out := data.Paged[T]{Items: append([]T{}, items[start:end]...)}
	if end < len(items) {
		next, err := encodeCursor(idOf(items[end-1]))
		if err != nil {
			return data.Paged[T]{}, err
		}
		out.Next = next
	}
	return out, nil
}

// reviewCheckState returns ErrInvalid unless st is empty, visible, removed, or withdrawn.
func reviewCheckState(st data.ModerationState) error {
	switch st {
	case "", data.ModerationVisible, data.ModerationRemoved, data.ModerationWithdrawn:
		return nil
	}
	return fmt.Errorf("moderation state %q: %w", st, data.ErrInvalid)
}

// reviewDefaultState returns ModerationVisible for an empty state.
func reviewDefaultState(st data.ModerationState) data.ModerationState {
	if st == "" {
		return data.ModerationVisible
	}
	return st
}

// reviewCloneThread returns a copy of t that shares no slice with the input.
func reviewCloneThread(t data.Thread) data.Thread {
	t.Anchor.Section = slices.Clone(t.Anchor.Section)
	return t
}

// reviewCloneSuggestion returns a copy of s that shares no slice with the input.
func reviewCloneSuggestion(s data.Suggestion) data.Suggestion {
	s.Anchor.Section = slices.Clone(s.Anchor.Section)
	s.PendingFix = reviewCloneFix(s.PendingFix)
	return s
}

// reviewCloneFix returns a copy of f that shares no pointer with the input; nil stays nil.
func reviewCloneFix(f *data.WordingFix) *data.WordingFix {
	if f == nil {
		return nil
	}
	out := *f
	out.Title = reviewCloneString(f.Title)
	out.Replacement = reviewCloneString(f.Replacement)
	out.Reason = reviewCloneString(f.Reason)
	return &out
}

// reviewCloneString returns a new pointer to a copy of the string p points to; nil stays nil.
func reviewCloneString(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// NoteStewardAction appends a steward action to the suggestion's list. ErrNotFound if the suggestion does not
// exist; ErrInvalid for an empty kind.
func (s *Store) NoteStewardAction(ctx context.Context, id string, a data.StewardAction) error {
	if err := ctxErr(ctx, "note steward action"); err != nil {
		return err
	}
	if a.Kind == "" {
		return fmt.Errorf("note steward action %q: empty kind: %w", id, data.ErrInvalid)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("note steward action %q: %w", id, err)
	}
	defer unlock()
	sd, err := s.readSuggestion(id)
	if err != nil {
		return fmt.Errorf("note steward action %q: %w", id, err)
	}
	sd.Suggestion.StewardActions = append(slices.Clone(sd.Suggestion.StewardActions), a)
	if err := s.write(colSuggestions, id, sd); err != nil {
		return fmt.Errorf("note steward action %q: %w", id, err)
	}
	return nil
}

// AllSuggestions returns every suggestion in the store, by id, at its latest revision. It is for the notify job,
// which finds the events of suggestions whose supporters, commenters, or author are to be told (M2-24).
func (s *Store) AllSuggestions(ctx context.Context) ([]data.Suggestion, error) {
	if err := ctxErr(ctx, "all suggestions"); err != nil {
		return nil, err
	}
	docs, err := readDocs[suggestionDoc](s, colSuggestions)
	if err != nil {
		return nil, fmt.Errorf("all suggestions: %w", err)
	}
	out := make([]data.Suggestion, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.Suggestion)
	}
	slices.SortFunc(out, func(a, b data.Suggestion) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// AllComments returns every comment in the store, by id, for the signed-in person's own list of items (M2-24):
// the caller keeps only those whose author key is theirs.
func (s *Store) AllComments(ctx context.Context) ([]data.Comment, error) {
	if err := ctxErr(ctx, "all comments"); err != nil {
		return nil, err
	}
	docs, err := readDocs[threadDoc](s, colThreads)
	if err != nil {
		return nil, fmt.Errorf("all comments: %w", err)
	}
	var out []data.Comment
	for _, d := range docs {
		out = append(out, d.Comments...)
	}
	slices.SortFunc(out, func(a, b data.Comment) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
