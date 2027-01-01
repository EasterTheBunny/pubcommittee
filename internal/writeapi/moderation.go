package writeapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

const (
	maxLogReasonRunes = 500
	maxRuleRunes      = 64
	logIDBytes        = 8
	flagPageDefault   = 50
	flagPageMax       = 100
	logKindModeration = "moderation"
	logKindSteward    = "steward"
	kindComment       = "comment"
	kindThread        = "thread"
	kindSuggestion    = "suggestion"
	// kindStewardNote is the steward note of a log entry, as a flag or a removal names it: steward-note/<entry id>.
	kindStewardNote = "steward-note"
)

var rulePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ModerationPorts are what the flag, moderator, and steward routes need besides
// the review ports: the flag store (private to moderators) and the public log
// every privileged action is recorded in before it takes effect.
type ModerationPorts struct {
	Flags write.Flags
	Log   data.Moderation
	// Actions keeps each moderator's own history, so they can see it and undo an action inside its window
	// (M2-24). Without it the history and undo routes are not registered.
	Actions write.ModActions
}

// setModeration checks the ports and registers the routes. They need the
// review ports too, since they act on review items.
func (s *Server) setModeration(mp *ModerationPorts) error {
	if mp == nil {
		return nil
	}
	if mp.Flags == nil || mp.Log == nil || s.review.Items == nil {
		return fmt.Errorf("writeapi: moderation ports missing: %w", data.ErrInvalid)
	}
	s.mod = *mp
	s.HandleWrite("POST /v1/flags", s.createFlag)
	s.HandleSession("GET /v1/moderator/flags", s.listFlags)
	s.HandleWrite("POST /v1/moderator/flags/{id}/dismissal", s.dismissFlag)
	s.HandleWrite("POST /v1/moderator/removals", s.removeItem)
	s.HandleWrite("POST /v1/moderator/suspensions", s.suspendAuthor)
	if mp.Actions != nil {
		s.HandleSession("GET /v1/moderator/actions", s.listActions)
		s.HandleWrite("POST /v1/moderator/actions/{id}/undo", s.undoAction)
	}
	s.HandleWrite("POST /v1/steward/suggestions/{id}/actions", s.stewardAct)
	return nil
}

func refuseForbidden(detail string) error {
	return refusal{http.StatusForbidden, typeForbidden, detail}
}

// grantFor returns the account's active grant of role. A jurisdiction other
// than "" must equal the grant's scope. No such grant is a 403: a tester
// without the role cannot use the route.
func (s *Server) grantFor(
	ctx context.Context, acct write.AccountID, role write.Role, jurisdiction string,
) (write.RoleGrant, error) {
	grants, err := s.ports.Roles.ListForAccount(ctx, acct)
	if err != nil {
		return write.RoleGrant{}, fmt.Errorf("roles: %w", err)
	}
	now := s.now()
	for _, g := range grants {
		if g.Role == role && g.ActiveAt(now) && (jurisdiction == "" || g.Scope == jurisdiction) {
			return g, nil
		}
	}
	return write.RoleGrant{}, refuseForbidden("this action needs the " + string(role) + " role")
}

// reviewItem is a comment, thread, or suggestion as moderation sees it.
type reviewItem struct {
	kind   string
	id     string
	bill   data.BillRef
	author data.Keyed
	state  data.ModerationState
	// page is the web path of the page that shows the item: /threads/<id> or /suggestions/<id>.
	page string
}

func (r reviewItem) target() string { return r.kind + "/" + r.id }

func (r reviewItem) visible() bool { return r.state == "" || r.state == data.ModerationVisible }

// parseTarget splits "comment/<id>", "thread/<id>", "suggestion/<id>", or "steward-note/<log entry id>".
func parseTarget(target string) (kind, id string, err error) {
	kind, id, ok := strings.Cut(target, "/")
	if !ok || !itemIDPattern.MatchString(id) ||
		(kind != kindComment && kind != kindThread && kind != kindSuggestion && kind != kindStewardNote) {
		return "", "", refuseInvalid("target must be comment/<id>, thread/<id>, suggestion/<id>, or steward-note/<id>")
	}
	return kind, id, nil
}

