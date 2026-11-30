// Package localidp is a local-only stand-in OAuth identity provider. It
// implements write.IdentityProvider for local, memory, and CI targets. A
// browser is sent to a plain HTML page that lists fake principals; choosing
// one issues a single-use authorization code. There are no passwords, no
// real accounts, and no network calls to any provider. It is never imported
// by a gcp build; fake principals only.
package localidp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	defaultCodeTTL = 2 * time.Minute
	maxCodes       = 1000
	codeBytes      = 32
)

// pathPattern limits the mount prefix to URL-safe path characters, so it
// can be used as a ServeMux pattern without escaping.
var pathPattern = regexp.MustCompile(`^/[A-Za-z0-9._~/-]+$`)

// Principal is one fake sign-in identity offered on the picker.
type Principal struct {
	Subject string // e.g. "standin-tester"; unique and non-empty
	Label   string // shown on the picker
}

// Config is the stand-in's configuration. New validates it without I/O.
type Config struct {
	BaseURL    string           // public base URL of write-api, e.g. http://localhost:8081 (no trailing slash)
	Path       string           // mount prefix, e.g. /standin/google (no trailing slash)
	Principals []Principal      // at least one; unique non-empty Subject
	CodeTTL    time.Duration    // zero means 2 minutes
	Now        func() time.Time // nil means time.Now
}

// IDP is the stand-in identity provider. It is safe for concurrent use.
type IDP struct {
	baseURL    string
	path       string
	principals []Principal
	subjects   map[string]struct{}
	ttl        time.Duration
	now        func() time.Time
	picker     *template.Template
	handler    http.Handler

	mu    sync.Mutex
	codes map[string]pending // code -> pending sign-in; guarded by mu
}

// pending is one issued code, held until Exchange or expiry.
type pending struct {
	subject     string
	nonce       string
	challenge   string
	redirectURI string
	expiry      time.Time
}

// New validates cfg and returns a stand-in. It performs no I/O.
func New(cfg Config) (*IDP, error) {
	if err := checkBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}
	if !pathPattern.MatchString(cfg.Path) || strings.HasSuffix(cfg.Path, "/") {
		return nil, fmt.Errorf("localidp: path %q: %w", cfg.Path, data.ErrInvalid)
	}
	subjects, err := checkPrincipals(cfg.Principals)
	if err != nil {
		return nil, err
	}
	ttl := cfg.CodeTTL
	if ttl == 0 {
		ttl = defaultCodeTTL
	}
	if ttl < 0 {
		return nil, fmt.Errorf("localidp: code ttl %s: %w", ttl, data.ErrInvalid)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	picker, err := parsePage()
	if err != nil {
		return nil, err
	}

	p := &IDP{
		baseURL:    cfg.BaseURL,
		path:       cfg.Path,
		principals: slices.Clone(cfg.Principals),
		subjects:   subjects,
		ttl:        ttl,
		now:        now,
		picker:     picker,
		codes:      make(map[string]pending),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+cfg.Path+"/authorize", p.authorize)
	mux.HandleFunc("GET "+cfg.Path+"/pick", p.pick)
	p.handler = mux
	return p, nil
}

// checkPrincipals requires at least one principal with a unique non-empty
// Subject and returns the set of subjects.
func checkPrincipals(principals []Principal) (map[string]struct{}, error) {
	if len(principals) == 0 {
		return nil, fmt.Errorf("localidp: no principals: %w", data.ErrInvalid)
	}
	subjects := make(map[string]struct{}, len(principals))
	for _, pr := range principals {
		if pr.Subject == "" {
			return nil, fmt.Errorf("localidp: empty principal subject: %w", data.ErrInvalid)
		}
		if _, dup := subjects[pr.Subject]; dup {
			return nil, fmt.Errorf("localidp: duplicate principal %q: %w", pr.Subject, data.ErrInvalid)
		}
		subjects[pr.Subject] = struct{}{}
	}
	return subjects, nil
}

// Handler serves the picker and the pick redirect. Mount it on Path + "/".
func (p *IDP) Handler() http.Handler {
	return p.handler
}

// AuthorizeURL returns the stand-in's authorize address for req.
func (p *IDP) AuthorizeURL(req write.AuthRequest) string {
	return p.baseURL + p.path + "/authorize?" + authQuery(req).Encode()
}

