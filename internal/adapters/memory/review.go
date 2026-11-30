package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// reviewFirstRevision is the number of a suggestion's first revision.
const reviewFirstRevision = 1

// reviewState holds threads, comments, and suggestions; its zero value is
// usable. Maps are created on first write. Every field is guarded by Store.mu.
type reviewState struct {
	threads       map[string]data.Thread
	comments      map[string][]data.Comment // keyed by thread id, oldest first
	commentThread map[string]string         // comment id -> thread id
	suggestions   map[string]data.Suggestion
	revisions     map[string][]data.SuggestionRevision // keyed by suggestion id, oldest first
}

var _ data.ReviewReader = (*Store)(nil)

// GetThread returns one thread; ErrNotFound if none.
func (s *Store) GetThread(ctx context.Context, id string) (data.Thread, error) {
	if err := docCheck(ctx, "get thread"); err != nil {
		return data.Thread{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.review.threads[id]
	if !ok {
		return data.Thread{}, fmt.Errorf("get thread %q: %w", id, data.ErrNotFound)
	}
	return reviewCloneThread(t), nil
}

// GetComment returns one comment by id; ErrNotFound if none.
func (s *Store) GetComment(ctx context.Context, id string) (data.Comment, error) {
	if err := docCheck(ctx, "get comment"); err != nil {
		return data.Comment{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	threadID, ok := s.review.commentThread[id]
	if ok {
		for _, c := range s.review.comments[threadID] {
			if c.ID == id {
				return c, nil
			}
		}
	}
	return data.Comment{}, fmt.Errorf("get comment %q: %w", id, data.ErrNotFound)
}

// ListThreads pages through the threads of one version, sorted by id.
func (s *Store) ListThreads(ctx context.Context, v data.VersionRef, p data.Page) (data.Paged[data.Thread], error) {
	if err := docCheck(ctx, "list threads"); err != nil {
		return data.Paged[data.Thread]{}, err
	}
	after, err := reviewAfter(p)
	if err != nil {
		return data.Paged[data.Thread]{}, fmt.Errorf("list threads: %w", err)
	}
	items := s.threadsOf(v)
	start := slices.IndexFunc(items, func(t data.Thread) bool { return t.ID > after })
	if start < 0 {
		start = len(items)
	}
	return reviewCut(items, start, p, func(t data.Thread) string { return t.ID })
}

// threadsOf returns copies of the threads anchored at v, sorted by id.
func (s *Store) threadsOf(v data.VersionRef) []data.Thread {
	s.mu.RLock()
	items := make([]data.Thread, 0, len(s.review.threads))
	for _, t := range s.review.threads {
		if t.Anchor.Version == v {
			items = append(items, reviewCloneThread(t))
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(items, func(a, b data.Thread) int { return compareIDs(a.ID, b.ID) })
	return items
}

// ListComments pages through the comments of one thread, oldest first;
// ErrNotFound if the thread does not exist.
func (s *Store) ListComments(ctx context.Context, threadID string, p data.Page) (data.Paged[data.Comment], error) {
	if err := docCheck(ctx, "list comments"); err != nil {
		return data.Paged[data.Comment]{}, err
	}
	items, err := s.commentsOf(threadID)
	if err != nil {
		return data.Paged[data.Comment]{}, err
	}
	start, err := commentStart(items, p)
	if err != nil {
		return data.Paged[data.Comment]{}, fmt.Errorf("list comments: %w", err)
	}
	return reviewCut(items, start, p, func(c data.Comment) string { return c.ID })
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

// commentsOf returns copies of the comments of a thread, oldest first.
func (s *Store) commentsOf(threadID string) ([]data.Comment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.review.threads[threadID]; !ok {
		return nil, fmt.Errorf("list comments %q: %w", threadID, data.ErrNotFound)
	}
	return append([]data.Comment{}, s.review.comments[threadID]...), nil
}

// GetSuggestion returns one suggestion at its latest revision.
func (s *Store) GetSuggestion(ctx context.Context, id string) (data.Suggestion, error) {
	if err := docCheck(ctx, "get suggestion"); err != nil {
		return data.Suggestion{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return data.Suggestion{}, fmt.Errorf("get suggestion %q: %w", id, data.ErrNotFound)
	}
	return reviewCloneSuggestion(sug), nil
}

// ListSuggestions pages through the suggestions of one version, sorted by id.
func (s *Store) ListSuggestions(
	ctx context.Context, v data.VersionRef, p data.Page,
) (data.Paged[data.Suggestion], error) {
	if err := docCheck(ctx, "list suggestions"); err != nil {
		return data.Paged[data.Suggestion]{}, err
	}
	after, err := reviewAfter(p)
	if err != nil {
		return data.Paged[data.Suggestion]{}, fmt.Errorf("list suggestions: %w", err)
	}
	items := s.suggestionsOf(v)
	start := slices.IndexFunc(items, func(x data.Suggestion) bool { return x.ID > after })
	if start < 0 {
		start = len(items)
	}
	return reviewCut(items, start, p, func(x data.Suggestion) string { return x.ID })
}

// suggestionsOf returns copies of the suggestions anchored at v, sorted by id.
func (s *Store) suggestionsOf(v data.VersionRef) []data.Suggestion {
	s.mu.RLock()
	items := make([]data.Suggestion, 0, len(s.review.suggestions))
	for _, x := range s.review.suggestions {
		if x.Anchor.Version == v {
			items = append(items, reviewCloneSuggestion(x))
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(items, func(a, b data.Suggestion) int { return compareIDs(a.ID, b.ID) })
	return items
}

// ListRevisions returns every revision of a suggestion, oldest first;
// ErrNotFound if the suggestion does not exist.
func (s *Store) ListRevisions(ctx context.Context, suggestionID string) ([]data.SuggestionRevision, error) {
	if err := docCheck(ctx, "list revisions"); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.review.suggestions[suggestionID]; !ok {
		return nil, fmt.Errorf("list revisions %q: %w", suggestionID, data.ErrNotFound)
	}
	return append([]data.SuggestionRevision{}, s.review.revisions[suggestionID]...), nil
}

// CreateThread stores a thread and its root comment together. ErrConflict if
// either id exists; ErrInvalid for a bad anchor, empty ids, or an empty body.
func (s *Store) CreateThread(ctx context.Context, t data.Thread, root data.Comment) error {
	if err := docCheck(ctx, "create thread"); err != nil {
		return err
	}
	if err := validateThread(t, root); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.review.threads[t.ID]; ok {
		return fmt.Errorf("create thread %q: %w", t.ID, data.ErrConflict)
	}
	if _, ok := s.review.commentThread[root.ID]; ok {
		return fmt.Errorf("create thread: comment %q: %w", root.ID, data.ErrConflict)
	}
	t = reviewCloneThread(t)
	t.State = reviewDefaultState(t.State)
	root.State = reviewDefaultState(root.State)
	s.reviewInit()
	s.review.threads[t.ID] = t
	s.review.comments[t.ID] = []data.Comment{root}
	s.review.commentThread[root.ID] = t.ID
	return nil
}

// validateThread checks the input of CreateThread.
func validateThread(t data.Thread, root data.Comment) error {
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
	if err := docCheck(ctx, "add comment"); err != nil {
		return err
	}
	if c.ID == "" || c.Body == "" {
		return fmt.Errorf("add comment %q: empty id or body: %w", c.ID, data.ErrInvalid)
	}
	if err := reviewCheckState(c.State); err != nil {
		return fmt.Errorf("add comment %q: %w", c.ID, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.review.threads[c.ThreadID]; !ok {
		return fmt.Errorf("add comment %q: thread %q: %w", c.ID, c.ThreadID, data.ErrNotFound)
	}
	if _, ok := s.review.commentThread[c.ID]; ok {
		return fmt.Errorf("add comment %q: %w", c.ID, data.ErrConflict)
	}
	c.State = reviewDefaultState(c.State)
	s.reviewInit()
	s.review.comments[c.ThreadID] = append(s.review.comments[c.ThreadID], c)
	s.review.commentThread[c.ID] = c.ThreadID
	return nil
}

// SetCommentState changes a comment's moderation state. ErrNotFound if the
// comment does not exist; ErrInvalid for a state other than visible or removed.
func (s *Store) SetCommentState(ctx context.Context, commentID string, st data.ModerationState) error {
	if err := docCheck(ctx, "set comment state"); err != nil {
		return err
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set comment state %q: %w", commentID, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	threadID, ok := s.review.commentThread[commentID]
	if !ok {
		return fmt.Errorf("set comment state %q: %w", commentID, data.ErrNotFound)
	}
	list := s.review.comments[threadID]
	idx := slices.IndexFunc(list, func(c data.Comment) bool { return c.ID == commentID })
	if idx < 0 {
		return fmt.Errorf("set comment state %q: %w", commentID, data.ErrNotFound)
	}
	list[idx].State = st
	return nil
}

// CreateSuggestion stores a suggestion as revision 1. ErrConflict if the id
// exists; ErrInvalid for a bad anchor, empty id, or empty replacement.
func (s *Store) CreateSuggestion(ctx context.Context, sug data.Suggestion) error {
	if err := docCheck(ctx, "create suggestion"); err != nil {
		return err
	}
	if err := validateSuggestion(sug); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.review.suggestions[sug.ID]; ok {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, data.ErrConflict)
	}
	sug = reviewCloneSuggestion(sug)
	sug.Revision = reviewFirstRevision
	sug.State = reviewDefaultState(sug.State)
	if sug.Status == "" {
		sug.Status = data.SuggestionOpen
	}
	s.reviewInit()
	s.review.suggestions[sug.ID] = sug
	s.review.revisions[sug.ID] = []data.SuggestionRevision{{
		SuggestionID: sug.ID,
		Revision:     reviewFirstRevision,
		Title:        sug.Title,
		Replacement:  sug.Replacement,
		Reason:       sug.Reason,
		Day:          sug.Day,
	}}
	return nil
}

// validateSuggestion checks the input of CreateSuggestion.
func validateSuggestion(sug data.Suggestion) error {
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
	if err := docCheck(ctx, "revise suggestion"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[rev.SuggestionID]
	if !ok {
		return fmt.Errorf("revise suggestion %q: %w", rev.SuggestionID, data.ErrNotFound)
	}
	if rev.Revision != sug.Revision+1 {
		return fmt.Errorf("revise suggestion %q: revision %d after %d: %w",
			rev.SuggestionID, rev.Revision, sug.Revision, data.ErrConflict)
	}
	sug.Title = rev.Title
	sug.Replacement = rev.Replacement
	sug.Reason = rev.Reason
	sug.Revision = rev.Revision
	sug.Edited = sug.Edited || rev.Supported
	s.review.suggestions[rev.SuggestionID] = sug
	s.review.revisions[rev.SuggestionID] = append(s.review.revisions[rev.SuggestionID], rev)
	return nil
}

// SetSuggestionStatus sets the steward status. combinedInto is required, and
// must name an existing other suggestion, for SuggestionCombined, and must be
// empty otherwise; else ErrInvalid. ErrNotFound if the suggestion does not exist.
func (s *Store) SetSuggestionStatus(
	ctx context.Context, id string, st data.SuggestionStatus, combinedInto string,
) error {
	if err := docCheck(ctx, "set suggestion status"); err != nil {
		return err
	}
	if err := validateStatus(id, st, combinedInto); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return fmt.Errorf("set suggestion status %q: %w", id, data.ErrNotFound)
	}
	if st == data.SuggestionCombined {
		if _, ok := s.review.suggestions[combinedInto]; !ok || combinedInto == id {
			return fmt.Errorf("set suggestion status %q: combined into %q: %w", id, combinedInto, data.ErrInvalid)
		}
	}
	sug.Status = st
	sug.CombinedInto = combinedInto
	s.review.suggestions[id] = sug
	return nil
}

// validateStatus checks the status and combinedInto arguments alone.
func validateStatus(id string, st data.SuggestionStatus, combinedInto string) error {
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
	if err := docCheck(ctx, "set suggestion state"); err != nil {
		return err
	}
	if st == "" {
		return fmt.Errorf("set suggestion state %q: empty state: %w", id, data.ErrInvalid)
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set suggestion state %q: %w", id, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return fmt.Errorf("set suggestion state %q: %w", id, data.ErrNotFound)
	}
	sug.State = st
	s.review.suggestions[id] = sug
	return nil
}

// SetStale sets or clears the stale state; ErrNotFound if the suggestion does
// not exist.
func (s *Store) SetStale(ctx context.Context, id string, stale bool) error {
	if err := docCheck(ctx, "set stale"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return fmt.Errorf("set stale %q: %w", id, data.ErrNotFound)
	}
	sug.Stale = stale
	s.review.suggestions[id] = sug
	return nil
}

// SetThreadState sets a thread's moderation state. ErrNotFound if the thread
// does not exist; ErrInvalid for an empty or unknown state.
func (s *Store) SetThreadState(ctx context.Context, threadID string, st data.ModerationState) error {
	if err := docCheck(ctx, "set thread state"); err != nil {
		return err
	}
	if st == "" || st == data.ModerationWithdrawn {
		return fmt.Errorf("set thread state %q: state %q: %w", threadID, st, data.ErrInvalid)
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set thread state %q: %w", threadID, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.review.threads[threadID]
	if !ok {
		return fmt.Errorf("set thread state %q: %w", threadID, data.ErrNotFound)
	}
	t.State = st
	s.review.threads[threadID] = t
	return nil
}

// SetStewardReview sets the steward review value and the pending wording fix.
// fix must be non-nil exactly when r is wording-fix-pending, and then it must
// name a base revision of at least 1 and at least one field; else ErrInvalid.
// ErrNotFound if the suggestion does not exist.
func (s *Store) SetStewardReview(ctx context.Context, id string, r data.StewardReview, fix *data.WordingFix) error {
	if err := docCheck(ctx, "set steward review"); err != nil {
		return err
	}
	if !r.Valid() {
		return fmt.Errorf("set steward review %q: review %q: %w", id, r, data.ErrInvalid)
	}
	if (r == data.StewardWordingFixPending) != (fix != nil) {
		return fmt.Errorf("set steward review %q: fix must be set exactly for %q: %w",
			id, data.StewardWordingFixPending, data.ErrInvalid)
	}
	if fix != nil && (fix.BaseRevision < reviewFirstRevision ||
		(fix.Title == nil && fix.Replacement == nil && fix.Reason == nil)) {
		return fmt.Errorf("set steward review %q: wording fix needs a base revision and a field: %w",
			id, data.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return fmt.Errorf("set steward review %q: %w", id, data.ErrNotFound)
	}
	sug.StewardReview = r
	sug.PendingFix = reviewCloneFix(fix)
	s.review.suggestions[id] = sug
	return nil
}

// SetAnchor moves a suggestion to anchor a and clears its stale mark.
// ErrNotFound if the suggestion does not exist; ErrInvalid for a bad anchor.
func (s *Store) SetAnchor(ctx context.Context, id string, a data.Anchor) error {
	if err := docCheck(ctx, "set anchor"); err != nil {
		return err
	}
	if err := a.Validate(); err != nil {
		return fmt.Errorf("set anchor %q: %w", id, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return fmt.Errorf("set anchor %q: %w", id, data.ErrNotFound)
	}
	a.Section = slices.Clone(a.Section)
	sug.Anchor = a
	sug.Stale = false
	s.review.suggestions[id] = sug
	return nil
}

// reviewInit creates the review maps on first write. Caller holds s.mu.
func (s *Store) reviewInit() {
	if s.review.threads == nil {
		s.review.threads = map[string]data.Thread{}
		s.review.comments = map[string][]data.Comment{}
		s.review.commentThread = map[string]string{}
		s.review.suggestions = map[string]data.Suggestion{}
		s.review.revisions = map[string][]data.SuggestionRevision{}
	}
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

// reviewAfter returns the decoded cursor of p: the id of the last item of the
// previous page, or "" for the first page.
func reviewAfter(p data.Page) (string, error) {
	var after string
	if p.Cursor == "" {
		return after, nil
	}
	if err := docDecodeCursor(p.Cursor, &after); err != nil {
		return "", err
	}
	return after, nil
}

// reviewCut returns the page of items that starts at start and holds at most
// p.Limit items. Next is the cursor (an encoded id) of the last item returned
// when more items follow.
func reviewCut[T any](items []T, start int, p data.Page, idOf func(T) string) (data.Paged[T], error) {
	limit, err := docLimit(p)
	if err != nil {
		return data.Paged[T]{}, err
	}
	end := min(start+limit, len(items))
	out := data.Paged[T]{Items: append([]T{}, items[start:end]...)}
	if end < len(items) {
		next, err := docEncodeCursor(idOf(items[end-1]))
		if err != nil {
			return data.Paged[T]{}, err
		}
		out.Next = next
	}
	return out, nil
}

// compareIDs orders two ids as strings.
func compareIDs(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// reviewCloneThread returns a copy of t that shares no slice with the store.
func reviewCloneThread(t data.Thread) data.Thread {
	t.Anchor.Section = slices.Clone(t.Anchor.Section)
	return t
}

// reviewCloneSuggestion returns a copy of s that shares no slice, pointer, or
// string pointer with the store.
func reviewCloneSuggestion(s data.Suggestion) data.Suggestion {
	s.Anchor.Section = slices.Clone(s.Anchor.Section)
	s.PendingFix = reviewCloneFix(s.PendingFix)
	return s
}

// reviewCloneFix returns a deep copy of f: the struct and the strings its
// pointer fields name. A nil f gives nil.
func reviewCloneFix(f *data.WordingFix) *data.WordingFix {
	if f == nil {
		return nil
	}
	out := *f
	out.Title = reviewCopyString(f.Title)
	out.Replacement = reviewCopyString(f.Replacement)
	out.Reason = reviewCopyString(f.Reason)
	return &out
}

// reviewCopyString returns a pointer to a copy of the string p names; nil for nil.
func reviewCopyString(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// NoteStewardAction appends a steward action to the suggestion's list. ErrNotFound if the suggestion does not
// exist; ErrInvalid for an empty kind.
func (s *Store) NoteStewardAction(ctx context.Context, id string, a data.StewardAction) error {
	if err := docCheck(ctx, "note steward action"); err != nil {
		return err
	}
	if a.Kind == "" {
		return fmt.Errorf("note steward action %q: empty kind: %w", id, data.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sug, ok := s.review.suggestions[id]
	if !ok {
		return fmt.Errorf("note steward action %q: %w", id, data.ErrNotFound)
	}
	sug.StewardActions = append(slices.Clone(sug.StewardActions), a)
	s.review.suggestions[id] = sug
	return nil
}

// AllSuggestions returns copies of every suggestion in the store, by id. It is for the notify job, which finds
// the events of suggestions whose supporters, commenters, or author are to be told (M2-24).
func (s *Store) AllSuggestions(ctx context.Context) ([]data.Suggestion, error) {
	if err := docCheck(ctx, "all suggestions"); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]data.Suggestion, 0, len(s.review.suggestions))
	for _, x := range s.review.suggestions {
		out = append(out, reviewCloneSuggestion(x))
	}
	slices.SortFunc(out, func(a, b data.Suggestion) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// AllComments returns copies of every comment in the store, by id, for the signed-in person's own list of
// items (M2-24): the caller keeps only those whose author key is theirs.
func (s *Store) AllComments(ctx context.Context) ([]data.Comment, error) {
	if err := docCheck(ctx, "all comments"); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []data.Comment
	for _, list := range s.review.comments {
		out = append(out, slices.Clone(list)...)
	}
	slices.SortFunc(out, func(a, b data.Comment) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