// lookupItem finds the target; a missing one is 404.
func (s *Server) lookupItem(ctx context.Context, target string) (reviewItem, error) {
	kind, id, err := parseTarget(target)
	if err != nil {
		return reviewItem{}, err
	}
	rd := s.review.Reader
	switch kind {
	case kindComment:
		c, err := rd.GetComment(ctx, id)
		if err != nil {
			return reviewItem{}, fmt.Errorf("get comment: %w", err)
		}
		t, err := rd.GetThread(ctx, c.ThreadID)
		if err != nil {
			return reviewItem{}, fmt.Errorf("get comment thread: %w", err)
		}
		return reviewItem{kind, id, t.Anchor.Version.Bill, c.AuthorKey, c.State, threadPage(t.ID)}, nil
	case kindThread:
		t, err := rd.GetThread(ctx, id)
		if err != nil {
			return reviewItem{}, fmt.Errorf("get thread: %w", err)
		}
		return reviewItem{kind, id, t.Anchor.Version.Bill, t.AuthorKey, t.State, threadPage(t.ID)}, nil
	case kindStewardNote:
		return s.lookupNote(ctx, id)
	default:
		x, err := rd.GetSuggestion(ctx, id)
		if err != nil {
			return reviewItem{}, fmt.Errorf("get suggestion: %w", err)
		}
		return reviewItem{kind, id, x.Anchor.Version.Bill, x.AuthorKey, x.State, "/suggestions/" + x.ID}, nil
	}
}

// lookupNote finds the steward note of a log entry as a moderated item (M2-25). Its state is removed once a
// moderator removed it, its page is the suggested edit's, and its author is the steward, known only as the
// key kept with the action (none when no action store is wired).
func (s *Server) lookupNote(ctx context.Context, id string) (reviewItem, error) {
	e, err := s.mod.Log.GetLogEntry(ctx, id)
	if err != nil {
		return reviewItem{}, fmt.Errorf("get log entry: %w", err)
	}
	sid, ok := strings.CutPrefix(e.Subject, kindSuggestion+"/")
	if !ok || e.Kind != logKindSteward || e.Note == "" {
		return reviewItem{}, refuseNotFound()
	}
	x, err := s.review.Reader.GetSuggestion(ctx, sid)
	if err != nil {
		return reviewItem{}, fmt.Errorf("get suggestion: %w", err)
	}
	var author data.Keyed
	if s.mod.Actions != nil {
		if a, err := s.mod.Actions.Get(ctx, id); err == nil {
			author = a.ActorKey
		} else if !errors.Is(err, data.ErrNotFound) {
			return reviewItem{}, fmt.Errorf("get note author: %w", err)
		}
	}
	state := data.ModerationVisible
	if e.NoteRemoved {
		state = data.ModerationRemoved
	}
	return reviewItem{kindStewardNote, id, x.Anchor.Version.Bill, author, state, "/suggestions/" + x.ID}, nil
}

// threadPage is the web path of a thread; a suggested edit's own comment thread is shown on the suggestion's page.
func threadPage(id string) string {
	if sid, ok := strings.CutPrefix(id, suggestionThreadPrefix); ok {
		return "/suggestions/" + sid
	}
	return "/threads/" + id
}

// validRule reports whether rule is a well-formed rule id.
func validRule(rule string) bool {
	return len(rule) <= maxRuleRunes && rulePattern.MatchString(rule)
}

// cleanReason trims an optional public reason and reports whether it fits.
func cleanReason(reason string) (string, bool) {
	r := strings.TrimSpace(reason)
	return r, len([]rune(r)) <= maxLogReasonRunes
}

// failWith answers a refusal or typed port error as its problem.
func (s *Server) failWith(w http.ResponseWriter, r *http.Request, err error) {
	s.reply(w, r, "", nil, err)
}

