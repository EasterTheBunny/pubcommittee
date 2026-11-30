package writeapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// stewardAct is a single-person steward action on a suggested edit. It answers
// with the public log entry, attributed to the steward's public role id; the
// entry never repeats the suggestion's or the fix's words. Official text is
// never touched.
func (s *Server) stewardAct(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.StewardActionInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	e, err := s.steward(r.Context(), p, r.PathValue("id"), in)
	s.replyLog(w, r, e, err)
}

func (s *Server) steward(
	ctx context.Context, p Principal, id string, in apiv1.StewardActionInput,
) (data.LogEntry, error) {
	x, g, err := s.stewardTarget(ctx, p, id)
	if err != nil {
		return data.LogEntry{}, err
	}
	// While a wording fix waits for the author, no other steward action is taken: the fix would change the words
	// that action is about (M2-26). Every steward action is refused with the same plain reason.
	if x.StewardReview == data.StewardWordingFixPending {
		return data.LogEntry{}, refuseConflict(StewardFixPendingMessage)
	}
	note, err := cleanNote(in.Note)
	if err != nil {
		return data.LogEntry{}, err
	}
	text, apply, err := s.planSteward(ctx, x, in)
	if err != nil {
		return data.LogEntry{}, err
	}
	// The entry's id holds the steward, and the number of actions the suggested edit has had, so two stewards
	// acting on one day, and one steward offering again after a rejection, each have an entry of their own (M2-26).
	act := fmt.Sprintf("%s#%d", in.Action, len(x.StewardActions))
	e, err := s.logActionNote(ctx, g, logKindSteward, act, "suggestion/"+x.ID, "", text, note)
	if err != nil {
		return data.LogEntry{}, err
	}
	if err := s.keepNoteAuthor(ctx, p, e); err != nil {
		return e, err
	}
	if err := apply(); err != nil {
		return e, err
	}
	// The author is told of each steward action (M2-24): the kind and the day, never the wording.
	did := data.StewardAction{Kind: stewardKind(in.Action), Day: s.now().UTC().Truncate(day)}
	return e, wrapSteward(s.review.Items.NoteStewardAction(ctx, x.ID, did))
}

// StewardFixPendingMessage is the reason every steward action is refused with while a wording fix waits for the
// author's decision (M2-26). The web app shows the same words.
const StewardFixPendingMessage = "A steward's wording fix is waiting for the author's decision. " +
	"Steward actions on this suggested edit resume once the author accepts or rejects it."

// maxNoteRunes is the longest public steward note (M2-25).
const maxNoteRunes = 500

// cleanNote trims the optional steward note and refuses one over 500 characters; empty is allowed.
func cleanNote(in *string) (string, error) {
	if in == nil {
		return "", nil
	}
	n := strings.TrimSpace(*in)
	if utf8.RuneCountInString(n) > maxNoteRunes {
		return "", refuseInvalid("the steward note is longer than 500 characters")
	}
	return n, nil
}

// keepNoteAuthor keeps who wrote the entry's note, as the key only, so the writer of a note cannot flag it. An
// entry with no note keeps nothing; without the action store nothing is kept. A replay of the same action is
// already kept.
func (s *Server) keepNoteAuthor(ctx context.Context, p Principal, e data.LogEntry) error {
	if e.Note == "" || s.mod.Actions == nil {
		return nil
	}
	key, err := s.authorKey(ctx, p.Account.ID, write.CurrentKeyVer)
	if err != nil {
		return err
	}
	a := write.ModAction{
		ID: e.ID, ActorKey: key, Kind: write.ModStewardNote, Target: kindStewardNote + "/" + e.ID,
		Rule: kindStewardNote, At: s.now().UTC(),
	}
	if err := s.mod.Actions.Record(ctx, a); err != nil && !errors.Is(err, data.ErrConflict) {
		return fmt.Errorf("keep note author: %w", err)
	}
	return nil
}

