package writeapi

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// The pages of the signed-in person (M2-15), rendered here because the web host never sees the session
// cookie. Plain HTML, complete without scripts; the web host links to them and they link back to it.
// Everything dynamic goes through html/template, so nothing is written unescaped.

//go:embed pages.html.tmpl
var pageHTML string

type pageData struct {
	Title, Home, Account string
	Signed               bool
	Warning, Intro       string
	Error                string
	Action, CSRF, Next   string
	Button               string
	Fields               []fieldView
	ListID, Back         string
	Items                []item
	Extra                []item
	Form                 *inline
	// Aside is shown above a form: the pending wording fix, next to the current words (M2-24).
	AsideTitle string
	Aside      []item
	// Confirm is the words of the confirmation popup of a moderator action (M2-26); empty for a form that needs none.
	Confirm string
}

type fieldView struct {
	field

	Value string
	// Choices are the check boxes of a kindChecks field.
	Choices []choice
}

// choice is one check box: its value, its words, and whether it is checked.
type choice struct {
	Value, Label string
	On           bool
}

// item is one line of a list: text, an optional link, an optional one-button form.
type item struct {
	Text, Href, Link, TestID string
	Form                     *inline
}

type hiddenField struct{ Name, Value string }

// inline is a one-button form of a list; it posts to the same gateway.
type inline struct {
	Action, CSRF, Next, Label string
	Hidden                    []hiddenField
	// Confirm and PopID make the button open a confirmation popup (M2-26) instead of sending.
	Confirm, PopID string
}

func parsePages() *template.Template { return template.Must(template.New("page").Parse(pageHTML)) }

func (s *Server) self(path string) string { return strings.TrimRight(s.cfg.PublicURL, "/") + path }

func (s *Server) base(title string, signed bool) pageData {
	return pageData{Title: title, Signed: signed, Home: s.cfg.WebURL, Account: s.self("/account")}
}

func (s *Server) writePage(w http.ResponseWriter, status int, name string, d pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// form-action also covers where a post redirects to, which is the web host.
	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+s.cfg.WebOrigin+
			"; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	if err := s.pages.ExecuteTemplate(w, name, d); err != nil {
		s.log.Warn("render page", "err", err)
	}
}

// errorPage shows a fixed message and a way back; it never repeats input.
func (s *Server) errorPage(w http.ResponseWriter, status int, msg, back string) {
	d := s.base("Something went wrong", false)
	d.Error, d.Back = msg, back
	s.writePage(w, status, "list", d)
}

// signInPage offers each configured provider and comes back to here afterwards.
func (s *Server) signInPage(w http.ResponseWriter, here string) {
	d := s.base("Sign in to continue", false)
	d.Intro = "You need an account to write here. Sign-in creates your account only."
	names := make([]string, 0, len(s.cfg.Providers))
	for p := range s.cfg.Providers {
		names = append(names, string(p))
	}
	sort.Strings(names)
	for _, n := range names {
		d.Items = append(d.Items, item{
			Href: s.self("/auth/" + n + "/start?next=" + url.QueryEscape(here)),
			Link: "Sign in with " + strings.ToUpper(n[:1]) + n[1:], TestID: "signin-" + n,
		})
	}
	s.writePage(w, http.StatusOK, "list", d)
}

// renderForm shows an operation's form with the person's token. Values the person typed come back
// after a refusal, so nothing is lost.
func (s *Server) renderForm(
	w http.ResponseWriter, r *http.Request, p Principal, o op, vals map[string]string, next, msg string, status int,
) {
	d := s.base(o.Title, true)
	d.Intro, d.Error, d.Button, d.Next = s.withLimit(o.Intro), msg, o.Button, next
	d.Action, d.CSRF = s.self("/forms/"+o.Name), p.Session.CSRFToken
	d.Confirm = s.confirmText(r, o, vals)
	if o.Content {
		d.Warning = review.PublicContentWarning
	}
	for _, f := range o.Fields {
		d.Fields = append(d.Fields, fieldView{field: f, Value: vals[f.Name], Choices: s.choicesOf(r, o, f, vals)})
	}
	if o.Name == "wording-fix" {
		d.AsideTitle, d.Aside = s.fixAside(r, p, vals[nameID])
	}
	s.writePage(w, status, "form", d)
}