// createFlag stores a flag. The reporter is kept only as the author key, so
// no flag shows who made it without the key.
func (s *Server) createFlag(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.FlagInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	if !validRule(in.Rule) {
		s.failWith(w, r, refuseInvalid("rule is not a rule id"))
		return
	}
	item, err := s.lookupItem(r.Context(), in.Target)
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	// A person does not flag their own item (M2-23, operator 2026-11-28): the author key the item holds says so.
	if own, err := s.ownsReviewItem(r.Context(), p, item); err != nil {
		s.failWith(w, r, err)
		return
	} else if own {
		s.failWith(w, r, refuseForbidden("you cannot flag your own comment, thread, or suggested edit"))
		return
	}
	key, err := s.authorKey(r.Context(), p.Account.ID, write.CurrentKeyVer)
	id, err2 := itemID("f")
	if err := errors.Join(err, err2); err != nil {
		s.failWith(w, r, err)
		return
	}
	f := write.Flag{
		ID: id, ReporterKey: key, Target: item.target(), Rule: in.Rule,
		Day: s.now().UTC().Truncate(day), State: write.FlagOpen,
	}
	if err := s.mod.Flags.Create(r.Context(), f); err != nil {
		s.failWith(w, r, fmt.Errorf("create flag: %w", err))
		return
	}
	writeJSON(w, http.StatusCreated, apiv1.FlagReceipt{
		Id: f.ID, Target: f.Target, Rule: f.Rule, State: apiv1.FlagState(f.State),
	})
}

// ownsReviewItem reports whether the caller wrote the item; an item with no known author (a steward note kept with no
// action store) is nobody's own.
func (s *Server) ownsReviewItem(ctx context.Context, p Principal, item reviewItem) (bool, error) {
	if item.author.IsZero() {
		return false, nil
	}
	return s.isAuthor(ctx, p.Account.ID, item.author)
}

// flagQuery reads the state (default open), cursor, and limit of a flag list.
func flagQuery(r *http.Request) (write.FlagState, data.Page, error) {
	q := r.URL.Query()
	state := apiv1.FlagStateOpen
	if v := q.Get("state"); v != "" {
		if state = apiv1.FlagState(v); !state.Valid() {
			return "", data.Page{}, refuseInvalid("state is not a flag state")
		}
	}
	limit := flagPageDefault
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > flagPageMax {
			return "", data.Page{}, refuseInvalid("limit is not 1 to 100")
		}
		limit = n
	}
	return write.FlagState(state), data.Page{Cursor: q.Get("cursor"), Limit: limit}, nil
}

// listFlags pages through the flags in a state (default open), oldest first.
func (s *Server) listFlags(w http.ResponseWriter, r *http.Request, p Principal) {
	if _, err := s.grantFor(r.Context(), p.Account.ID, write.RoleModerator, ""); err != nil {
		s.failWith(w, r, err)
		return
	}
	state, page, err := flagQuery(r)
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	got, err := s.mod.Flags.ListByState(r.Context(), state, page)
	if err != nil {
		s.failWith(w, r, fmt.Errorf("list flags: %w", err))
		return
	}
	out := apiv1.FlagPage{Items: make([]apiv1.Flag, len(got.Items))}
	for i, f := range got.Items {
		out.Items[i] = apiv1.Flag{
			Id: f.ID, Target: f.Target, Rule: f.Rule, Day: openapi_types.Date{Time: f.Day}, State: apiv1.FlagState(f.State),
		}
		if item, err := s.lookupItem(r.Context(), f.Target); err == nil {
			out.Items[i].Page = &item.page
		}
	}
	if got.Next != "" {
		out.Next = &got.Next
	}
	writeJSON(w, http.StatusOK, out)
}

// publicText builds the reason of a log entry from the verb of the action,
// the rule, and the moderator's optional words. It never holds item content.
func publicText(verb, rule, reason string) string {
	t := verb + " under rule " + rule
	if reason != "" {
		t += ": " + reason
	}
	return t
}

// logAction records a privileged action in the public log, attributed to the
// public role id of the grant. The id is derived from the action, the target,
// the day, and the text, so repeating the same action on the same day is a
// no-op in the log. The log is written before the action takes effect.
func (s *Server) logAction(
	ctx context.Context, g write.RoleGrant, action, target, rule, text string,
) (data.LogEntry, error) {
	return s.logActionNote(ctx, g, logKindModeration, action, target, rule, text, "")
}