// Exchange trades a code and its PKCE verifier for the claims. The code is
// deleted on every call, so it works once. It returns an error wrapping
// data.ErrInvalid when the code is unknown, expired, or used with the wrong
// verifier or redirect URI.
func (p *IDP) Exchange(ctx context.Context, code, verifier, redirectURI string) (write.Claims, error) {
	now := p.now()

	p.mu.Lock()
	defer p.mu.Unlock()

	pend, ok := p.codes[code]
	delete(p.codes, code)
	p.sweepLocked(now)
	if err := ctx.Err(); err != nil {
		return write.Claims{}, fmt.Errorf("exchange: %w", err)
	}
	if !ok {
		return write.Claims{}, fmt.Errorf("exchange: unknown code: %w", data.ErrInvalid)
	}
	if !now.Before(pend.expiry) {
		return write.Claims{}, fmt.Errorf("exchange: expired code: %w", data.ErrInvalid)
	}
	if redirectURI != pend.redirectURI {
		return write.Claims{}, fmt.Errorf("exchange: redirect uri differs: %w", data.ErrInvalid)
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(got), []byte(pend.challenge)) != 1 {
		return write.Claims{}, fmt.Errorf("exchange: verifier does not match: %w", data.ErrInvalid)
	}
	return write.Claims{Subject: pend.subject, Nonce: pend.nonce}, nil
}

// authorize shows the picker page for a valid sign-in request.
func (p *IDP) authorize(w http.ResponseWriter, r *http.Request) {
	req, ok := parseAuthQuery(r.URL.Query())
	if !ok {
		http.Error(w, "bad request: missing or invalid sign-in parameters", http.StatusBadRequest)
		return
	}
	links := make([]pageLink, 0, len(p.principals))
	for _, pr := range p.principals {
		q := authQuery(req)
		q.Set("principal", pr.Subject)
		links = append(links, pageLink{Label: pr.Label, Href: p.path + "/pick?" + q.Encode()})
	}
	writePage(w, p.picker, links)
}

// pick issues a code for the chosen principal and redirects back to the
// client with code and state in the query string.
func (p *IDP) pick(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req, ok := parseAuthQuery(q)
	if !ok {
		http.Error(w, "bad request: missing or invalid sign-in parameters", http.StatusBadRequest)
		return
	}
	subject := q.Get("principal")
	if _, known := p.subjects[subject]; !known {
		http.Error(w, "bad request: unknown principal", http.StatusBadRequest)
		return
	}
	target, ok := absoluteHTTPURL(req.RedirectURI)
	if !ok {
		http.Error(w, "bad request: redirect_uri must be an absolute http or https URL", http.StatusBadRequest)
		return
	}
	code, err := newCode()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	now := p.now()
	p.mu.Lock()
	p.sweepLocked(now)
	if len(p.codes) >= maxCodes {
		p.mu.Unlock()
		http.Error(w, "stand-in busy: too many pending sign-ins", http.StatusServiceUnavailable)
		return
	}
	p.codes[code] = pending{
		subject:     subject,
		nonce:       req.Nonce,
		challenge:   req.CodeChallenge,
		redirectURI: req.RedirectURI,
		expiry:      now.Add(p.ttl),
	}
	p.mu.Unlock()

	back := target.Query()
	back.Set("code", code)
	back.Set("state", req.State)
	target.RawQuery = back.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

// sweepLocked deletes expired codes. The caller holds p.mu.
func (p *IDP) sweepLocked(now time.Time) {
	for code, pend := range p.codes {
		if !now.Before(pend.expiry) {
			delete(p.codes, code)
		}
	}
}

// authQuery is the query that carries one sign-in request.
func authQuery(req write.AuthRequest) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"code_challenge_method": {"S256"},
		"redirect_uri":          {req.RedirectURI},
		"state":                 {req.State},
		"nonce":                 {req.Nonce},
		"code_challenge":        {req.CodeChallenge},
	}
}

// parseAuthQuery checks the sign-in parameters every stand-in route needs.
func parseAuthQuery(q url.Values) (write.AuthRequest, bool) {
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		return write.AuthRequest{}, false
	}
	req := write.AuthRequest{
		RedirectURI:   q.Get("redirect_uri"),
		State:         q.Get("state"),
		Nonce:         q.Get("nonce"),
		CodeChallenge: q.Get("code_challenge"),
	}
	if req.RedirectURI == "" || req.State == "" || req.Nonce == "" || req.CodeChallenge == "" {
		return write.AuthRequest{}, false
	}
	return req, true
}

// absoluteHTTPURL parses s and reports whether it is an absolute http or https URL.
func absoluteHTTPURL(s string) (*url.URL, bool) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return u, true
}

// checkBaseURL requires an absolute http or https base with no trailing slash.
func checkBaseURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		strings.HasSuffix(s, "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("localidp: base url %q: %w", s, data.ErrInvalid)
	}
	return nil
}

// newCode returns a random authorization code of codeBytes bytes, base64url encoded.
func newCode() (string, error) {
	var b [codeBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("localidp: random code: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
