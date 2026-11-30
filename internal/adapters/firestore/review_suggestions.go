package firestore

import (
	"context"
	"fmt"
	"slices"
	"strings"

	fs "cloud.google.com/go/firestore"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// CreateSuggestion stores a suggestion as revision 1. ErrConflict if the id
// exists; ErrInvalid for a bad anchor or empty id (an empty replacement is a deletion).
func (s *Store) CreateSuggestion(ctx context.Context, sug data.Suggestion) error {
	if err := reviewValidateSuggestion(sug); err != nil {
		return err
	}
	sug.Anchor.Section = slices.Clone(sug.Anchor.Section)
	sug.PendingFix = reviewCloneFix(sug.PendingFix)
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
	sf, err := suggestionFields(sug)
	if err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	rf, err := revisionFields(rev)
	if err != nil {
		return fmt.Errorf("create suggestion %q: %w", sug.ID, err)
	}
	sref, rref := s.doc(colSuggestions, docID(sug.ID)), s.doc(colRevisions, revisionID(sug.ID, reviewFirstRevision))
	err = s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		found, err := exists(tx, sref)
		if err != nil {
			return err
		}
		if found {
			return fmt.Errorf("suggestion %q: %w", sug.ID, data.ErrConflict)
		}
		if err := tx.Create(sref, sf); err != nil {
			return fmt.Errorf("write suggestion: %w", err)
		}
		if err := tx.Create(rref, rf); err != nil {
			return fmt.Errorf("write revision: %w", err)
		}
		return nil
	})
	if err != nil {
		return mapErr(fmt.Sprintf("create suggestion %q", sug.ID), err)
	}
	return nil
}

// revisionFields returns the stored fields of a revision next to its body.
func revisionFields(r data.SuggestionRevision) (map[string]any, error) {
	return encode(r, map[string]any{"suggestion_id": r.SuggestionID, "revision": r.Revision})
}

// reviewValidateSuggestion checks the input of CreateSuggestion.
func reviewValidateSuggestion(sug data.Suggestion) error {
	if sug.ID == "" {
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
// the suggestion does not exist.
func (s *Store) ReviseSuggestion(ctx context.Context, rev data.SuggestionRevision) error {
	rf, err := revisionFields(rev)
	if err != nil {
		return fmt.Errorf("revise suggestion %q: %w", rev.SuggestionID, err)
	}
	sref := s.doc(colSuggestions, docID(rev.SuggestionID))
	rref := s.doc(colRevisions, revisionID(rev.SuggestionID, rev.Revision))
	err = s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		var sg data.Suggestion
		if err := getInTx(tx, sref, &sg); err != nil {
			return err
		}
		if rev.Revision != sg.Revision+1 {
			return fmt.Errorf("revision %d after %d: %w", rev.Revision, sg.Revision, data.ErrConflict)
		}
		sg.Title = rev.Title
		sg.Replacement = rev.Replacement
		sg.Reason = rev.Reason
		sg.Revision = rev.Revision
		sg.Edited = sg.Edited || rev.Supported
		up, err := bodyUpdate(sg)
		if err != nil {
			return err
		}
		if err := tx.Create(rref, rf); err != nil {
			return fmt.Errorf("write revision: %w", err)
		}
		if err := tx.Update(sref, up); err != nil {
			return fmt.Errorf("write suggestion: %w", err)
		}
		return nil
	})
	if err != nil {
		return mapErr(fmt.Sprintf("revise suggestion %q", rev.SuggestionID), err)
	}
	return nil
}

// modifySuggestion applies change to the suggestion id inside a transaction.
func (s *Store) modifySuggestion(ctx context.Context, op, id string, change func(*data.Suggestion) error) error {
	return modify(ctx, s, op+" "+id, s.doc(colSuggestions, docID(id)), change)
}

// SetSuggestionStatus sets the steward status. combinedInto is required, and
// must name an existing other suggestion, for SuggestionCombined, and must be
// empty otherwise; else ErrInvalid. ErrNotFound if the suggestion does not exist.
func (s *Store) SetSuggestionStatus(
	ctx context.Context, id string, st data.SuggestionStatus, combinedInto string,
) error {
	if err := reviewValidateStatus(id, st, combinedInto); err != nil {
		return err
	}
	ref := s.doc(colSuggestions, docID(id))
	err := s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		var sg data.Suggestion
		if err := getInTx(tx, ref, &sg); err != nil {
			return err
		}
		if st == data.SuggestionCombined {
			found, err := exists(tx, s.doc(colSuggestions, docID(combinedInto)))
			if err != nil {
				return err
			}
			if !found || combinedInto == id {
				return fmt.Errorf("combined into %q: %w", combinedInto, data.ErrInvalid)
			}
		}
		sg.Status = st
		sg.CombinedInto = combinedInto
		up, err := bodyUpdate(sg)
		if err != nil {
			return err
		}
		if err := tx.Update(ref, up); err != nil {
			return fmt.Errorf("write suggestion: %w", err)
		}
		return nil
	})
	if err != nil {
		return mapErr(fmt.Sprintf("set suggestion status %q", id), err)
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
	if st == "" {
		return fmt.Errorf("set suggestion state %q: empty state: %w", id, data.ErrInvalid)
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set suggestion state %q: %w", id, err)
	}
	return s.modifySuggestion(ctx, "set suggestion state", id, func(sg *data.Suggestion) error {
		sg.State = st
		return nil
	})
}