// logActionNote is logAction with an optional public steward note (M2-25). The note is part of what the entry
// id is derived from, so the same action with another note is another entry.
func (s *Server) logActionNote(
	ctx context.Context, g write.RoleGrant, kind, action, target, rule, text, note string,
) (data.LogEntry, error) {
	today := s.now().UTC().Truncate(day)
	parts := []string{action, target, today.Format(time.DateOnly), text, note, g.ID}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	a := write.ModerationAction{
		ID: "mod-" + hex.EncodeToString(sum[:logIDBytes]), ActorRole: g.ID, Target: target, Rule: rule,
		Reason: text, Day: today,
	}
	e := a.LogEntry()
	e.Kind = kind
	e.Note = note
	if err := s.mod.Log.Record(ctx, e); err != nil {
		return data.LogEntry{}, fmt.Errorf("record log entry: %w", err)
	}
	return e, nil
}

// logEntryOut maps a log entry to its contract form.
func logEntryOut(e data.LogEntry) apiv1.LogEntry {
	out := apiv1.LogEntry{
		Id: e.ID, At: openapi_types.Date{Time: e.At}, Kind: e.Kind, Subject: e.Subject, Reason: e.Reason,
		Version: max(e.Meta.Version, 1), AsOf: e.Meta.AsOf.UTC(), Provenance: apiv1.Provenance(e.Meta.Provenance),
		ContentClass: apiv1.TrustedContentClass(e.Meta.ContentClass),
	}
	if e.ActorRole != "" {
		out.ActorRole = &e.ActorRole
	}
	out.Note, out.NoteRemoved = review.StewardNote(e)
	return out
}