// stewardKind names a steward action as the suggestion's list of actions holds it.
func stewardKind(a apiv1.StewardActionInputAction) string {
	switch a {
	case apiv1.OfferWordingFix:
		return data.StewardActWordingFix
	case apiv1.ReAnchor:
		return data.StewardActReAnchored
	case apiv1.FlagChanged:
		return data.StewardActFlagStale
	case apiv1.MarkWellFormed:
	}
	return data.StewardActWellFormed
}

// stewardTarget checks the caller stewards, finds the suggestion, and checks
// the caller's grant covers its bill's jurisdiction and that it takes actions.
func (s *Server) stewardTarget(ctx context.Context, p Principal, id string) (data.Suggestion, write.RoleGrant, error) {
	none := write.RoleGrant{}
	if _, err := s.grantFor(ctx, p.Account.ID, write.RoleSteward, ""); err != nil {
		return data.Suggestion{}, none, err
	}
	if !itemIDPattern.MatchString(id) {
		return data.Suggestion{}, none, refuseNotFound()
	}
	x, err := s.review.Reader.GetSuggestion(ctx, id)
	if err != nil {
		return data.Suggestion{}, none, fmt.Errorf("get suggestion: %w", err)
	}
	g, err := s.grantFor(ctx, p.Account.ID, write.RoleSteward, x.Anchor.Version.Bill.Jurisdiction)
	if err != nil {
		return data.Suggestion{}, none, err
	}
	if (x.State != "" && x.State != data.ModerationVisible) || x.Status != data.SuggestionOpen {
		return data.Suggestion{}, none, refuseConflict("this suggested edit takes no steward action")
	}
	return x, g, nil
}

// planSteward checks an action and returns its public text and its effect.
func (s *Server) planSteward(
	ctx context.Context, x data.Suggestion, in apiv1.StewardActionInput,
) (string, func() error, error) {
	switch in.Action {
	case apiv1.MarkWellFormed:
		return s.planWellFormed(ctx, x)
	case apiv1.OfferWordingFix:
		return s.planWordingFix(ctx, x, in.WordingFix)
	case apiv1.ReAnchor:
		return s.planReAnchor(ctx, x, in.Anchor)
	case apiv1.FlagChanged:
		text, apply := s.planFlagChanged(ctx, x)
		return text, apply, nil
	}
	return "", nil, refuseInvalid("action is not a steward action")
}

func (s *Server) planWellFormed(ctx context.Context, x data.Suggestion) (string, func() error, error) {
	return "marked well formed", func() error {
		return wrapSteward(s.review.Items.SetStewardReview(ctx, x.ID, data.StewardWellFormed, nil))
	}, nil
}

func (s *Server) planFlagChanged(ctx context.Context, x data.Suggestion) (string, func() error) {
	return "flagged: the meaning of the anchored text changed", func() error {
		return wrapSteward(s.review.Items.SetStale(ctx, x.ID, true))
	}
}

// planWordingFix checks the proposed wording and plans storing it as pending.
// The suggestion changes only when the author accepts.
func (s *Server) planWordingFix(
	ctx context.Context, x data.Suggestion, in *apiv1.WordingFixInput,
) (string, func() error, error) {
	if in == nil || (in.Title == nil && in.Replacement == nil && in.Reason == nil) {
		return "", nil, refuseInvalid("wording_fix needs at least one field")
	}
	fix := data.WordingFix{BaseRevision: x.Revision, Day: s.now().UTC().Truncate(day)}
	if in.Title != nil {
		fix.Title = trimmed(*in.Title)
	}
	if in.Reason != nil {
		fix.Reason = trimmed(*in.Reason)
	}
	fix.Replacement = in.Replacement
	t, rp, re := mergeFix(x.Title, x.Replacement, x.Reason, fix)
	if !validSuggestionText(t, rp, re) {
		return "", nil, refuseInvalid("the wording is empty or too long")
	}
	return "offered a wording fix to the author", func() error {
		return wrapSteward(s.review.Items.SetStewardReview(ctx, x.ID, data.StewardWordingFixPending, &fix))
	}, nil
}

