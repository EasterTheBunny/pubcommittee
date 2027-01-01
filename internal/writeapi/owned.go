package writeapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// maxOwnedRefs is the most item refs one ownership call takes.
const maxOwnedRefs = 100

// listOwned answers which of the given comments, threads, and suggested edits
// the signed-in person wrote (operator 2026-11-28), so a page can show
// author-only controls to the author alone. It reads only the author key the
// item already holds, stores nothing, and answers only for the session's
// account: an item that is not the caller's, or does not exist, is absent, so
// the answer says nothing about anyone else's items. The response is never
// cached (writeJSON sets no-store).
func (s *Server) listOwned(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.OwnedInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if len(in.Items) > maxOwnedRefs {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "at most 100 items", "")
		return
	}
	out := apiv1.OwnedAnswer{Items: make([]apiv1.OwnedRef, 0, len(in.Items))}
	withdrawable := []apiv1.OwnedRef{}
	pending := []apiv1.OwnedRef{}
	for _, ref := range in.Items {
		if !itemIDPattern.MatchString(ref.Id) {
			writeProblem(w, http.StatusBadRequest, typeInvalid, "an item id is not valid", "")
			return
		}
		mine, free, err := s.ownedItem(r.Context(), p, ref)
		if err != nil {
			s.reply(w, r, "", nil, err)
			return
		}
		if mine {
			out.Items = append(out.Items, ref)
		}
		if free {
			withdrawable = append(withdrawable, ref)
		}
		if s.waitsForAuthor(r.Context(), mine, ref) {
			pending = append(pending, ref)
		}
	}
	out.Withdrawable = &withdrawable
	out.WordingFixPending = &pending
	writeJSON(w, http.StatusOK, out)
}

// waitsForAuthor reports whether the item is the caller's suggested edit with a wording fix to decide on.
func (s *Server) waitsForAuthor(ctx context.Context, mine bool, ref apiv1.OwnedRef) bool {
	return mine && ref.Kind == apiv1.OwnedRefKindSuggestion && s.fixPending(ctx, ref.Id)
}

// fixPending reports whether a steward's wording fix waits for the suggested edit's author.
func (s *Server) fixPending(ctx context.Context, id string) bool {
	x, err := s.review.Reader.GetSuggestion(ctx, id)
	return err == nil && x.StewardReview == data.StewardWordingFixPending && x.PendingFix != nil
}

// ownedItem answers whether the caller wrote the item and, for a suggested edit, whether the author may still
// withdraw it: only their own support and comments are on it (M2-22).
func (s *Server) ownedItem(ctx context.Context, p Principal, ref apiv1.OwnedRef) (mine, withdrawable bool, err error) {
	mine, err = s.ownsItem(ctx, p, ref)
	if err != nil || !mine || ref.Kind != apiv1.OwnedRefKindSuggestion {
		return mine, false, err
	}
	x, err := s.review.Reader.GetSuggestion(ctx, ref.Id)
	if err == nil {
		err = s.requireOnlyOwnActivity(ctx, p, x)
	}
	if isRefusal(err, http.StatusConflict) {
		return mine, false, nil
	}
	return mine, err == nil, err
}

// isRefusal reports whether err is a refusal with that status.
func isRefusal(err error, status int) bool {
	var ref refusal
	return errors.As(err, &ref) && ref.status == status
}

// ownsItem reports whether the caller wrote the item; a missing item is not
// the caller's.
func (s *Server) ownsItem(ctx context.Context, p Principal, ref apiv1.OwnedRef) (bool, error) {
	var key data.Keyed
	var err error
	switch ref.Kind {
	case apiv1.OwnedRefKindComment:
		var c data.Comment
		c, err = s.review.Reader.GetComment(ctx, ref.Id)
		key = c.AuthorKey
	case apiv1.OwnedRefKindThread:
		var t data.Thread
		t, err = s.review.Reader.GetThread(ctx, ref.Id)
		key = t.AuthorKey
	case apiv1.OwnedRefKindSuggestion:
		var x data.Suggestion
		x, err = s.review.Reader.GetSuggestion(ctx, ref.Id)
		key = x.AuthorKey
	default:
		return false, refuseInvalid("an item kind is not valid")
	}
	if errors.Is(err, data.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("owned item: %w", err)
	}
	return s.isAuthor(ctx, p.Account.ID, key)
}
