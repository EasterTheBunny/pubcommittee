package writeapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// suggestionThreadPrefix starts the id of a suggested edit's own comment
// thread: the thread id is this prefix and the suggestion id, so a page finds
// the thread without a lookup, and one suggestion has at most one thread.
const suggestionThreadPrefix = "ts-"

// commentOnSuggestion adds a comment to the suggested edit's own thread. The
// first comment creates the thread (design/03 § Suggested edits, operator
// 2026-11-28); the thread is open to every invited reviewer and its comments
// show on the suggestion and thread pages, never in the bill view.
func (s *Server) commentOnSuggestion(w http.ResponseWriter, r *http.Request, p Principal) {
	id := r.PathValue("id")
	if !itemIDPattern.MatchString(id) {
		s.reply(w, r, "", nil, refuseNotFound())
		return
	}
	var in apiv1.CommentInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	out, err := s.newSuggestionComment(r.Context(), p, id, in)
	s.reply(w, r, out.Address, out, err)
}

func (s *Server) newSuggestionComment(
	ctx context.Context, p Principal, suggestionID string, in apiv1.CommentInput,
) (apiv1.Comment, error) {
	body := strings.TrimSpace(in.Body)
	if !validBody(body) {
		return apiv1.Comment{}, refuseInvalid("body must be 1 to 4000 characters")
	}
	x, err := s.review.Reader.GetSuggestion(ctx, suggestionID)
	if err != nil {
		return apiv1.Comment{}, fmt.Errorf("comment suggestion: %w", err)
	}
	if x.State != "" && x.State != data.ModerationVisible {
		return apiv1.Comment{}, refuseConflict("this suggested edit cannot take comments")
	}
	bill := x.Anchor.Version.Bill
	if err := s.checkOpen(ctx, bill); err != nil {
		return apiv1.Comment{}, err
	}
	who, err := s.authorshipFor(ctx, p.Account.ID, bill)
	if err != nil {
		return apiv1.Comment{}, err
	}
	cid, err := itemID("c")
	if err != nil {
		return apiv1.Comment{}, err
	}
	if err := s.noteReviewer(ctx, p.Account.ID, bill); err != nil {
		return apiv1.Comment{}, err
	}
	now := s.now().UTC()
	tid := suggestionThreadPrefix + x.ID
	c := data.Comment{
		ID: cid, ThreadID: tid, AuthorPseudonym: who.pseudonym, AuthorKey: who.key, Body: body,
		Day: now.Truncate(day), State: data.ModerationVisible, Meta: userMeta(now, data.ContentUser),
	}
	if err := s.storeSuggestionComment(ctx, x, tid, who, c, now); err != nil {
		return apiv1.Comment{}, err
	}
	return review.Comment(c, now), nil
}

// storeSuggestionComment appends to the suggestion's thread, creating the
// thread with this comment as its root when there is none. Two first
// comments at once: the loser finds the thread exists and appends.
func (s *Server) storeSuggestionComment(
	ctx context.Context, x data.Suggestion, tid string, who authorship, c data.Comment, now time.Time,
) error {
	t, err := s.review.Reader.GetThread(ctx, tid)
	switch {
	case err == nil:
		if t.State != "" && t.State != data.ModerationVisible {
			return refuseConflict("this thread cannot take comments")
		}
	case errors.Is(err, data.ErrNotFound):
		nt := data.Thread{
			ID: tid, Anchor: x.Anchor, AuthorPseudonym: who.pseudonym, AuthorKey: who.key, Day: now.Truncate(day),
			State: data.ModerationVisible, Meta: userMeta(now, data.ContentPlatform), SuggestionID: x.ID,
		}
		err = s.review.Items.CreateThread(ctx, nt, c)
		if err == nil {
			return nil
		}
		if !errors.Is(err, data.ErrConflict) {
			return fmt.Errorf("create suggestion thread: %w", err)
		}
	default:
		return fmt.Errorf("get suggestion thread: %w", err)
	}
	if err := s.review.Items.AddComment(ctx, c); err != nil {
		return fmt.Errorf("add suggestion comment: %w", err)
	}
	return nil
}