func trimmed(v string) *string {
	t := strings.TrimSpace(v)
	return &t
}

// mergeFix returns the title, replacement, and reason after the fix.
func mergeFix(title, replacement, reason string, fix data.WordingFix) (string, string, string) {
	if fix.Title != nil {
		title = *fix.Title
	}
	if fix.Replacement != nil {
		replacement = *fix.Replacement
	}
	if fix.Reason != nil {
		reason = *fix.Reason
	}
	return title, replacement, reason
}

// planReAnchor moves a suggestion to another anchor in the same bill. The id
// stays, so support and revisions stay with it.
func (s *Server) planReAnchor(
	ctx context.Context, x data.Suggestion, in *apiv1.AnchorInput,
) (string, func() error, error) {
	if in == nil {
		return "", nil, refuseInvalid("re-anchor needs an anchor")
	}
	ra, err := s.resolveAnchor(ctx, *in)
	if err != nil {
		return "", nil, err
	}
	old := x.Anchor
	if ra.bill != old.Version.Bill {
		return "", nil, refuseInvalid("the new anchor is in another bill")
	}
	if old.Version == ra.anchor.Version && slices.Equal(old.Section, ra.anchor.Section) &&
		old.From == ra.anchor.From && old.To == ra.anchor.To {
		return "", nil, refuseConflict("the suggested edit is already at this anchor")
	}
	text := fmt.Sprintf("re-anchored to version %s section %s lines %d-%d",
		ra.anchor.Version.Version, strings.Join(ra.anchor.Section, "."), ra.anchor.From, ra.anchor.To)
	return text, func() error {
		return wrapSteward(s.review.Items.SetAnchor(ctx, x.ID, ra.anchor))
	}, nil
}

func wrapSteward(err error) error {
	if err != nil {
		return fmt.Errorf("steward action: %w", err)
	}
	return nil
}

// pendingFixOf is the wording fix a steward offered, as it would read after the author accepts it, for the
// author only: anyone else, and the author with no pending fix, gets 404 (M2-24). The wording goes to nobody
// before the author decides.
func (s *Server) pendingFixOf(ctx context.Context, p Principal, id string) (apiv1.WordingFix, error) {
	x, err := s.ownSuggestion(ctx, p, id)
	if err != nil {
		return apiv1.WordingFix{}, err
	}
	if x.StewardReview != data.StewardWordingFixPending || x.PendingFix == nil || !revisableState(x) {
		return apiv1.WordingFix{}, refuseNotFound()
	}
	title, replacement, reason := mergeFix(x.Title, x.Replacement, x.Reason, *x.PendingFix)
	return apiv1.WordingFix{
		Version: 1, AsOf: s.now().UTC(), Provenance: apiv1.WordingFixProvenanceUserWritten,
		ContentClass: apiv1.UserContentClassUser, BaseRevision: x.PendingFix.BaseRevision,
		Title: title, Replacement: replacement, Reason: reason,
		Day: openapi_types.Date{Time: x.PendingFix.Day},
	}, nil
}

// revisableState reports whether the suggested edit is visible and open.
func revisableState(x data.Suggestion) bool {
	return (x.State == "" || x.State == data.ModerationVisible) && x.Status == data.SuggestionOpen
}