// SetStale sets or clears the stale state; ErrNotFound if the suggestion does not exist.
func (s *Store) SetStale(ctx context.Context, id string, stale bool) error {
	return s.modifySuggestion(ctx, "set stale", id, func(sg *data.Suggestion) error {
		sg.Stale = stale
		return nil
	})
}

// SetThreadState sets a thread's moderation state. ErrNotFound if the thread
// does not exist; ErrInvalid for an empty, withdrawn, or unknown state.
func (s *Store) SetThreadState(ctx context.Context, threadID string, st data.ModerationState) error {
	if st == "" || st == data.ModerationWithdrawn {
		return fmt.Errorf("set thread state %q: state %q: %w", threadID, st, data.ErrInvalid)
	}
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set thread state %q: %w", threadID, err)
	}
	return modify(ctx, s, "set thread state "+threadID, s.doc(colThreads, docID(threadID)),
		func(t *data.Thread) error {
			t.State = st
			return nil
		})
}

// SetStewardReview sets the steward review value and the pending wording fix.
// fix must be non-nil exactly when r is wording-fix-pending, and nil otherwise
// (it clears the pending fix); a non-nil fix needs a BaseRevision of at least 1
// and at least one of Title, Replacement, or Reason. ErrInvalid otherwise.
// ErrNotFound if the suggestion does not exist.
func (s *Store) SetStewardReview(ctx context.Context, id string, r data.StewardReview, fix *data.WordingFix) error {
	if err := reviewValidateSteward(id, r, fix); err != nil {
		return err
	}
	return s.modifySuggestion(ctx, "set steward review", id, func(sg *data.Suggestion) error {
		sg.StewardReview = r
		sg.PendingFix = reviewCloneFix(fix)
		return nil
	})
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
	if err := a.Validate(); err != nil {
		return fmt.Errorf("set anchor %q: %w", id, err)
	}
	a.Section = slices.Clone(a.Section)
	return modifyFields(ctx, s, "set anchor "+id, s.doc(colSuggestions, docID(id)),
		func(sg *data.Suggestion) ([]fs.Update, error) {
			sg.Anchor = a
			sg.Stale = false
			return []fs.Update{{Path: fieldVersionKey, Value: a.Version.String()}}, nil
		})
}

// NoteStewardAction appends a steward action to the suggestion's list. ErrNotFound if the suggestion does not
// exist; ErrInvalid for an empty kind.
func (s *Store) NoteStewardAction(ctx context.Context, id string, a data.StewardAction) error {
	if a.Kind == "" {
		return fmt.Errorf("note steward action %q: empty kind: %w", id, data.ErrInvalid)
	}
	return s.modifySuggestion(ctx, "note steward action", id, func(sg *data.Suggestion) error {
		sg.StewardActions = append(slices.Clone(sg.StewardActions), a)
		return nil
	})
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

// reviewCloneFix returns a copy of f that shares no pointer with the input; nil stays nil.
func reviewCloneFix(f *data.WordingFix) *data.WordingFix {
	if f == nil {
		return nil
	}
	out := *f
	out.Title = cloneString(f.Title)
	out.Replacement = cloneString(f.Replacement)
	out.Reason = cloneString(f.Reason)
	return &out
}

// cloneString returns a new pointer to a copy of the string p points to; nil stays nil.
func cloneString(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// allDocs decodes every document of col in pages of allPage, in document id order.
func allDocs[T any](ctx context.Context, s *Store, col string) ([]T, error) {
	var out []T
	var last *fs.DocumentSnapshot
	for {
		q := s.client.Collection(col).OrderBy(fs.DocumentID, fs.Asc).Limit(allPage)
		if last != nil {
			q = q.StartAfter(last)
		}
		snaps, err := q.Documents(ctx).GetAll()
		if err != nil {
			return nil, mapErr("read all "+col, err)
		}
		for _, snap := range snaps {
			var v T
			if err := decode(snap, &v); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		if len(snaps) < allPage {
			return out, nil
		}
		last = snaps[len(snaps)-1]
	}
}

// AllSuggestions returns every suggestion in the store, by id, at its latest revision. It is for the notify job,
// which finds the events of suggestions whose supporters, commenters, or author are to be told (M2-24).
func (s *Store) AllSuggestions(ctx context.Context) ([]data.Suggestion, error) {
	out, err := allDocs[data.Suggestion](ctx, s, colSuggestions)
	if err != nil {
		return nil, fmt.Errorf("all suggestions: %w", err)
	}
	if out == nil {
		out = []data.Suggestion{}
	}
	slices.SortFunc(out, func(a, b data.Suggestion) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// AllComments returns every comment in the store, by id, for the signed-in person's own list of items (M2-24):
// the caller keeps only those whose author key is theirs.
func (s *Store) AllComments(ctx context.Context) ([]data.Comment, error) {
	out, err := allDocs[data.Comment](ctx, s, colComments)
	if err != nil {
		return nil, fmt.Errorf("all comments: %w", err)
	}
	slices.SortFunc(out, func(a, b data.Comment) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