func (s *Server) replyLog(w http.ResponseWriter, r *http.Request, e data.LogEntry, err error) {
	if err != nil {
		s.failWith(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, logEntryOut(e))
}

// dismissFlag closes an open flag without removing anything.
func (s *Server) dismissFlag(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.DismissalInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	e, err := s.dismiss(r.Context(), p, r.PathValue("id"), in)
	s.replyLog(w, r, e, err)
}

func (s *Server) dismiss(ctx context.Context, p Principal, id string, in apiv1.DismissalInput) (data.LogEntry, error) {
	g, err := s.grantFor(ctx, p.Account.ID, write.RoleModerator, "")
	if err != nil {
		return data.LogEntry{}, err
	}
	reason := ""
	if in.Reason != nil {
		var ok bool
		if reason, ok = cleanReason(*in.Reason); !ok {
			return data.LogEntry{}, refuseInvalid("reason is longer than 500 characters")
		}
	}
	if !itemIDPattern.MatchString(id) {
		return data.LogEntry{}, refuseNotFound()
	}
	f, err := s.mod.Flags.Get(ctx, id)
	if err != nil {
		return data.LogEntry{}, fmt.Errorf("get flag: %w", err)
	}
	if f.State != write.FlagOpen {
		return data.LogEntry{}, refuseConflict("the flag is already resolved")
	}
	text := publicText("flag dismissed", f.Rule, reason)
	e, err := s.logAction(ctx, g, "dismiss", f.Target, f.Rule, text)
	if err != nil {
		return data.LogEntry{}, err
	}
	if err := s.mod.Flags.SetState(ctx, id, write.FlagDismissed); err != nil {
		return data.LogEntry{}, fmt.Errorf("dismiss flag: %w", err)
	}
	return e, s.recordAction(ctx, p, write.ModDismissal, f.Target, f.Rule)
}

// removeItem removes a comment, thread, or suggested edit for a published rule.
func (s *Server) removeItem(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.RemovalInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	e, err := s.remove(r.Context(), p, in)
	s.replyLog(w, r, e, err)
}

func (s *Server) remove(ctx context.Context, p Principal, in apiv1.RemovalInput) (data.LogEntry, error) {
	reason, err := s.moderationInput(ctx, p, in.Rule, in.Reason)
	if err != nil {
		return data.LogEntry{}, err
	}
	item, g, err := s.moderatedItem(ctx, p, in.Target)
	if err != nil {
		return data.LogEntry{}, err
	}
	if !item.visible() {
		return data.LogEntry{}, refuseConflict("the item is already removed or withdrawn")
	}
	flag, err := s.upheldFlag(ctx, in.FlagId, item.target())
	if err != nil {
		return data.LogEntry{}, err
	}
	text := publicText("removed", in.Rule, reason)
	e, err := s.logAction(ctx, g, "remove", item.target(), in.Rule, text)
	if err != nil {
		return data.LogEntry{}, err
	}
	if err := s.finishRemoval(ctx, item, flag); err != nil {
		return e, err
	}
	return e, s.recordAction(ctx, p, write.ModRemoval, item.target(), in.Rule)
}

// moderationInput checks that the caller moderates and that the rule and the
// optional reason are well formed; it returns the trimmed reason.
func (s *Server) moderationInput(ctx context.Context, p Principal, rule string, reason *string) (string, error) {
	if _, err := s.grantFor(ctx, p.Account.ID, write.RoleModerator, ""); err != nil {
		return "", err
	}
	if !validRule(rule) {
		return "", refuseInvalid("rule is not a rule id")
	}
	if reason == nil {
		return "", nil
	}
	r, ok := cleanReason(*reason)
	if !ok {
		return "", refuseInvalid("reason is longer than 500 characters")
	}
	return r, nil
}

// moderatedItem finds the target and the caller's moderator grant for its
// jurisdiction.
func (s *Server) moderatedItem(ctx context.Context, p Principal, target string) (reviewItem, write.RoleGrant, error) {
	item, err := s.lookupItem(ctx, target)
	if err != nil {
		return reviewItem{}, write.RoleGrant{}, err
	}
	g, err := s.grantFor(ctx, p.Account.ID, write.RoleModerator, item.bill.Jurisdiction)
	return item, g, err
}

// finishRemoval applies the removal and marks every open flag on the item upheld, whether the removal came
// from the queue (flag names one) or from the item's own page (M2-24).
func (s *Server) finishRemoval(ctx context.Context, item reviewItem, flag string) error {
	if err := s.applyRemoval(ctx, item); err != nil {
		return err
	}
	if flag != "" {
		if err := s.mod.Flags.SetState(ctx, flag, write.FlagUpheld); err != nil {
			return fmt.Errorf("uphold flag: %w", err)
		}
	}
	return s.upholdOpenFlags(ctx, item.target())
}

// upholdOpenFlags resolves every open flag on the target as upheld.
func (s *Server) upholdOpenFlags(ctx context.Context, target string) error {
	page := data.Page{Limit: flagPageMax}
	for {
		got, err := s.mod.Flags.ListByState(ctx, write.FlagOpen, page)
		if err != nil {
			return fmt.Errorf("list open flags: %w", err)
		}
		for _, f := range got.Items {
			if f.Target != target {
				continue
			}
			if err := s.mod.Flags.SetState(ctx, f.ID, write.FlagUpheld); err != nil {
				return fmt.Errorf("uphold flag: %w", err)
			}
		}
		if got.Next == "" {
			return nil
		}
		page.Cursor = got.Next
	}
}

// upheldFlag checks the flag a removal names: it must be open and be about the
// same item. It returns "" when no flag is named.
func (s *Server) upheldFlag(ctx context.Context, flagID *string, target string) (string, error) {
	if flagID == nil {
		return "", nil
	}
	if !itemIDPattern.MatchString(*flagID) {
		return "", refuseNotFound()
	}
	f, err := s.mod.Flags.Get(ctx, *flagID)
	if err != nil {
		return "", fmt.Errorf("get flag: %w", err)
	}
	if f.Target != target {
		return "", refuseInvalid("the flag is about another item")
	}
	if f.State != write.FlagOpen {
		return "", refuseConflict("the flag is already resolved")
	}
	return f.ID, nil
}

// applyRemoval sets the item's state to removed. Removing a thread removes
// its root comment as well, so no text of it is served.
func (s *Server) applyRemoval(ctx context.Context, item reviewItem) error {
	it := s.review.Items
	switch item.kind {
	case kindComment:
		return wrapRemoval(it.SetCommentState(ctx, item.id, data.ModerationRemoved))
	case kindSuggestion:
		return wrapRemoval(it.SetSuggestionState(ctx, item.id, data.ModerationRemoved))
	case kindStewardNote:
		return wrapRemoval(s.mod.Log.SetNoteRemoved(ctx, item.id, true))
	default:
		first, err := s.review.Reader.ListComments(ctx, item.id, data.Page{Limit: 1})
		if err != nil {
			return fmt.Errorf("thread root: %w", err)
		}
		if len(first.Items) > 0 {
			if err := it.SetCommentState(ctx, first.Items[0].ID, data.ModerationRemoved); err != nil {
				return wrapRemoval(err)
			}
		}
		return wrapRemoval(it.SetThreadState(ctx, item.id, data.ModerationRemoved))
	}
}

func wrapRemoval(err error) error {
	if err != nil {
		return fmt.Errorf("remove item: %w", err)
	}
	return nil
}

// suspendAuthor suspends the account that wrote an item. The target is the
// item; no account id is accepted or returned.
func (s *Server) suspendAuthor(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.SuspensionInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	e, err := s.suspend(r.Context(), p, in)
	s.replyLog(w, r, e, err)
}

func (s *Server) suspend(ctx context.Context, p Principal, in apiv1.SuspensionInput) (data.LogEntry, error) {
	reason, err := s.moderationInput(ctx, p, in.Rule, &in.Reason)
	if err != nil {
		return data.LogEntry{}, err
	}
	if reason == "" {
		return data.LogEntry{}, refuseInvalid("a reason of 1 to 500 characters is required")
	}
	item, g, err := s.moderatedItem(ctx, p, in.Target)
	if err != nil {
		return data.LogEntry{}, err
	}
	if item.author.IsZero() {
		return data.LogEntry{}, refuseNotFound()
	}
	acct, err := s.writerOf(ctx, item.author)
	if err != nil {
		return data.LogEntry{}, err
	}
	if err := suspendable(p, acct); err != nil {
		return data.LogEntry{}, err
	}
	text := publicText("writer suspended", in.Rule, reason)
	e, err := s.logAction(ctx, g, "suspend", item.target(), in.Rule, text)
	if err != nil {
		return data.LogEntry{}, err
	}
	status := write.AccountSuspended
	if _, err := s.ports.Accounts.Update(ctx, acct.ID, write.AccountUpdate{Status: &status}); err != nil {
		return data.LogEntry{}, fmt.Errorf("suspend account: %w", err)
	}
	if _, err := s.ports.Sessions.DeleteForAccount(ctx, acct.ID); err != nil {
		return data.LogEntry{}, fmt.Errorf("end sessions: %w", err)
	}
	return e, s.recordAction(ctx, p, write.ModSuspension, item.target(), in.Rule)
}

// suspendable refuses the moderator's own account and one already suspended.
func suspendable(p Principal, acct write.Account) error {
	if acct.ID == p.Account.ID {
		return refuseConflict("a moderator cannot suspend their own account")
	}
	if acct.Status == write.AccountSuspended {
		return refuseConflict("the writer of this item is already suspended")
	}
	return nil
}

// writerOf finds the account whose author key at the key's version is key, by
// recomputing the key for each account: nothing stores the link. A missing
// account (deleted) is 404.
func (s *Server) writerOf(ctx context.Context, key data.Keyed) (write.Account, error) {
	page := data.Page{}
	for {
		ids, err := s.ports.Accounts.List(ctx, page)
		if err != nil {
			return write.Account{}, fmt.Errorf("list accounts: %w", err)
		}
		for _, id := range ids.Items {
			mine, err := s.isAuthor(ctx, id, key)
			if err != nil {
				return write.Account{}, err
			}
			if mine {
				a, err := s.ports.Accounts.Get(ctx, id)
				if err != nil {
					return write.Account{}, fmt.Errorf("get writer: %w", err)
				}
				return a, nil
			}
		}
		if ids.Next == "" {
			return write.Account{}, refuseNotFound()
		}
		page.Cursor = ids.Next
	}
}