// getWordingFix serves the pending wording fix to its author, never cached.
func (s *Server) getWordingFix(w http.ResponseWriter, r *http.Request, p Principal) {
	out, err := s.pendingFixOf(r.Context(), p, r.PathValue("id"))
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// decideWordingFix lets the author accept or reject the pending wording fix.
// Accepting saves the fixed wording as a new revision, so the suggestion
// changes only on the author's say; the revision keeps support.
func (s *Server) decideWordingFix(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.WordingFixDecisionInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	out, err := s.decideFix(r.Context(), p, r.PathValue("id"), in.Decision)
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) decideFix(
	ctx context.Context, p Principal, id string, decision apiv1.WordingFixDecisionInputDecision,
) (apiv1.Suggestion, error) {
	if decision != apiv1.Accept && decision != apiv1.Reject {
		return apiv1.Suggestion{}, refuseInvalid("decision is accept or reject")
	}
	x, err := s.ownSuggestion(ctx, p, id)
	if err != nil {
		return apiv1.Suggestion{}, err
	}
	if x.StewardReview != data.StewardWordingFixPending || x.PendingFix == nil {
		return apiv1.Suggestion{}, refuseConflict("no wording fix is pending")
	}
	if err := s.applyDecision(ctx, x, decision); err != nil {
		return apiv1.Suggestion{}, err
	}
	now := s.now().UTC()
	got, err := s.review.Reader.GetSuggestion(ctx, x.ID)
	if err != nil {
		return apiv1.Suggestion{}, fmt.Errorf("get suggestion: %w", err)
	}
	return review.Suggestion(got, false, now), nil
}

// applyDecision carries out the author's decision on the pending fix: an accepted fix is saved as the new
// revision; either decision is part of the steward history, said by "the author" with no account, no
// pseudonym, and never the offered wording (M2-26); then no fix is pending.
func (s *Server) applyDecision(
	ctx context.Context, x data.Suggestion, decision apiv1.WordingFixDecisionInputDecision,
) error {
	if decision == apiv1.Accept {
		if err := s.acceptFix(ctx, x); err != nil {
			return err
		}
	}
	if err := s.logAuthorDecision(ctx, x, decision); err != nil {
		return err
	}
	if err := s.review.Items.SetStewardReview(ctx, x.ID, data.StewardNotReviewed, nil); err != nil {
		return fmt.Errorf("clear wording fix: %w", err)
	}
	return nil
}

// acceptFix saves the fixed wording as the next revision.
func (s *Server) acceptFix(ctx context.Context, x data.Suggestion) error {
	if err := revisable(x, x.PendingFix.BaseRevision); err != nil {
		return err
	}
	title, replacement, reason := mergeFix(x.Title, x.Replacement, x.Reason, *x.PendingFix)
	if !validSuggestionText(title, replacement, reason) {
		return refuseInvalid("the fixed wording is empty or too long")
	}
	supported, err := s.hasAudience(ctx, x.ID)
	if err != nil {
		return err
	}
	rev := data.SuggestionRevision{
		SuggestionID: x.ID, Revision: x.Revision + 1, Title: title, Replacement: replacement, Reason: reason,
		Day: s.now().UTC().Truncate(day), Supported: supported,
	}
	if err := s.review.Items.ReviseSuggestion(ctx, rev); err != nil {
		return fmt.Errorf("accept wording fix: %w", err)
	}
	return nil
}

// logAuthorDecision records the author's decision on a wording fix as a public log entry of the steward
// history: dated, with no actor role and no note. Its id holds the number of steward actions so far, so each
// offer's decision is its own entry and a replay of the same decision is the same entry.
func (s *Server) logAuthorDecision(
	ctx context.Context, x data.Suggestion, decision apiv1.WordingFixDecisionInputDecision,
) error {
	text := "the author " + string(decision) + "ed the wording fix"
	target := "suggestion/" + x.ID
	today := s.now().UTC().Truncate(day)
	parts := []string{"author", string(decision), target, strconv.Itoa(len(x.StewardActions)), today.Format(time.DateOnly)}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	a := write.ModerationAction{
		ID: "mod-" + hex.EncodeToString(sum[:logIDBytes]), Target: target, Reason: text, Day: today,
	}
	e := a.LogEntry()
	e.Kind = logKindSteward
	if err := s.mod.Log.Record(ctx, e); err != nil {
		return fmt.Errorf("record log entry: %w", err)
	}
	return nil
}