func (s *Server) pageRoutes() {
	s.mux.HandleFunc("GET /account", s.accountPage)
	s.mux.HandleFunc("GET /account/signals", s.signalsPage)
	s.mux.HandleFunc("GET /account/inbox", s.inboxPage)
	s.mux.HandleFunc("GET /account/moderation", s.moderationPage)
	s.mux.HandleFunc("GET /account/items", s.itemsPage)
}

func (s *Server) inlineForm(p Principal, name, next, label string, hidden ...hiddenField) *inline {
	return &inline{Action: s.self("/forms/" + name), CSRF: p.Session.CSRFToken, Next: next, Label: label, Hidden: hidden}
}

// confirmed adds the confirmation popup (M2-26) to an inline form: its button opens a popup that says what is
// about to happen, and only "Confirm" sends.
func (in *inline) confirmed(id, text string) *inline {
	in.PopID, in.Confirm = "confirm-"+id, text
	return in
}

// loggedPublicly ends every confirmation: a moderator action is public, with its rule and role id.
const loggedPublicly = " It is recorded in the public moderation log with the rule and your role id, never the words."

// confirmText is what the confirmation popup of a moderator action says (M2-26): the action, the item, and the
// rule, and that it is logged publicly. Empty for any other form. A form the moderator fills in on the page
// cannot name an item or rule they have not chosen yet, so then it says "the item and rule you chose".
func (s *Server) confirmText(r *http.Request, o op, vals map[string]string) string {
	target, rule := orElse(vals[nameTarget], "the item you chose"), orElse(vals["rule"], "the rule you chose")
	switch o.Name {
	case "remove":
		return "You are about to remove " + target + " under rule " + rule + "." + loggedPublicly
	case "suspend":
		return "You are about to suspend the writer of " + target + " under rule " + rule + "." + loggedPublicly
	case "undo":
		return s.undoConfirm(r, vals[nameID])
	}
	return ""
}

func orElse(v, alt string) string {
	if v == "" {
		return alt
	}
	return v
}

// undoConfirm names the moderator's own action about to be undone, when write-api can find it.
func (s *Server) undoConfirm(r *http.Request, id string) string {
	text := "You are about to undo your action " + orElse(id, "you chose") + "."
	if s.mod.Actions != nil && itemIDPattern.MatchString(id) {
		if a, err := s.mod.Actions.Get(r.Context(), id); err == nil {
			text = "You are about to undo your " + string(a.Kind) + " of " + a.Target + " under rule " + a.Rule + "."
		}
	}
	return text + loggedPublicly
}

// accountPage is the person's home: links, the warning, and sign out.
func (s *Server) accountPage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	d := s.base("Your account", true)
	d.Warning = review.PublicContentWarning
	d.Items = []item{
		{Href: s.self("/account/inbox"), Link: "Inbox"},
		{Href: s.self("/account/signals"), Link: "Your signals and markup requests"},
		{Href: s.self("/account/items"), Link: "Your comments and suggested edits (withdraw)"},
		{Href: s.self("/forms/name?next=" + url.QueryEscape(s.self("/account"))), Link: "Display name (private to you)"},
	}
	if roles, err := s.ActiveRoles(r.Context(), p.Account.ID); err == nil {
		for _, role := range roles {
			if role == write.RoleModerator {
				d.Items = append(d.Items, item{Href: s.self("/account/moderation"), Link: "Moderator queue"})
			}
		}
	}
	d.Intro = "Signed in as " + p.Account.DisplayName + ". Pages show a per-bill pseudonym, never this name."
	d.Form = s.inlineForm(p, "signout", s.cfg.WebURL, "Sign out")
	s.writePage(w, http.StatusOK, "list", d)
}

// fetchJSON reads one of the person's own lists through the mux. It answers the failure itself.
func (s *Server) fetchJSON(w http.ResponseWriter, r *http.Request, path, what string, dst any) bool {
	status, _, out := s.dispatch(r, http.MethodGet, path, nil, "")
	switch {
	case status == http.StatusForbidden || status == http.StatusUnauthorized:
		s.errorPage(w, http.StatusForbidden, "This page is not for your account.", s.self("/account"))
	case status != http.StatusOK || json.Unmarshal(out, dst) != nil:
		s.errorPage(w, http.StatusServiceUnavailable, what+" is unavailable right now.", s.self("/account"))
	default:
		return true
	}
	return false
}

