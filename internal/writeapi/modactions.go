package writeapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// The undo windows of a moderator's own actions (M2-24, design/09 § Moderation): a removed comment (or thread)
// within 24 hours, a removed suggested edit within 7 days, a suspension within 6 months.
const (
	undoCommentWindow    = 24 * time.Hour
	undoSuggestionWindow = 7 * 24 * time.Hour
	undoSuspensionMonths = 6
	actionListLimit      = 50
)

// undoDeadline is when the window of an action closes; ok is false for an action that cannot be undone.
func undoDeadline(a write.ModAction) (time.Time, bool) {
	switch a.Kind {
	case write.ModSuspension:
		return a.At.AddDate(0, undoSuspensionMonths, 0), true
	case write.ModRemoval:
		if kind, _, err := parseTarget(a.Target); err == nil && kind == kindSuggestion {
			return a.At.Add(undoSuggestionWindow), true
		}
		return a.At.Add(undoCommentWindow), true
	case write.ModDismissal, write.ModStewardNote:
		return time.Time{}, false
	}
	return time.Time{}, false
}

// recordAction keeps the moderator's own action in their private history. Without the store it does nothing.
func (s *Server) recordAction(ctx context.Context, p Principal, kind write.ModActionKind, target, rule string) error {
	if s.mod.Actions == nil {
		return nil
	}
	key, err := s.authorKey(ctx, p.Account.ID, write.CurrentKeyVer)
	if err != nil {
		return err
	}
	id, err := itemID("m")
	if err != nil {
		return err
	}
	a := write.ModAction{ID: id, ActorKey: key, Kind: kind, Target: target, Rule: rule, At: s.now().UTC()}
	if err := s.mod.Actions.Record(ctx, a); err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	return nil
}

