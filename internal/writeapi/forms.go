package writeapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Forms (M2-15). The no-script path (the app calls write-api by fetch with CORS when scripts run): a
// plain HTML form cannot send JSON or the anti-forgery header. So write-api serves its own forms: each
// page holds the person's per-session token, and its POST (form-encoded) is turned into the same JSON
// request the contract defines and dispatched through the mux, so every barrier of HandleWrite runs
// unchanged on the translated request. Scripts are not needed.

const (
	// maxFormBytes bounds a form body: replacement text up to 8000 characters at 4 bytes, plus the rest.
	maxFormBytes = 64 << 10
	// nextField and csrfField are reserved form field names.
	nextField = "_next"
	csrfField = "_csrf"
)

func (s *Server) formRoutes() {
	s.mux.HandleFunc("GET /forms/{op}", s.formPage)
	s.mux.HandleFunc("POST /forms/{op}", s.formSubmit)
}

// nextURL returns where to send the person after a form: an address on the web host (or this
// service), else the web host's start page. Anything else is dropped, so a link cannot make
// write-api redirect to another site.
func (s *Server) nextURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || !s.ownOrigin(u.Scheme+"://"+u.Host) {
		return s.cfg.WebURL
	}
	return u.String()
}

// ownOrigin reports whether o is the web host's origin or this service's.
func (s *Server) ownOrigin(o string) bool {
	if o == s.cfg.WebOrigin {
		return true
	}
	pu, err := url.Parse(s.cfg.PublicURL)
	return err == nil && o == pu.Scheme+"://"+pu.Host
}