type signalEntry struct {
	Item struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"item"`
	Value string `json:"value"`
}

// signalsPage lists the person's own signals and markup requests, each with a withdraw button.
func (s *Server) signalsPage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	var page struct {
		Items []signalEntry `json:"items"`
	}
	if !s.fetchJSON(w, r, "/v1/me/signals", "Your signals list", &page) {
		return
	}
	here := s.self("/account/signals")
	d := s.base("Your signals and markup requests", true)
	d.Intro, d.ListID = "Only you can see this list.", "my-signals"
	withdraw := map[string]string{
		"support": "unsupport", "bill_signal": "bill-withdraw", "markup_request": "markup-withdraw",
	}
	for _, e := range page.Items {
		it := item{Text: signalLabel(e)}
		if name, ok := withdraw[e.Item.Kind]; ok {
			it.Form = s.inlineForm(p, name, here, "Withdraw", hiddenField{Name: nameID, Value: e.Item.ID})
		}
		d.Items = append(d.Items, it)
	}
	if len(page.Items) == 0 {
		d.Items = []item{{Text: "Nothing yet."}}
	}
	s.writePage(w, http.StatusOK, "list", d)
}

func signalLabel(e signalEntry) string {
	switch e.Item.Kind {
	case "support":
		return "Support for suggested edit " + e.Item.ID
	case "bill_signal":
		return strings.ToUpper(e.Value[:1]) + e.Value[1:] + " on bill " + e.Item.ID
	case "markup_request":
		return "Markup requested for bill " + e.Item.ID
	case "rider_tag":
		return "Rider section " + e.Item.ID + " on your Oppose"
	case "oppose_reason":
		return "Reason on your Oppose: " + e.Item.ID
	}
	return e.Item.Kind + " " + e.Item.ID
}

// inboxPage lists updates to the person's own items and signals. Titles come from templates.
func (s *Server) inboxPage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	var page struct {
		Items []struct {
			Cursor  string `json:"cursor"`
			Day     string `json:"day"`
			Address string `json:"address"`
			Title   string `json:"title"`
		} `json:"items"`
	}
	if !s.fetchJSON(w, r, "/v1/me/notifications", "Your inbox", &page) {
		return
	}
	d := s.base("Inbox", true)
	d.ListID = "inbox"
	for _, n := range page.Items {
		d.Items = append(d.Items, item{
			Text: n.Day + " · ", Href: strings.TrimRight(s.cfg.WebURL, "/") + webPath(n.Address), Link: n.Title,
		})
	}
	if len(page.Items) == 0 {
		d.Items = []item{{Text: "No updates."}}
	} else {
		d.Form = s.inlineForm(p, "mark-read", s.self("/account/inbox"), "Mark all as read",
			hiddenField{Name: nameCursor, Value: page.Items[0].Cursor})
	}
	d.Back = strings.TrimRight(s.cfg.WebURL, "/") + "/inbox"
	s.writePage(w, http.StatusOK, "list", d)
}

// moderationPage is the moderator's work: the open flags, each with a link to the flagged item; the moderator's
// own actions with Undo inside the window; and forms to remove an item or suspend its writer by reference
// (comment/<id>, thread/<id>, suggestion/<id>), which is the no-script way to act on an unflagged item (M2-24).
func (s *Server) moderationPage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	var page struct {
		Items []struct {
			ID     string `json:"id"`
			Target string `json:"target"`
			Rule   string `json:"rule"`
			Day    string `json:"day"`
			State  string `json:"state"`
			Page   string `json:"page"`
		} `json:"items"`
	}
	if !s.fetchJSON(w, r, "/v1/moderator/flags", "The queue", &page) {
		return
	}
	here := s.self("/account/moderation")
	d := s.base("Moderator queue", true)
	d.ListID = "flags"
	web := strings.TrimRight(s.cfg.WebURL, "/")
	for _, f := range page.Items {
		it := item{Text: f.Day + " · " + f.Target + " · rule " + f.Rule + " · " + f.State + " "}
		if f.Page != "" {
			it.Href, it.Link, it.TestID = web+f.Page, "Open the item", "flag-item"
		}
		d.Items = append(d.Items, it)
		if f.State != "open" {
			continue
		}
		d.Items = append(d.Items, item{
			Text: "· ", Href: s.self("/forms/remove?next=" + url.QueryEscape(here) + "&target=" + url.QueryEscape(f.Target) +
				"&rule=" + url.QueryEscape(f.Rule) + "&flag_id=" + url.QueryEscape(f.ID)),
			Link: "Remove…", Form: s.inlineForm(p, "dismiss-flag", here, "Dismiss", hiddenField{Name: nameID, Value: f.ID}).
				confirmed(f.ID, "You are about to dismiss the flag on "+f.Target+" (rule "+f.Rule+")."+loggedPublicly),
		})
	}
	if len(page.Items) == 0 {
		d.Items = []item{{Text: "No flags."}}
	}
	d.Extra = s.moderatorExtras(w, r, p, here)
	s.writePage(w, http.StatusOK, "list", d)
}

// moderatorExtras lists the moderator's own actions and the by-reference forms.
func (s *Server) moderatorExtras(_ http.ResponseWriter, r *http.Request, _ Principal, here string) []item {
	next := url.QueryEscape(here)
	out := []item{
		{
			Text: "Act on an item by its reference: ", Href: s.self("/forms/remove?next=" + next),
			Link: "Remove an item", TestID: "remove-by-reference",
		},
		{
			Href: s.self("/forms/suspend?next=" + next), Link: "Suspend an item's writer",
			TestID: "suspend-by-reference",
		},
	}
	if s.mod.Actions == nil {
		return out
	}
	var acts struct {
		Items []struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			Target    string `json:"target"`
			Rule      string `json:"rule"`
			At        string `json:"at"`
			Undoable  bool   `json:"undoable"`
			Undone    bool   `json:"undone"`
			UndoUntil string `json:"undo_until"`
		} `json:"items"`
	}
	status, _, body := s.dispatch(r, http.MethodGet, "/v1/moderator/actions", nil, "")
	if status != http.StatusOK || json.Unmarshal(body, &acts) != nil {
		return out
	}
	for _, a := range acts.Items {
		it := item{
			Text:   "Your " + a.Kind + " · " + a.Target + " · rule " + a.Rule + " · " + a.At[:10] + " ",
			TestID: testIDAction,
		}
		switch {
		case a.Undone:
			it.Text += "· undone"
		case a.Undoable:
			it.Href = s.self("/forms/undo?next=" + url.QueryEscape(here) + "&id=" + url.QueryEscape(a.ID))
			it.Link = "Undo (until " + a.UndoUntil[:10] + ")"
		case a.Kind == "dismissal":
			it.Text += "· a dismissal cannot be undone"
		default:
			it.Text += "· the window to undo has closed"
		}
		out = append(out, it)
	}
	return out
}

// fixAside shows the pending wording fix beside the current words, to the author only: anyone else gets
// nothing (the read answers 404). It is the no-script way to read a fix before deciding (M2-24).
func (s *Server) fixAside(r *http.Request, _ Principal, id string) (string, []item) {
	if id == "" || !pathValuePattern.MatchString(id) {
		return "", nil
	}
	status, _, body := s.dispatch(r, http.MethodGet, "/v1/suggestions/"+id+"/wording-fix", nil, "")
	if status != http.StatusOK {
		return "", nil
	}
	var fix struct {
		Title       string `json:"title"`
		Replacement string `json:"replacement"`
		Reason      string `json:"reason"`
	}
	if json.Unmarshal(body, &fix) != nil {
		return "", nil
	}
	cur, err := s.review.Reader.GetSuggestion(r.Context(), id)
	if err != nil {
		return "", nil
	}
	return "The steward's offered wording, beside yours", []item{
		{Text: "Your title: " + cur.Title + " | offered: " + fix.Title},
		{Text: "Your replacement: " + cur.Replacement + " | offered: " + fix.Replacement},
		{Text: "Your reason: " + cur.Reason + " | offered: " + fix.Reason},
	}
}

// testIDAction marks a line of the moderator's own action history.
const testIDAction = "action"

// withLimit fills the line limit of suggested edits (Config.SuggestionMaxLines) into a form's text, so the
// words on the page are the setting's, not a copy of it.
func (s *Server) withLimit(text string) string {
	if n := s.cfg.SuggestionMaxLines; n > 0 {
		return strings.ReplaceAll(text, "{limit}", "A suggested edit covers at most "+strconv.Itoa(n)+
			" lines; a steward may cover more, but more than "+
			strconv.Itoa(n)+" lines reads poorly on a phone.")
	}
	return strings.ReplaceAll(text, "{limit}", "A long suggested edit reads poorly on a phone.")
}

// webPath is the page of a notification's address: the API path without its version prefix, since the web
// app mirrors the API paths (/v1/suggestions/<id> is /suggestions/<id>, M2-25).
func webPath(address string) string {
	return strings.TrimPrefix(address, "/v1")
}