// listActions answers the moderator's own actions, newest first, with whether each can still be undone.
func (s *Server) listActions(w http.ResponseWriter, r *http.Request, p Principal) {
	if _, err := s.grantFor(r.Context(), p.Account.ID, write.RoleModerator, ""); err != nil {
		s.failWith(w, r, err)
		return
	}
	limit, err := actionLimit(r)
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	key, err := s.authorKey(r.Context(), p.Account.ID, write.CurrentKeyVer)
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	got, err := s.mod.Actions.ListByActor(r.Context(), key, limit)
	if err != nil {
		s.failWith(w, r, fmt.Errorf("list moderator actions: %w", err))
		return
	}
	now := s.now()
	out := apiv1.ModeratorActionPage{Items: make([]apiv1.ModeratorAction, 0, len(got))}
	for _, a := range got {
		// The author record of a steward note is kept for the flag rule only; it is not a moderator action.
		if a.Kind != write.ModStewardNote {
			out.Items = append(out.Items, actionOut(a, now))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// actionLimit reads the limit of the history list.
func actionLimit(r *http.Request) (int, error) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return actionListLimit, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > flagPageMax {
		return 0, refuseInvalid("limit is not 1 to 100")
	}
	return n, nil
}

// actionOut maps a stored action to its contract form at time now.
func actionOut(a write.ModAction, now time.Time) apiv1.ModeratorAction {
	item := apiv1.ModeratorAction{
		Id: a.ID, Kind: apiv1.ModeratorActionKind(a.Kind), Target: a.Target, Rule: a.Rule, At: a.At,
		Undone: !a.UndoneAt.IsZero(),
	}
	if until, ok := undoDeadline(a); ok {
		item.UndoUntil = &until
		item.Undoable = !item.Undone && now.Before(until)
	}
	return item
}

// undoAction undoes one of the caller's own actions inside its window. The reason is required and goes to the
// public log like the action did.
func (s *Server) undoAction(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.UndoInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	e, err := s.undo(r.Context(), p, r.PathValue("id"), in)
	s.replyLog(w, r, e, err)
}

func (s *Server) undo(ctx context.Context, p Principal, id string, in apiv1.UndoInput) (data.LogEntry, error) {
	reason, err := s.moderationInput(ctx, p, "undo", &in.Reason)
	if err != nil {
		return data.LogEntry{}, err
	}
	if reason == "" {
		return data.LogEntry{}, refuseInvalid("a reason of 1 to 500 characters is required")
	}
	a, err := s.ownAction(ctx, p, id)
	if err != nil {
		return data.LogEntry{}, err
	}
	if err := s.checkUndoable(a); err != nil {
		return data.LogEntry{}, err
	}
	item, g, err := s.moderatedItem(ctx, p, a.Target)
	if err != nil {
		return data.LogEntry{}, err
	}
	verb, action, err := s.reverse(ctx, a, item)
	if err != nil {
		return data.LogEntry{}, err
	}
	e, err := s.logAction(ctx, g, action, item.target(), a.Rule, publicText(verb, a.Rule, reason))
	if err != nil {
		return data.LogEntry{}, err
	}
	if err := s.mod.Actions.MarkUndone(ctx, a.ID, s.now().UTC()); err != nil {
		return e, fmt.Errorf("mark undone: %w", err)
	}
	return e, nil
}

// reverse undoes the action's effect and returns the words and the name its log entry uses.
func (s *Server) reverse(ctx context.Context, a write.ModAction, item reviewItem) (verb, action string, err error) {
	if a.Kind == write.ModSuspension {
		return "suspension lifted", "undo-suspend", s.liftSuspension(ctx, item)
	}
	return "removal undone", "undo-remove", s.restoreItem(ctx, item)
}

// ownAction finds the action; one that is not the caller's is the same 404 as one that does not exist.
func (s *Server) ownAction(ctx context.Context, p Principal, id string) (write.ModAction, error) {
	if !itemIDPattern.MatchString(id) {
		return write.ModAction{}, refuseNotFound()
	}
	a, err := s.mod.Actions.Get(ctx, id)
	if err != nil {
		return write.ModAction{}, fmt.Errorf("get moderator action: %w", err)
	}
	key, err := s.authorKey(ctx, p.Account.ID, a.ActorKey.Version)
	if err != nil {
		return write.ModAction{}, err
	}
	if key != a.ActorKey {
		return write.ModAction{}, refuseNotFound()
	}
	return a, nil
}

// checkUndoable refuses with a clear message after the window, for a dismissal, and for an action already undone.
func (s *Server) checkUndoable(a write.ModAction) error {
	if !a.UndoneAt.IsZero() {
		return refuseConflict("this action was already undone")
	}
	until, ok := undoDeadline(a)
	if !ok {
		return refuseConflict("a dismissal cannot be undone, and restoring an item does not reopen its flags")
	}
	if !s.now().Before(until) {
		closed := until.UTC().Format(time.DateOnly)
		return refuseConflict("the window to undo this " + string(a.Kind) + " closed on " + closed + ": " +
			undoWindowWords(a))
	}
	return nil
}

func undoWindowWords(a write.ModAction) string {
	if a.Kind == write.ModSuspension {
		return "a suspension can be lifted within 6 months"
	}
	if kind, _, err := parseTarget(a.Target); err == nil && kind == kindSuggestion {
		return "a removed suggested edit can be restored within 7 days"
	}
	return "a removed comment can be restored within 24 hours"
}

// restoreItem makes a removed item visible again. Its flags stay as they were resolved.
func (s *Server) restoreItem(ctx context.Context, item reviewItem) error {
	if item.state != data.ModerationRemoved {
		return refuseConflict("the item is not removed now, so there is nothing to restore")
	}
	it := s.review.Items
	switch item.kind {
	case kindComment:
		return wrapRestore(it.SetCommentState(ctx, item.id, data.ModerationVisible))
	case kindSuggestion:
		return wrapRestore(it.SetSuggestionState(ctx, item.id, data.ModerationVisible))
	case kindStewardNote:
		return wrapRestore(s.mod.Log.SetNoteRemoved(ctx, item.id, false))
	}
	first, err := s.review.Reader.ListComments(ctx, item.id, data.Page{Limit: 1})
	if err != nil {
		return fmt.Errorf("thread root: %w", err)
	}
	if len(first.Items) > 0 {
		if err := it.SetCommentState(ctx, first.Items[0].ID, data.ModerationVisible); err != nil {
			return wrapRestore(err)
		}
	}
	return wrapRestore(it.SetThreadState(ctx, item.id, data.ModerationVisible))
}

func wrapRestore(err error) error {
	if err != nil {
		return fmt.Errorf("restore item: %w", err)
	}
	return nil
}

// liftSuspension makes the writer of the item active again.
func (s *Server) liftSuspension(ctx context.Context, item reviewItem) error {
	acct, err := s.writerOf(ctx, item.author)
	if err != nil {
		return err
	}
	if acct.Status != write.AccountSuspended {
		return refuseConflict("the writer of this item is not suspended now")
	}
	status := write.AccountActive
	_, err = s.ports.Accounts.Update(ctx, acct.ID, write.AccountUpdate{Status: &status})
	if err != nil && !errors.Is(err, data.ErrNotFound) {
		return fmt.Errorf("lift suspension: %w", err)
	}
	return nil
}