// withWritten adds the written=<op> marker the web host turns into a notice, and item=<id> when the
// write was about one item (a suggested edit, a bill), so a page can show that item's control as
// selected without scripts; it holds no count.
func withWritten(next, name, item string) string {
	u, err := url.Parse(next)
	if err != nil {
		return next
	}
	q := u.Query()
	q.Set("written", name)
	if item != "" && pathValuePattern.MatchString(item) {
		q.Set("item", item)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// formPage shows one form, or the sign-in choice when there is no session.
func (s *Server) formPage(w http.ResponseWriter, r *http.Request) {
	o, ok := lookupOp(r.PathValue("op"))
	if !ok {
		s.errorPage(w, http.StatusNotFound, "There is no such form.", s.cfg.WebURL)
		return
	}
	q := r.URL.Query()
	next := s.nextURL(q.Get("next"))
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	vals := map[string]string{}
	for _, f := range o.Fields {
		vals[f.Name] = q.Get(f.Name)
	}
	if o.Name == opBillOppose && !q.Has(nameReasons) && !q.Has(nameRiders) {
		// Choosing Oppose again starts from what the person already picked.
		s.ownOpposeChoices(r, vals)
	}
	if o.Name == "suggest" && !q.Has("replacement") && s.review.Text != nil {
		// A new replacement starts from the official words it would replace, so the person edits them
		// instead of writing from nothing (M2-22, operator round 3).
		vals["replacement"] = s.officialWords(r.Context(), vals)
	}
	s.renderForm(w, r, p, o, vals, next, s.stewardFixNote(r, o, vals), http.StatusOK)
}

// stewardFixNote is the sentence a steward form opens with while a wording fix waits for the author's
// decision (M2-26); empty for any other form or state.
func (s *Server) stewardFixNote(r *http.Request, o op, vals map[string]string) string {
	if o.Name != "steward" || !pathValuePattern.MatchString(vals[nameID]) {
		return ""
	}
	x, err := s.review.Reader.GetSuggestion(r.Context(), vals[nameID])
	if err != nil || x.StewardReview != data.StewardWordingFixPending {
		return ""
	}
	return StewardFixPendingMessage
}

// readForm checks the Origin and the media type and parses the post. It answers itself on failure.
func (s *Server) readForm(w http.ResponseWriter, r *http.Request) bool {
	// Origin is the first barrier, as on every write: the page must be the web host's or this service's.
	if o := r.Header.Get("Origin"); o == "" || !s.ownOrigin(o) {
		s.count(r, "refused", BarrierOrigin)
		s.errorPage(w, http.StatusForbidden, "This request did not come from the product's own pages.", s.cfg.WebURL)
		return false
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/x-www-form-urlencoded" {
		s.errorPage(w, http.StatusUnsupportedMediaType, "This form was not sent as a form.", s.cfg.WebURL)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		s.errorPage(w, http.StatusRequestEntityTooLarge, "That is more than a form can hold.", s.cfg.WebURL)
		return false
	}
	return true
}

// formSubmit translates a form post into the contract's JSON request and runs it through the mux.
func (s *Server) formSubmit(w http.ResponseWriter, r *http.Request) {
	o, ok := lookupOp(r.PathValue("op"))
	if !ok {
		s.errorPage(w, http.StatusNotFound, "There is no such form.", s.cfg.WebURL)
		return
	}
	if !s.readForm(w, r) {
		return
	}
	next := s.nextURL(r.PostForm.Get(nextField))
	vals := postedValues(o, r.PostForm)
	p, ok := s.pagePrincipal(w, r)
	if !ok {
		return
	}
	path, body, msg := buildRequest(o, vals)
	if msg != "" {
		s.renderForm(w, r, p, o, vals, next, msg, http.StatusBadRequest)
		return
	}
	status, hdr, out := s.dispatch(r, o.Method, path, body, r.PostForm.Get(csrfField))
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		var prob problemBody
		_ = json.Unmarshal(out, &prob)
		s.renderForm(w, r, p, o, vals, next, problemMessage(o, status, prob), status)
		return
	}
	for _, c := range hdr.Values("Set-Cookie") {
		w.Header().Add("Set-Cookie", c)
	}
	w.Header().Set("Location", withWritten(s.landing(o, next, out), o.Name, itemOf(o, vals)))
	w.WriteHeader(http.StatusSeeOther)
}

// postedValues reads the fields of a form post; a set of check boxes is its choices joined by commas.
func postedValues(o op, post url.Values) map[string]string {
	vals := map[string]string{}
	for _, f := range o.Fields {
		vals[f.Name] = post.Get(f.Name)
		if f.Kind == kindChecks {
			vals[f.Name] = strings.Join(post[f.Name], ",")
		}
	}
	// Rider sections hide until the reason unrelated riders is checked; a pick left under it is not sent.
	if o.Name == opBillOppose && !slices.Contains(splitChoices(vals[nameReasons]), data.ReasonUnrelatedRiders) {
		vals[nameRiders] = ""
	}
	return vals
}

// itemOf is the id the form's path names, for the return marker of a form made on one item; empty for a
// form that creates something (its answer's page is the landing).
func itemOf(o op, vals map[string]string) string {
	if o.Created != "" {
		return ""
	}
	for _, f := range o.Fields {
		if f.Path && f.Name == nameID {
			return vals[nameID]
		}
	}
	// A flag, removal, or suspension names its item as "<kind>/<id>": the id marks the control that was used.
	if _, id, ok := strings.Cut(vals[nameTarget], "/"); ok {
		return id
	}
	return ""
}

// landing is where a successful form goes: the new item's page for a thread or suggested edit, else next.
func (s *Server) landing(o op, next string, out []byte) string {
	if o.Created == "" {
		return next
	}
	var made struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(out, &made) != nil || !pathValuePattern.MatchString(made.ID) {
		return next
	}
	if o.Created == createdSubscription {
		// The page keeps the subscription id on this device to turn it off later.
		u, err := url.Parse(next)
		if err != nil {
			return next
		}
		q := u.Query()
		q.Set("sub", made.ID)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return strings.TrimRight(s.cfg.WebURL, "/") + "/" + o.Created + "s/" + made.ID
}

// buildRequest returns the API path and the JSON body of a form, or a message for the person.
func buildRequest(o op, vals map[string]string) (string, []byte, string) {
	path := o.Path
	body := map[string]any{}
	maps.Copy(body, o.Fixed)
	for _, f := range o.Fields {
		if f.Multi {
			if list := splitChoices(vals[f.Name]); len(list) > 0 {
				setNested(body, f.JSON, list)
			}
			continue
		}
		val, keep, msg := fieldValue(f, vals[f.Name])
		if msg != "" {
			return "", nil, msg
		}
		switch {
		case f.Path:
			path = strings.ReplaceAll(path, "{"+f.Name+"}", url.PathEscape(vals[f.Name]))
		case f.JSON != "" && keep:
			setNested(body, f.JSON, val)
		}
	}
	if len(body) == 0 {
		return path, emptyBody(o), ""
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", nil, "That could not be sent."
	}
	return path, b, ""
}

// emptyBody is the body of a form that sent no field. A JSON route whose fields are all optional still needs a
// JSON body: without one the route answers 415, which the page showed as "unavailable" (a dismissal with no
// reason, M2-24).
func emptyBody(o op) []byte {
	if o.Method != http.MethodDelete && hasBodyField(o) {
		return []byte("{}")
	}
	return nil
}

// hasBodyField reports whether the form has a field that goes into the request body.
func hasBodyField(o op) bool {
	for _, f := range o.Fields {
		if f.JSON != "" {
			return true
		}
	}
	return false
}

// splitChoices is the list a kindChecks value holds.
func splitChoices(v string) []string {
	var out []string
	for c := range strings.SplitSeq(v, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// fieldValue checks one field. keep is false for an empty optional field, which is left out of the body.
func fieldValue(f field, raw string) (val any, keep bool, msg string) {
	label := f.Label
	if label == "" {
		label = f.Name
	}
	v := raw
	if f.Kind != kindTextarea {
		v = strings.TrimSpace(v)
	}
	if msg := checkValue(f, label, v); msg != "" {
		return nil, false, msg
	}
	switch {
	case v == "":
		return v, f.Keep, ""
	case f.Int:
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return nil, false, label + " must be a whole number, 1 or more."
		}
		return n, true, ""
	}
	return v, true, ""
}

func checkValue(f field, label, v string) string {
	switch {
	case v == "" && f.Required:
		return label + " is required."
	case f.Limit > 0 && len([]rune(v)) > f.Limit:
		return label + " is longer than " + strconv.Itoa(f.Limit) + " characters."
	case f.Path && !pathValuePattern.MatchString(v):
		return "That address is not valid."
	}
	return ""
}

func setNested(m map[string]any, dotted string, v any) {
	head, rest, nested := strings.Cut(dotted, ".")
	if !nested {
		m[head] = v
		return
	}
	sub, ok := m[head].(map[string]any)
	if !ok {
		sub = map[string]any{}
		m[head] = sub
	}
	setNested(sub, rest, v)
}

// captured is the answer of a dispatched request.
type captured struct {
	hdr    http.Header
	status int
	body   bytes.Buffer
}

func (c *captured) Header() http.Header { return c.hdr }

func (c *captured) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
}

func (c *captured) Write(b []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	return c.body.Write(b) //nolint:wrapcheck // bytes.Buffer never fails
}

// dispatch runs a request through the mux as the contract defines it: the person's cookie, the web
// host's Origin (already checked on the real request), and the token as the header the barrier reads.
func (s *Server) dispatch(r *http.Request, method, path string, body []byte, csrf string) (int, http.Header, []byte) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(r.Context(), method, path, rd)
	if err != nil {
		return http.StatusBadRequest, http.Header{}, nil
	}
	req.RemoteAddr = r.RemoteAddr
	if h := s.cfg.ClientIPHeader; h != "" {
		req.Header.Set(h, r.Header.Get(h))
	}
	if c := r.Header.Get("Cookie"); c != "" {
		req.Header.Set("Cookie", c)
	}
	req.Header.Set("Origin", s.cfg.WebOrigin)
	req.Header.Set(headerCSRF, csrf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := &captured{hdr: http.Header{}}
	s.mux.ServeHTTP(c, req)
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.status, c.hdr, c.body.Bytes()
}

// ownMessage reports whether a form's 409 is explained by the handler's own words (M2-24): the moderation and
// steward forms, where the state that refused is the whole story.
func ownMessage(o op) bool {
	switch o.Name {
	case "remove", "suspend", "dismiss-flag", "undo", "steward", "revise":
		return true
	}
	return false
}

// conflictMessage says why a 409 happened, per form.
func conflictMessage(o op) string {
	switch {
	case o.Name == "withdraw-suggestion":
		return "Other people have supported or commented on this suggested edit, so it can no longer be withdrawn."
	case strings.HasPrefix(o.Name, "bill"):
		return "Review of this bill is closed, so signals are frozen."
	case o.Name == "markup-request":
		return "This bill cannot take a markup request now."
	case o.Name == "wording-fix":
		return "The offered wording no longer fits your latest revision. Ask the steward to offer it again."
	}
	return "That conflicts with the current state of the item. Reload the page and try again."
}

// conflictReply says why a 409 happened: the handler's own words where they explain it (M2-24), the plain
// sentence of a pending wording fix as it stands (M2-26), else the form's general reason.
func conflictReply(o op, p problemBody) string {
	if p.Detail == StewardFixPendingMessage {
		return p.Detail
	}
	if p.Detail != "" && ownMessage(o) {
		return "That was not done: " + p.Detail + "."
	}
	return conflictMessage(o)
}

// problemMessage says what happened in words for a person. It never repeats what they wrote.
func problemMessage(o op, status int, p problemBody) string {
	if status == http.StatusConflict {
		return conflictReply(o, p)
	}
	if p.Type == typeBarrier {
		return "This page expired. Send it again."
	}
	// The detail of a refusal is fixed text written by a handler (never input), so it can say what to change.
	if p.Detail != "" && status == http.StatusBadRequest {
		return "That was not accepted: " + p.Detail + "."
	}
	if p.Detail != "" && status == http.StatusForbidden {
		return "You are not allowed to do that: " + p.Detail + "."
	}
	messages := map[int]string{
		http.StatusUnauthorized:    "Your session ended. Sign in again.",
		http.StatusForbidden:       "You are not allowed to do that.",
		http.StatusNotFound:        "That item is not there, or it is not yours to change.",
		http.StatusTooManyRequests: "You are sending too much too fast. Wait a minute and try again.",
		http.StatusBadRequest:      "That was not accepted. Check the fields.",
	}
	if m, ok := messages[status]; ok {
		return m
	}
	return "This is unavailable right now. Try again soon."
}

// signInReturn is where signing in from this request comes back to: the form or page itself on a GET, except
// that the account link of a page names the page it started from (M2-22); a post comes back to its next address.
func (s *Server) signInReturn(r *http.Request) string {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/account" && r.URL.Query().Get("next") != "":
		return s.nextURL(r.URL.Query().Get("next"))
	case r.Method == http.MethodGet:
		return s.self(r.URL.RequestURI())
	case r.PostForm.Get(nextField) != "":
		return s.nextURL(r.PostForm.Get(nextField))
	}
	return s.cfg.WebURL
}

// pagePrincipal returns the signed-in person, or shows the sign-in choice and reports false. The
// sign-in link comes back to this page when it is a GET.
func (s *Server) pagePrincipal(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	p, err := s.sessionFor(r)
	switch {
	case err == nil && p.Account.Status != write.AccountActive:
		s.errorPage(w, http.StatusForbidden, "This account is suspended.", s.cfg.WebURL)
	case err == nil:
		return p, true
	case errors.Is(err, data.ErrNotFound):
		s.signInPage(w, s.signInReturn(r))
	default:
		s.log.WarnContext(r.Context(), "session lookup failed", "err", err)
		s.errorPage(w, http.StatusServiceUnavailable, "This is unavailable right now. Try again soon.", s.cfg.WebURL)
	}
	return Principal{}, false
}
