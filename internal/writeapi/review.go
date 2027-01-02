package writeapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

const (
	itemIDBytes    = 12
	pseudoDigits   = 10000
	pseudoNameByte = 4 // bytes of the HMAC used to pick a name
	byteBits       = 8

	// Contract limits of review-item fields, in characters.
	maxCommentRunes     = 4000
	maxTitleRunes       = 200
	maxReasonRunes      = 1000
	maxReplacementRunes = 8000

	// commentScanPage is the page size when a suggested edit's comments are checked for other writers.
	commentScanPage = 100
)

var (
	billIDPattern  = regexp.MustCompile(`^([a-z]{2})-([0-9]+)-([a-z]+)-([0-9]+)$`)
	itemIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	sectionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._]*$`)
)

// refusal is a failure with a handler-written problem: the detail is fixed
// text, never input or an error string.
type refusal struct {
	status int
	typ    string
	detail string
}

func (r refusal) Error() string { return r.detail }

func refuseInvalid(detail string) error {
	return refusal{http.StatusBadRequest, typeInvalid, detail}
}

func refuseConflict(detail string) error {
	return refusal{http.StatusConflict, typeConflict, detail}
}

func refuseNotFound() error { return refusal{http.StatusNotFound, typeNotFound, "not found"} }

// reviewRoutes registers the review-item write routes. Every one goes through
// HandleWrite, so it passes every barrier.
func (s *Server) reviewRoutes() {
	s.HandleWrite("POST /v1/threads", s.createThread)
	s.HandleWrite("POST /v1/threads/{id}/comments", s.addComment)
	s.HandleWrite("DELETE /v1/comments/{id}", s.withdrawComment)
	s.HandleWrite("POST /v1/suggestions", s.createSuggestion)
	s.HandleWrite("POST /v1/suggestions/{id}/revisions", s.reviseSuggestion)
	s.HandleWrite("DELETE /v1/suggestions/{id}", s.withdrawSuggestion)
	s.HandleWrite("POST /v1/suggestions/{id}/wording-fix", s.decideWordingFix)
	s.HandleSession("GET /v1/suggestions/{id}/wording-fix", s.getWordingFix)
	s.HandleWrite("POST /v1/suggestions/{id}/comments", s.commentOnSuggestion)
	s.HandleSessionPost("POST /v1/me/owned", s.listOwned)
}

// setReview checks the review ports and registers the routes.
func (s *Server) setReview(rp *ReviewPorts) error {
	if rp == nil {
		return nil
	}
	if rp.Items == nil || rp.Reader == nil || rp.Text == nil || rp.Docs == nil {
		return fmt.Errorf("writeapi: review ports missing: %w", data.ErrInvalid)
	}
	s.review = *rp
	s.reviewRoutes()
	return nil
}

// reply writes a created answer or the failure. Typed port errors become
// their fixed problems and are logged; nothing of the error reaches the client.
func (s *Server) reply(w http.ResponseWriter, r *http.Request, location string, out any, err error) {
	var ref refusal
	switch {
	case err == nil:
		w.Header().Set("Location", location)
		writeJSON(w, http.StatusCreated, out)
	case errors.As(err, &ref):
		writeProblem(w, ref.status, ref.typ, ref.detail, "")
	default:
		if !errors.Is(err, data.ErrNotFound) && !errors.Is(err, data.ErrInvalid) && !errors.Is(err, data.ErrConflict) {
			s.log.WarnContext(r.Context(), "review request failed", "err", err)
		}
		problemFor(w, err)
	}
}

// done answers 204 or the failure.
func (s *Server) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.reply(w, r, "", nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// itemID returns a new random id with a one-letter prefix, so it always
// starts with a letter or digit.
func itemID(prefix string) (string, error) {
	b := make([]byte, itemIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}
	return prefix + hex.EncodeToString(b), nil
}

// authorKey is HMAC(k_author, account id) at the given key version.
func (s *Server) authorKey(ctx context.Context, acct write.AccountID, version int) (data.Keyed, error) {
	k, err := s.ports.Keys.HMAC(ctx, write.KeyAuthor, version, write.JoinParts(string(acct)))
	if err != nil {
		return data.Keyed{}, fmt.Errorf("author key: %w", err)
	}
	return k, nil
}

// isAuthor reports whether the account wrote the item whose stored key is
// stored, recomputing the key at the stored key version.
func (s *Server) isAuthor(ctx context.Context, acct write.AccountID, stored data.Keyed) (bool, error) {
	got, err := s.authorKey(ctx, acct, stored.Version)
	if err != nil {
		return false, err
	}
	return got == stored, nil
}

// pseudonymFor is the person's name in one bill: HMAC(k_author, "pseudonym" ‖
// account id ‖ bill id) picks an adjective, a noun, and four digits, so the
// same person has the same name in a bill and a different one in each other
// bill, and nothing is stored to link them. The key version is fixed, so a key
// rotation renames nobody.
func (s *Server) pseudonymFor(ctx context.Context, acct write.AccountID, bill data.BillRef) (string, error) {
	k, err := s.ports.Keys.HMAC(ctx, write.KeyAuthor, write.AuthorKeyVer,
		write.JoinParts("pseudonym", string(acct), review.BillID(bill)))
	if err != nil {
		return "", fmt.Errorf("pseudonym: %w", err)
	}
	b, err := hex.DecodeString(k.Hex)
	if err != nil || len(b) < pseudoNameByte {
		return "", fmt.Errorf("pseudonym: key output: %w", data.ErrUnavailable)
	}
	adjectives, nouns := nameAdjectives(), nameNouns()
	digits := (int(b[2])<<byteBits | int(b[3])) % pseudoDigits
	return fmt.Sprintf("%s %s %04d", adjectives[int(b[0])%len(adjectives)], nouns[int(b[1])%len(nouns)], digits), nil
}

// authorship is what a new item stores about its writer: the per-bill
// pseudonym and the author key. Never the account id.
type authorship struct {
	pseudonym string
	key       data.Keyed
}

func (s *Server) authorshipFor(ctx context.Context, acct write.AccountID, bill data.BillRef) (authorship, error) {
	pseudo, err := s.pseudonymFor(ctx, acct, bill)
	if err != nil {
		return authorship{}, err
	}
	key, err := s.authorKey(ctx, acct, write.AuthorKeyVer)
	if err != nil {
		return authorship{}, err
	}
	return authorship{pseudonym: pseudo, key: key}, nil
}

// parseBill turns "us-119-hr-4127" into a BillRef.
func parseBill(id string) (data.BillRef, bool) {
	m := billIDPattern.FindStringSubmatch(id)
	if m == nil {
		return data.BillRef{}, false
	}
	n, err := strconv.Atoi(m[4])
	if err != nil || n < 1 {
		return data.BillRef{}, false
	}
	return data.BillRef{Jurisdiction: m[1], Session: m[2], Type: m[3], Number: n}, true
}

// resolvedAnchor is an anchor checked against the official text.
type resolvedAnchor struct {
	anchor data.Anchor
	bill   data.BillRef
}

// resolveAnchor checks the input anchor against the stored official version and refuses when the bill's
// review is closed. Every anchor keeps exactly the lines chosen, even part of a block, for a comment and a
// suggested edit alike (M2-24, operator round 4; M2-22 made comments exact).
func (s *Server) resolveAnchor(ctx context.Context, in apiv1.AnchorInput) (resolvedAnchor, error) {
	bill, ok := parseBill(in.Bill)
	if !ok || !sectionPattern.MatchString(in.Section) || in.Code == "latest" || in.From < 1 || in.To < in.From {
		return resolvedAnchor{}, refuseInvalid("the anchor is not a line or range of one official version")
	}
	ref := data.VersionRef{Bill: bill, Version: in.Code}
	sec, err := s.officialSection(ctx, ref, in.Section)
	if err != nil {
		return resolvedAnchor{}, err
	}
	if !rangeInSection(sec, in.From, in.To) {
		return resolvedAnchor{}, refuseNotFound()
	}
	if err := s.checkOpen(ctx, bill); err != nil {
		return resolvedAnchor{}, err
	}
	return resolvedAnchor{anchor: data.Anchor{Version: ref, Section: sec.Path, From: in.From, To: in.To}, bill: bill}, nil
}

// officialSection returns one section of a stored official version; a section that is not there is a 404.
func (s *Server) officialSection(ctx context.Context, ref data.VersionRef, section string) (data.Section, error) {
	ver, err := s.review.Text.GetVersion(ctx, ref)
	if err != nil {
		return data.Section{}, fmt.Errorf("anchor version: %w", err)
	}
	path := strings.Split(section, ".")
	i := slices.IndexFunc(ver.Sections, func(sec data.Section) bool { return slices.Equal(sec.Path, path) })
	if i < 0 {
		return data.Section{}, refuseNotFound()
	}
	return ver.Sections[i], nil
}

// officialWords is the official text of the lines a suggested edit would replace (exactly the lines chosen),
// one line per row; empty when the anchor in vals does not name them. The form page starts "Replacement
// words" from it.
func (s *Server) officialWords(ctx context.Context, vals map[string]string) string {
	from, err1 := strconv.Atoi(vals["from"])
	to, err2 := strconv.Atoi(vals["to"])
	bill, ok := parseBill(vals["bill"])
	if err1 != nil || err2 != nil || !ok || vals["code"] == "latest" || !sectionPattern.MatchString(vals["section"]) {
		return ""
	}
	sec, err := s.officialSection(ctx, data.VersionRef{Bill: bill, Version: vals["code"]}, vals["section"])
	if err != nil || from < 1 || to < from {
		return ""
	}
	if !rangeInSection(sec, from, to) {
		return ""
	}
	return linesText(sec, from, to)
}

// linesText is the text of the lines from..to of a section, one line per row.
func linesText(sec data.Section, from, to int) string {
	var words []string
	for _, l := range sec.Lines {
		if l.N >= from && l.N <= to {
			words = append(words, l.Text)
		}
	}
	return strings.Join(words, "\n")
}

// rangeInSection reports whether every line of from..to is in the section.
func rangeInSection(sec data.Section, from, to int) bool {
	have := map[int]bool{}
	for _, l := range sec.Lines {
		have[l.N] = true
	}
	for n := from; n <= to; n++ {
		if !have[n] {
			return false
		}
	}
	return true
}

// checkOpen refuses with 409 when the bill's review is closed.
func (s *Server) checkOpen(ctx context.Context, bill data.BillRef) error {
	if b, err := s.review.Docs.GetBill(ctx, bill); err == nil && b.ReviewState == data.ReviewClosed {
		return refuseConflict("review of this bill is closed")
	}
	return nil
}

func userMeta(now time.Time, class data.ContentClass) data.Meta {
	return data.Meta{Version: 1, AsOf: now, Provenance: data.ProvenanceUserWritten, ContentClass: class}
}

// validBody reports whether a trimmed body is 1 to 4000 characters.
func validBody(body string) bool {
	n := len([]rune(body))
	return n >= 1 && n <= maxCommentRunes
}

// validSuggestionText reports whether the text fields fit the contract.
func validSuggestionText(title, replacement, reason string) bool {
	t, r := len([]rune(title)), len([]rune(reason))
	return t >= 1 && t <= maxTitleRunes && r >= 1 && r <= maxReasonRunes &&
		len([]rune(replacement)) <= maxReplacementRunes
}

// createThread starts a thread and stores its root comment.
func (s *Server) createThread(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.ThreadInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	out, err := s.newThread(r.Context(), p, in)
	s.reply(w, r, out.Address, out, err)
}

func (s *Server) newThread(ctx context.Context, p Principal, in apiv1.ThreadInput) (apiv1.Thread, error) {
	body := strings.TrimSpace(in.Body)
	if !validBody(body) {
		return apiv1.Thread{}, refuseInvalid("body must be 1 to 4000 characters")
	}
	ra, err := s.resolveAnchor(ctx, in.Anchor)
	if err != nil {
		return apiv1.Thread{}, err
	}
	who, err := s.authorshipFor(ctx, p.Account.ID, ra.bill)
	if err != nil {
		return apiv1.Thread{}, err
	}
	tid, err1 := itemID("t")
	cid, err2 := itemID("c")
	if err := errors.Join(err1, err2); err != nil {
		return apiv1.Thread{}, err
	}
	if err := s.noteReviewer(ctx, p.Account.ID, ra.bill); err != nil {
		return apiv1.Thread{}, err
	}
	now := s.now().UTC()
	t := data.Thread{
		ID: tid, Anchor: ra.anchor, AuthorPseudonym: who.pseudonym, AuthorKey: who.key, Day: now.Truncate(day),
		State: data.ModerationVisible, Meta: userMeta(now, data.ContentPlatform),
	}
	root := data.Comment{
		ID: cid, ThreadID: tid, AuthorPseudonym: who.pseudonym, AuthorKey: who.key, Body: body,
		Day: now.Truncate(day), State: data.ModerationVisible, Meta: userMeta(now, data.ContentUser),
	}
	if err := s.review.Items.CreateThread(ctx, t, root); err != nil {
		return apiv1.Thread{}, fmt.Errorf("create thread: %w", err)
	}
	out := review.Thread(t, root, 0, false, now)
	return out, nil
}

// addComment replies in a thread that is still visible.
func (s *Server) addComment(w http.ResponseWriter, r *http.Request, p Principal) {
	id := r.PathValue("id")
	if !itemIDPattern.MatchString(id) {
		s.reply(w, r, "", nil, refuseNotFound())
		return
	}
	var in apiv1.CommentInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	out, err := s.newComment(r.Context(), p, id, in)
	s.reply(w, r, out.Address, out, err)
}

func (s *Server) newComment(
	ctx context.Context, p Principal, threadID string, in apiv1.CommentInput,
) (apiv1.Comment, error) {
	body := strings.TrimSpace(in.Body)
	if !validBody(body) {
		return apiv1.Comment{}, refuseInvalid("body must be 1 to 4000 characters")
	}
	t, err := s.review.Reader.GetThread(ctx, threadID)
	if err != nil {
		return apiv1.Comment{}, fmt.Errorf("reply thread: %w", err)
	}
	if t.State != "" && t.State != data.ModerationVisible {
		return apiv1.Comment{}, refuseConflict("this thread cannot take replies")
	}
	if err := s.checkOpen(ctx, t.Anchor.Version.Bill); err != nil {
		return apiv1.Comment{}, err
	}
	who, err := s.authorshipFor(ctx, p.Account.ID, t.Anchor.Version.Bill)
	if err != nil {
		return apiv1.Comment{}, err
	}
	cid, err := itemID("c")
	if err != nil {
		return apiv1.Comment{}, err
	}
	if err := s.noteReviewer(ctx, p.Account.ID, t.Anchor.Version.Bill); err != nil {
		return apiv1.Comment{}, err
	}
	now := s.now().UTC()
	c := data.Comment{
		ID: cid, ThreadID: threadID, AuthorPseudonym: who.pseudonym, AuthorKey: who.key, Body: body,
		Day: now.Truncate(day), State: data.ModerationVisible, Meta: userMeta(now, data.ContentUser),
	}
	if err := s.review.Items.AddComment(ctx, c); err != nil {
		return apiv1.Comment{}, fmt.Errorf("add comment: %w", err)
	}
	return review.Comment(c, now), nil
}

// withdrawComment withdraws the caller's own comment. Anyone else gets 404,
// so nothing reveals who wrote it. Withdrawing twice is a no-op.
func (s *Server) withdrawComment(w http.ResponseWriter, r *http.Request, p Principal) {
	s.done(w, r, s.withdrawOwnComment(r.Context(), p, r.PathValue("id")))
}

func (s *Server) withdrawOwnComment(ctx context.Context, p Principal, id string) error {
	if !itemIDPattern.MatchString(id) {
		return refuseNotFound()
	}
	c, err := s.review.Reader.GetComment(ctx, id)
	if err != nil {
		return fmt.Errorf("get comment: %w", err)
	}
	if err := s.requireAuthor(ctx, p, c.AuthorKey); err != nil {
		return err
	}
	if c.State == data.ModerationWithdrawn || c.State == data.ModerationRemoved {
		return nil
	}
	if err := s.review.Items.SetCommentState(ctx, id, data.ModerationWithdrawn); err != nil {
		return fmt.Errorf("withdraw comment: %w", err)
	}
	return nil
}

// requireAuthor answers 404 unless the caller wrote the item.
func (s *Server) requireAuthor(ctx context.Context, p Principal, stored data.Keyed) error {
	mine, err := s.isAuthor(ctx, p.Account.ID, stored)
	if err != nil {
		return err
	}
	if !mine {
		return refuseNotFound()
	}
	return nil
}

// createSuggestion stores a suggested edit at revision 1. The author does not
// support it automatically: no signal is written here.
func (s *Server) createSuggestion(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.SuggestionInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	out, err := s.newSuggestion(r.Context(), p, in)
	s.reply(w, r, out.Address, out, err)
}

func (s *Server) newSuggestion(ctx context.Context, p Principal, in apiv1.SuggestionInput) (apiv1.Suggestion, error) {
	title, reason := strings.TrimSpace(in.Title), strings.TrimSpace(in.Reason)
	if !validSuggestionText(title, in.Replacement, reason) {
		return apiv1.Suggestion{}, refuseInvalid("title, replacement, or reason is empty or too long")
	}
	ra, err := s.resolveAnchor(ctx, in.Anchor)
	if err != nil {
		return apiv1.Suggestion{}, err
	}
	if err := s.checkSuggestionLines(ctx, p, ra); err != nil {
		return apiv1.Suggestion{}, err
	}
	who, err := s.authorshipFor(ctx, p.Account.ID, ra.bill)
	if err != nil {
		return apiv1.Suggestion{}, err
	}
	id, err := itemID("s")
	if err != nil {
		return apiv1.Suggestion{}, err
	}
	if err := s.noteReviewer(ctx, p.Account.ID, ra.bill); err != nil {
		return apiv1.Suggestion{}, err
	}
	now := s.now().UTC()
	x := data.Suggestion{
		ID: id, Anchor: ra.anchor, Title: title, Replacement: in.Replacement, Reason: reason,
		AuthorPseudonym: who.pseudonym, AuthorKey: who.key, Day: now.Truncate(day), Status: data.SuggestionOpen,
		Revision: 1, State: data.ModerationVisible, Meta: userMeta(now, data.ContentUser),
	}
	if err := s.review.Items.CreateSuggestion(ctx, x); err != nil {
		return apiv1.Suggestion{}, fmt.Errorf("create suggestion: %w", err)
	}
	out := review.Suggestion(x, false, now)
	return out, nil
}

// checkSuggestionLines refuses a suggested edit of more lines than Config.SuggestionMaxLines (provisional
// default 3, operator 2026-11-28; 0 is no limit), counting exactly the lines chosen (M2-24), unless the caller
// holds an active steward grant for the bill's jurisdiction. A suggested edit's anchor changes only by a
// steward's re-anchor, so this is the one place the limit applies.
func (s *Server) checkSuggestionLines(ctx context.Context, p Principal, ra resolvedAnchor) error {
	limit := s.cfg.SuggestionMaxLines
	if limit <= 0 || ra.anchor.To-ra.anchor.From+1 <= limit {
		return nil
	}
	_, err := s.grantFor(ctx, p.Account.ID, write.RoleSteward, ra.bill.Jurisdiction)
	var ref refusal
	if errors.As(err, &ref) && ref.status == http.StatusForbidden {
		return refuseInvalid("a suggested edit covers at most " + strconv.Itoa(limit) +
			" lines; choose fewer lines or make several suggested edits")
	}
	return err
}

// ownSuggestion loads the suggestion and checks that the caller wrote it;
// anyone else gets 404.
func (s *Server) ownSuggestion(ctx context.Context, p Principal, id string) (data.Suggestion, error) {
	if !itemIDPattern.MatchString(id) {
		return data.Suggestion{}, refuseNotFound()
	}
	x, err := s.review.Reader.GetSuggestion(ctx, id)
	if err != nil {
		return data.Suggestion{}, fmt.Errorf("get suggestion: %w", err)
	}
	return x, s.requireAuthor(ctx, p, x.AuthorKey)
}

// hasAudience reports whether anyone other than a plain reader has taken part in the suggestion: it has active
// support, or a comment on its own thread. A revision saved then is marked edited and its supporters and
// commenters are told (M2-24).
func (s *Server) hasAudience(ctx context.Context, id string) (bool, error) {
	supported, err := s.hasSupport(ctx, id)
	if err != nil || supported {
		return supported, err
	}
	got, err := s.review.Reader.ListComments(ctx, suggestionThreadPrefix+id, data.Page{Limit: 1})
	if errors.Is(err, data.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("list comments: %w", err)
	}
	return len(got.Items) > 0, nil
}

// hasSupport reports whether the suggestion has active support. Support
// itself is M2-07: with no signal ledger wired nothing has support.
func (s *Server) hasSupport(ctx context.Context, id string) (bool, error) {
	if s.ports.Signals == nil {
		return false, nil
	}
	t, err := s.ports.Signals.Aggregate(ctx, data.ItemRef{Kind: data.ItemSupport, ID: id}, s.now().UTC().Truncate(day))
	if err != nil {
		return false, fmt.Errorf("support: %w", err)
	}
	return t.Support > 0, nil
}

// reviseSuggestion saves a new revision of the caller's own suggestion. The
// author revises freely at any time (M2-24); a revision saved after support or
// comments marks the suggestion edited, keeps support, and is marked Supported
// so its supporters and commenters are told (M2-09 delivers). A wording fix
// accepted by the author is M2-10.
func (s *Server) reviseSuggestion(w http.ResponseWriter, r *http.Request, p Principal) {
	x, err := s.ownSuggestion(r.Context(), p, r.PathValue("id"))
	if err != nil {
		s.reply(w, r, "", nil, err)
		return
	}
	var in apiv1.RevisionInput
	if !decodeJSONLimit(w, r, &in, maxItemBodyBytes) {
		return
	}
	out, err := s.saveRevision(r.Context(), p, x, in)
	s.reply(w, r, "/v1/suggestions/"+x.ID+"/revisions", out, err)
}

// revisable refuses with 409 unless the suggestion is visible, open, and base
// is its latest revision.
func revisable(x data.Suggestion, base int) error {
	if (x.State != "" && x.State != data.ModerationVisible) || x.Status != data.SuggestionOpen {
		return refuseConflict("this suggested edit cannot be revised")
	}
	if base != x.Revision {
		return refuseConflict("base_revision is not the latest revision")
	}
	return nil
}

func (s *Server) saveRevision(
	ctx context.Context, p Principal, x data.Suggestion, in apiv1.RevisionInput,
) (apiv1.SuggestionRevision, error) {
	title, reason := strings.TrimSpace(in.Title), strings.TrimSpace(in.Reason)
	if in.BaseRevision < 1 || !validSuggestionText(title, in.Replacement, reason) {
		return apiv1.SuggestionRevision{}, refuseInvalid("title, replacement, or reason is empty or too long")
	}
	if err := revisable(x, in.BaseRevision); err != nil {
		return apiv1.SuggestionRevision{}, err
	}
	supported, err := s.hasAudience(ctx, x.ID)
	if err != nil {
		return apiv1.SuggestionRevision{}, err
	}
	if err := s.noteReviewer(ctx, p.Account.ID, x.Anchor.Version.Bill); err != nil {
		return apiv1.SuggestionRevision{}, err
	}
	now := s.now().UTC()
	rev := data.SuggestionRevision{
		SuggestionID: x.ID, Revision: x.Revision + 1, Title: title, Replacement: in.Replacement, Reason: reason,
		Day: now.Truncate(day), Supported: supported,
	}
	if err := s.review.Items.ReviseSuggestion(ctx, rev); err != nil {
		return apiv1.SuggestionRevision{}, fmt.Errorf("revise suggestion: %w", err)
	}
	return review.Revision(rev, true, now), nil
}

// withdrawSuggestion withdraws the caller's own suggestion: it keeps its
// address with state withdrawn and no text. Support rows are not touched.
func (s *Server) withdrawSuggestion(w http.ResponseWriter, r *http.Request, p Principal) {
	x, err := s.ownSuggestion(r.Context(), p, r.PathValue("id"))
	if err == nil && x.State != data.ModerationWithdrawn && x.State != data.ModerationRemoved {
		err = s.requireOnlyOwnActivity(r.Context(), p, x)
		if err == nil {
			err = s.review.Items.SetSuggestionState(r.Context(), x.ID, data.ModerationWithdrawn)
		}
	}
	s.done(w, r, err)
}

// requireOnlyOwnActivity refuses with 409 unless every support and every comment on the suggested edit is the
// author's own (M2-22, operator round 3): once another person has supported or commented, the author may not
// withdraw it. Supports stay private signals: the check reads the ledger here and reveals no count or identity,
// and the refusal names no one.
func (s *Server) requireOnlyOwnActivity(ctx context.Context, p Principal, x data.Suggestion) error {
	const detail = "other people have supported or commented on this suggested edit, so it can no longer be withdrawn"
	others, err := s.othersSupport(ctx, p, x.ID)
	if err != nil {
		return err
	}
	if others {
		return refuseConflict(detail)
	}
	others, err = s.othersCommented(ctx, p, x)
	if err != nil {
		return err
	}
	if others {
		return refuseConflict(detail)
	}
	return nil
}

// othersSupport reports whether an active support of the suggestion is not the caller's.
func (s *Server) othersSupport(ctx context.Context, p Principal, id string) (bool, error) {
	if s.ports.Signals == nil {
		return false, nil
	}
	item := data.ItemRef{Kind: data.ItemSupport, ID: id}
	t, err := s.ports.Signals.Aggregate(ctx, item, s.now().UTC().Truncate(day))
	if err != nil {
		return false, fmt.Errorf("support: %w", err)
	}
	if t.Support == 0 {
		return false, nil
	}
	key, err := s.signalKey(ctx, p.Account.ID, item)
	if err != nil {
		return false, fmt.Errorf("signal key: %w", err)
	}
	mine := 0
	own, err := s.ports.Signals.Get(ctx, key)
	switch {
	case err == nil:
		if !own.Withdrawn && own.Value == write.SignalSupport {
			mine = 1
		}
	case !errors.Is(err, data.ErrNotFound):
		return false, fmt.Errorf("own support: %w", err)
	}
	return t.Support > mine, nil
}

// othersCommented reports whether a comment on the suggestion's own thread that is still standing was
// written by someone other than the author.
func (s *Server) othersCommented(ctx context.Context, p Principal, x data.Suggestion) (bool, error) {
	page := data.Page{Limit: commentScanPage}
	for {
		got, err := s.review.Reader.ListComments(ctx, suggestionThreadPrefix+x.ID, page)
		if errors.Is(err, data.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("list comments: %w", err)
		}
		for _, c := range got.Items {
			standing := c.State == "" || c.State == data.ModerationVisible
			if !standing {
				continue
			}
			mine, err := s.isAuthor(ctx, p.Account.ID, c.AuthorKey)
			if err != nil {
				return false, err
			}
			if !mine {
				return true, nil
			}
		}
		if got.Next == "" {
			return false, nil
		}
		page.Cursor = got.Next
	}
}
