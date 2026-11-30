package localidp_test

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localidp"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	testBase     = "http://localhost:8081"
	testPath     = "/standin/google"
	testRedirect = "https://app.example.test/auth/callback"
	testVerifier = "verifier-0123456789-abcdefghijklmnopqrstuvwxyz-ABCDEF"
	testSubject  = "standin-tester"
)

var hrefPattern = regexp.MustCompile(`href="([^"]+)"`)

// testPrincipals returns a fresh principal list for each config.
func testPrincipals() []localidp.Principal {
	return []localidp.Principal{
		{Subject: testSubject, Label: "Stand-in tester"},
		{Subject: "standin-reviewer", Label: "Stand-in reviewer"},
	}
}

// testClock is a fake clock. Tests use it from one goroutine only.
type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time { return c.now }

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func newAuthReq() write.AuthRequest {
	return write.AuthRequest{
		RedirectURI:   testRedirect,
		State:         "state-1",
		Nonce:         "nonce-1",
		CodeChallenge: challenge(testVerifier),
	}
}

func newIDP(t *testing.T, clock *testClock) *localidp.IDP {
	t.Helper()
	cfg := localidp.Config{BaseURL: testBase, Path: testPath, Principals: testPrincipals()}
	if clock != nil {
		cfg.Now = clock.Now
		cfg.CodeTTL = 2 * time.Minute
	}
	idp, err := localidp.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return idp
}

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	return rec
}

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

// issue picks subject through the pick route and returns the code it issued.
func issue(t *testing.T, idp *localidp.IDP, subject string, req write.AuthRequest) string {
	t.Helper()
	q := authQuery(req)
	q.Set("principal", subject)
	rec := get(t, idp.Handler(), testPath+"/pick?"+q.Encode())
	if rec.Code != http.StatusFound {
		t.Fatalf("pick status = %d, want %d", rec.Code, http.StatusFound)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != testRedirect {
		t.Fatalf("redirect target = %q, want %q", got, testRedirect)
	}
	if got := loc.Query().Get("state"); got != req.State {
		t.Fatalf("state = %q, want %q", got, req.State)
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatal("redirect has no code")
	}
	return code
}

func TestFullFlow(t *testing.T) {
	t.Parallel()
	idp := newIDP(t, nil)
	req := newAuthReq()

	pickHref := authorizePage(t, idp, req)
	code := pickRedirectCode(t, idp, pickHref, req.State)

	claims, err := idp.Exchange(t.Context(), code, testVerifier, testRedirect)
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if claims.Subject != testSubject || claims.Nonce != req.Nonce {
		t.Fatalf("claims = %+v", claims)
	}

	if _, err := idp.Exchange(t.Context(), code, testVerifier, testRedirect); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("second Exchange err = %v, want ErrInvalid", err)
	}
}

// authorizePage fetches the picker from AuthorizeURL, checks it, and returns
// the pick address of the tester principal.
func authorizePage(t *testing.T, idp *localidp.IDP, req write.AuthRequest) string {
	t.Helper()
	u, err := url.Parse(idp.AuthorizeURL(req))
	if err != nil {
		t.Fatalf("parse AuthorizeURL: %v", err)
	}
	if u.Path != testPath+"/authorize" {
		t.Fatalf("authorize path = %q", u.Path)
	}
	rec := get(t, idp.Handler(), u.RequestURI())
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", got)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<title>Stand-in sign-in (local only)</title>") {
		t.Fatal("page title missing")
	}
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Fatal("page contains a script")
	}

	for _, m := range hrefPattern.FindAllStringSubmatch(body, -1) {
		href := html.UnescapeString(m[1])
		if strings.Contains(href, "principal="+testSubject) {
			return href
		}
	}
	t.Fatal("no pick link for the tester principal")
	return ""
}

// pickRedirectCode follows a pick address and returns the code in the redirect.
func pickRedirectCode(t *testing.T, idp *localidp.IDP, pickHref, state string) string {
	t.Helper()
	picked := get(t, idp.Handler(), pickHref)
	if picked.Code != http.StatusFound {
		t.Fatalf("pick status = %d, want %d", picked.Code, http.StatusFound)
	}
	loc, err := url.Parse(picked.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != state {
		t.Fatalf("redirect query = %q", loc.RawQuery)
	}
	return code
}

func TestExchangeFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		verifier string
		redirect string
		code     string // empty means the issued code
		advance  time.Duration
	}{
		{name: "wrong verifier", verifier: "not-the-verifier", redirect: testRedirect},
		{name: "wrong redirect uri", verifier: testVerifier, redirect: "https://other.example.test/cb"},
		{name: "expired", verifier: testVerifier, redirect: testRedirect, advance: 2 * time.Minute},
		{name: "unknown code", verifier: testVerifier, redirect: testRedirect, code: "no-such-code"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := &testClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
			idp := newIDP(t, clock)
			code := issue(t, idp, testSubject, newAuthReq())
			if tc.code != "" {
				code = tc.code
			}
			clock.now = clock.now.Add(tc.advance)

			if _, err := idp.Exchange(t.Context(), code, tc.verifier, tc.redirect); !errors.Is(err, data.ErrInvalid) {
				t.Fatalf("Exchange err = %v, want ErrInvalid", err)
			}
			// A failed attempt still deletes the code: the correct
			// exchange must fail too.
			if tc.code == "" {
				if _, err := idp.Exchange(t.Context(), code, testVerifier, testRedirect); !errors.Is(err, data.ErrInvalid) {
					t.Fatalf("exchange after failure err = %v, want ErrInvalid", err)
				}
			}
		})
	}
}

