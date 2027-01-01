package writeapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// The signed-in person's own items (M2-24, operator decision 10): the no-script way to withdraw. App pages show
// Withdraw only with scripts; this page, which knows the session, lists the person's own comments and suggested
// edits with an inline Withdraw form. Items are found by the author key they hold: nothing links an item to an
// account.

// itemScanner lists every comment and suggested edit; the local and memory review stores can.
type itemScanner interface {
	AllSuggestions(ctx context.Context) ([]data.Suggestion, error)
	AllComments(ctx context.Context) ([]data.Comment, error)
}

const snippetRunes = 60

// snippet is the start of a body, for the owner to tell their items apart.
func snippet(body string) string {
	body = strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(body) <= snippetRunes {
		return body
	}
	return string([]rune(body)[:snippetRunes]) + "…"
}

type ownedEntry struct {
	day  string
	text string
	href string
	form *inline
	more []item
	sort string
}

// itemsPage lists the person's own comments and suggested edits, newest first.
func (s *Server) itemsPage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	d := s.base("Your comments and suggested edits", true)
	d.Intro = "Only you can see this list. Withdrawing keeps an item's address and removes its text."
	d.ListID = "my-items"
	d.Back = s.self("/account")
	sc, ok := s.review.Reader.(itemScanner)
	if !ok {
		d.Items = []item{{Text: "This list is not available here."}}
		s.writePage(w, http.StatusOK, "list", d)
		return
	}
	here := s.self("/account/items")
	entries, err := s.ownEntries(r.Context(), p, sc, here)
	if err != nil {
		s.log.WarnContext(r.Context(), "own items failed", "err", err)
		s.errorPage(w, http.StatusServiceUnavailable, "Your list is unavailable right now.", s.self("/account"))
		return
	}
	slices.SortFunc(entries, func(a, b ownedEntry) int { return strings.Compare(b.sort, a.sort) })
	web := strings.TrimRight(s.cfg.WebURL, "/")
	for _, e := range entries {
		d.Items = append(d.Items, item{Text: e.day + " · " + e.text + " ", Href: web + e.href, Link: "Open", Form: e.form})
		d.Items = append(d.Items, e.more...)
	}
	if len(entries) == 0 {
		d.Items = []item{{Text: "Nothing yet."}}
	}
	s.writePage(w, http.StatusOK, "list", d)
}

// ownEntries finds the caller's standing comments and suggested edits by their author keys.
func (s *Server) ownEntries(ctx context.Context, p Principal, sc itemScanner, here string) ([]ownedEntry, error) {
	out, err := s.ownCommentEntries(ctx, p, sc, here)
	if err != nil {
		return nil, err
	}
	more, err := s.ownSuggestionEntries(ctx, p, sc, here)
	if err != nil {
		return nil, err
	}
	return append(out, more...), nil
}

func standing(state data.ModerationState) bool {
	return state == "" || state == data.ModerationVisible
}

func (s *Server) ownCommentEntries(
	ctx context.Context, p Principal, sc itemScanner, here string,
) ([]ownedEntry, error) {
	comments, err := sc.AllComments(ctx)
	if err != nil {
		return nil, fmt.Errorf("all comments: %w", err)
	}
	var out []ownedEntry
	for _, c := range comments {
		if !standing(c.State) {
			continue
		}
		mine, err := s.isAuthor(ctx, p.Account.ID, c.AuthorKey)
		if err != nil {
			return nil, err
		}
		if !mine {
			continue
		}
		out = append(out, ownedEntry{
			day: c.Day.Format(time.DateOnly), text: "Comment: " + snippet(c.Body), href: threadPage(c.ThreadID),
			form: s.inlineForm(p, "withdraw-comment", here, "Withdraw", hiddenField{Name: nameID, Value: c.ID}),
			sort: c.Day.Format(time.DateOnly) + c.ID,
		})
	}
	return out, nil
}

func (s *Server) ownSuggestionEntries(
	ctx context.Context, p Principal, sc itemScanner, here string,
) ([]ownedEntry, error) {
	sugs, err := sc.AllSuggestions(ctx)
	if err != nil {
		return nil, fmt.Errorf("all suggestions: %w", err)
	}
	var out []ownedEntry
	for _, x := range sugs {
		if !standing(x.State) {
			continue
		}
		mine, err := s.isAuthor(ctx, p.Account.ID, x.AuthorKey)
		if err != nil {
			return nil, err
		}
		if !mine {
			continue
		}
		e := ownedEntry{
			day: x.Day.Format(time.DateOnly), text: "Suggested edit: " + snippet(x.Title), href: "/suggestions/" + x.ID,
			sort: x.Day.Format(time.DateOnly) + x.ID, more: s.suggestionLinks(x, here),
		}
		switch err := s.requireOnlyOwnActivity(ctx, p, x); {
		case err == nil:
			e.form = s.inlineForm(p, "withdraw-suggestion", here, "Withdraw", hiddenField{Name: nameID, Value: x.ID})
		case isRefusal(err, http.StatusConflict):
			e.text += " (cannot be withdrawn: other people have supported or commented on it)"
		default:
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// suggestionLinks are the author's other no-script controls on a suggested edit: revise it, and decide on a
// steward's offered wording fix while one waits.
func (s *Server) suggestionLinks(x data.Suggestion, here string) []item {
	q := url.Values{"id": {x.ID}, nameBaseRevision: {strconv.Itoa(x.Revision)}, "next": {here}}
	if len(x.Title)+len(x.Replacement)+len(x.Reason) < maxPrefillRunes {
		q.Set("title", x.Title)
		q.Set("replacement", x.Replacement)
		q.Set("reason", x.Reason)
	}
	out := []item{{Text: "· ", Href: s.self("/forms/revise?" + q.Encode()), Link: "Revise this suggested edit"}}
	if x.StewardReview == data.StewardWordingFixPending && x.PendingFix != nil {
		out = append(out, item{
			Text: "· A steward offered a wording fix: ",
			Href: s.self("/forms/wording-fix?id=" + url.QueryEscape(x.ID) + "&next=" + url.QueryEscape(here)),
			Link: "Read it and decide",
		})
	}
	return out
}

// maxPrefillRunes bounds the text a link carries, so a long suggested edit never makes a long address.
const maxPrefillRunes = 1500