func TestCodeLivesUntilTTL(t *testing.T) {
	t.Parallel()
	clock := &testClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	idp := newIDP(t, clock)
	code := issue(t, idp, testSubject, newAuthReq())
	clock.now = clock.now.Add(2*time.Minute - time.Second)
	if _, err := idp.Exchange(t.Context(), code, testVerifier, testRedirect); err != nil {
		t.Fatalf("Exchange before TTL: %v", err)
	}
}

func TestPickRejectsBadRequests(t *testing.T) {
	t.Parallel()
	idp := newIDP(t, nil)
	valid := authQuery(newAuthReq())
	valid.Set("principal", testSubject)

	tests := []struct {
		name  string
		route string
		edit  func(q url.Values)
	}{
		{name: "unknown principal", route: "/pick", edit: func(q url.Values) { q.Set("principal", "nobody") }},
		{name: "missing principal", route: "/pick", edit: func(q url.Values) { q.Del("principal") }},
		{name: "non-http redirect", route: "/pick", edit: func(q url.Values) { q.Set("redirect_uri", "ftp://app.example.test/cb") }},
		{name: "relative redirect", route: "/pick", edit: func(q url.Values) { q.Set("redirect_uri", "/callback") }},
		{name: "wrong response_type", route: "/pick", edit: func(q url.Values) { q.Set("response_type", "token") }},
		{name: "plain challenge method", route: "/pick", edit: func(q url.Values) { q.Set("code_challenge_method", "plain") }},
		{name: "missing response_type", route: "/authorize", edit: func(q url.Values) { q.Del("response_type") }},
		{name: "missing code_challenge_method", route: "/authorize", edit: func(q url.Values) { q.Del("code_challenge_method") }},
		{name: "missing redirect_uri", route: "/authorize", edit: func(q url.Values) { q.Del("redirect_uri") }},
		{name: "missing state", route: "/authorize", edit: func(q url.Values) { q.Del("state") }},
		{name: "missing nonce", route: "/authorize", edit: func(q url.Values) { q.Del("nonce") }},
		{name: "missing code_challenge", route: "/authorize", edit: func(q url.Values) { q.Del("code_challenge") }},
		{name: "missing state on pick", route: "/pick", edit: func(q url.Values) { q.Del("state") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			q := url.Values{}
			for k, v := range valid {
				q[k] = append([]string(nil), v...)
			}
			tc.edit(q)
			rec := get(t, idp.Handler(), testPath+tc.route+"?"+q.Encode())
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
		})
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cfg  localidp.Config
	}{
		{name: "zero principals", cfg: localidp.Config{BaseURL: testBase, Path: testPath}},
		{name: "duplicate subjects", cfg: localidp.Config{BaseURL: testBase, Path: testPath, Principals: []localidp.Principal{
			{Subject: testSubject, Label: "A"}, {Subject: testSubject, Label: "B"},
		}}},
		{name: "empty subject", cfg: localidp.Config{BaseURL: testBase, Path: testPath, Principals: []localidp.Principal{{Label: "A"}}}},
		{name: "base url trailing slash", cfg: localidp.Config{BaseURL: testBase + "/", Path: testPath, Principals: testPrincipals()}},
		{name: "base url not http", cfg: localidp.Config{BaseURL: "ftp://localhost:8081", Path: testPath, Principals: testPrincipals()}},
		{name: "path trailing slash", cfg: localidp.Config{BaseURL: testBase, Path: testPath + "/", Principals: testPrincipals()}},
		{name: "path without leading slash", cfg: localidp.Config{BaseURL: testBase, Path: "standin", Principals: testPrincipals()}},
		{name: "path with wildcard", cfg: localidp.Config{BaseURL: testBase, Path: "/standin/{x}", Principals: testPrincipals()}},
		{name: "negative ttl", cfg: localidp.Config{BaseURL: testBase, Path: testPath, Principals: testPrincipals(), CodeTTL: -time.Second}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := localidp.New(tc.cfg)
			if !errors.Is(err, data.ErrInvalid) {
				t.Fatalf("New err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestPendingCodeCap(t *testing.T) {
	t.Parallel()
	idp := newIDP(t, nil)
	req := newAuthReq()
	q := authQuery(req)
	q.Set("principal", testSubject)
	target := testPath + "/pick?" + q.Encode()

	for i := range 1000 {
		if rec := get(t, idp.Handler(), target); rec.Code != http.StatusFound {
			t.Fatalf("pick %d status = %d, want %d", i, rec.Code, http.StatusFound)
		}
	}
	if rec := get(t, idp.Handler(), target); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pick over cap status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}
