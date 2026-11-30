package writeapi_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

type problem struct {
	Type    string `json:"type"`
	Status  int    `json:"status"`
	Barrier string `json:"barrier"`
}

func decodeProblem(t *testing.T, resp *reply) problem {
	t.Helper()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("content type %q, want a problem", ct)
	}
	var p problem
	if err := json.Unmarshal([]byte(resp.Body), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// signedIn returns a browser signed in as the tester and its anti-forgery token.
func signedIn(t *testing.T, e *env, subject string) (*browser, string) {
	t.Helper()
	b := e.browser()
	resp := b.signIn(subject)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != webOrigin+"/" {
		t.Fatalf("callback: status %d, location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	me := b.me()
	csrf, _ := me["csrf_token"].(string)
	if me["signed_in"] != true || csrf == "" {
		t.Fatalf("not signed in: %v", me)
	}
	return b, csrf
}

func TestSignInSessionSignOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjSteward)

	me := b.me()
	if me["tier"] != float64(1) || me["status"] != "active" || me["display_name"] == "" {
		t.Fatalf("me: %v", me)
	}
	if roles, _ := me["roles"].([]any); len(roles) != 1 || roles[0] != "steward" {
		t.Fatalf("roles: %v", me["roles"])
	}
	cookie := b.cookies["__session"]
	if cookie == "" {
		t.Fatal("no session cookie")
	}

	out := b.do(http.MethodPost, "/auth/signout", writeHdr(csrf), "")
	if out.StatusCode != http.StatusNoContent {
		t.Fatalf("signout: %d", out.StatusCode)
	}
	if _, kept := b.cookies["__session"]; kept {
		t.Fatal("cookie not cleared")
	}
	assertSessionGone(t, e, cookie)
}

// assertSessionGone checks that the record is deleted and the old cookie no
// longer signs anyone in.
func assertSessionGone(t *testing.T, e *env, cookie string) {
	t.Helper()
	if _, err := e.ports.Sessions.Get(t.Context(), cookie, e.clock()); err == nil {
		t.Fatal("session record survived sign-out")
	}
	old := e.browser()
	old.cookies["__session"] = cookie
	if old.me()["signed_in"] != false {
		t.Fatal("old cookie still signed in")
	}
}

func TestCookieAttributes(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	resp := e.browser().signIn(subjTester)
	var c *http.Cookie
	for _, x := range resp.Cookies() {
		if x.Name == "__session" {
			c = x
		}
	}
	if c == nil {
		t.Fatal("no session cookie")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "" || c.MaxAge <= 0 {
		t.Fatalf("cookie attributes: %+v", c)
	}
}

func TestUninvitedAndSuspendedAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	resp := e.browser().signIn(subjOutside)
	if p := decodeProblem(t, resp); resp.StatusCode != http.StatusForbidden || p.Type != "/problems/forbidden" {
		t.Fatalf("uninvited: %d %+v", resp.StatusCode, p)
	}
	if len(resp.Cookies()) > 1 { // only the cleared signin cookie
		t.Fatalf("cookies set for an uninvited account: %v", resp.Cookies())
	}

	// Suspend the tester; the next sign-in is refused and an open session stops working.
	b, csrf := signedIn(t, e, subjTester)
	ids, err := e.ports.Sessions.Get(t.Context(), b.cookies["__session"], e.clock())
	if err != nil {
		t.Fatal(err)
	}
	susp := write.AccountSuspended
	if _, err := e.ports.Accounts.Update(t.Context(), ids.AccountID, write.AccountUpdate{Status: &susp}); err != nil {
		t.Fatal(err)
	}
	w := b.do(http.MethodPut, "/v1/me", writeHdr(csrf), `{"display_name":"X"}`)
	if p := decodeProblem(t, w); w.StatusCode != http.StatusForbidden || p.Type != "/problems/forbidden" {
		t.Fatalf("suspended write: %d %+v", w.StatusCode, p)
	}
	again := e.browser().signIn(subjTester)
	if p := decodeProblem(t, again); again.StatusCode != http.StatusForbidden || p.Type != "/problems/forbidden" {
		t.Fatalf("suspended sign-in: %d %+v", again.StatusCode, p)
	}
}

func TestSignInStateChecks(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b := e.browser()
	// No start cookie: a forged callback.
	r := b.do(http.MethodGet, "/auth/google/callback?code=abc&state=xyz", nil, "")
	if p := decodeProblem(t, r); r.StatusCode != http.StatusForbidden || p.Type != "/problems/forbidden" {
		t.Fatalf("no cookie: %d %+v", r.StatusCode, p)
	}
	r = b.do(http.MethodGet, "/auth/google/callback?code=abc", nil, "")
	if p := decodeProblem(t, r); r.StatusCode != http.StatusBadRequest || p.Type != "/problems/invalid" {
		t.Fatalf("missing state: %d %+v", r.StatusCode, p)
	}
	r = b.do(http.MethodGet, "/auth/github/start", nil, "")
	if decodeProblem(t, r).Type != "/problems/not-found" {
		t.Fatal("unknown provider not a 404 problem")
	}
	// A state that does not match the cookie.
	_ = b.do(http.MethodGet, "/auth/google/start", nil, "")
	r = b.do(http.MethodGet, "/auth/google/callback?code=abc&state=wrong", nil, "")
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong state: %d", r.StatusCode)
	}
}

func TestWriteBarriers(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjTester)
	body := `{"display_name":"Quiet Heron"}`
	withHeader := func(h http.Header, k, v string) http.Header { h.Set(k, v); return h }

	cases := []struct {
		name    string
		hdr     http.Header
		typ     string
		barrier string
	}{
		{"wrong origin", withHeader(writeHdr(csrf), "Origin", "https://evil.example"), "/problems/barrier-refused", "origin"},
		{"missing origin", func() http.Header { h := writeHdr(csrf); h.Del("Origin"); return h }(), "/problems/barrier-refused", "origin"},
		{"missing token", writeHdr(""), "/problems/barrier-refused", "anti-forgery-token"},
		{"wrong token", writeHdr("not-the-token"), "/problems/barrier-refused", "anti-forgery-token"},
		{"bearer token", withHeader(writeHdr(csrf), "Authorization", "Bearer abc"), "/problems/forbidden", ""},
	}
	for _, c := range cases {
		resp := b.do(http.MethodPut, "/v1/me", c.hdr, body)
		p := decodeProblem(t, resp)
		if resp.StatusCode != http.StatusForbidden || p.Type != c.typ || p.Barrier != c.barrier {
			t.Errorf("%s: %d %+v", c.name, resp.StatusCode, p)
		}
	}
	if me := b.me(); me["display_name"] == "Quiet Heron" {
		t.Fatal("a refused write changed the name")
	}
	if n := e.rec.count("refused", "origin"); n != 2 {
		t.Errorf("origin refusals counted %d, want 2", n)
	}
	if n := e.rec.count("refused", "anti-forgery-token"); n != 2 {
		t.Errorf("token refusals counted %d, want 2", n)
	}
}

func TestBearerAndAnonymous(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjTester)
	// A bearer token on a read is refused too; an API key header is no credential.
	r := b.do(http.MethodGet, "/v1/me", http.Header{"Authorization": {"Bearer abc"}}, "")
	if r.StatusCode != http.StatusForbidden {
		t.Errorf("bearer on read: %d", r.StatusCode)
	}
	// A write without a session is 401 (after the Origin barrier).
	anon := e.browser().do(http.MethodPut, "/v1/me", writeHdr(csrf), `{"display_name":"x"}`)
	if decodeProblem(t, anon).Type != "/problems/unauthorized" || anon.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous write: %d", anon.StatusCode)
	}
}

func TestStaleTokenAfterNewSignIn(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, oldCSRF := signedIn(t, e, subjTester)
	_ = b.signIn(subjTester) // new session, new token
	fresh := b.me()["csrf_token"]
	if fresh == oldCSRF {
		t.Fatal("token survived a new sign-in")
	}
	w := b.do(http.MethodPut, "/v1/me", writeHdr(oldCSRF), `{"display_name":"Late"}`)
	if p := decodeProblem(t, w); p.Barrier != "anti-forgery-token" {
		t.Fatalf("stale token: %+v", p)
	}
}

func TestSetDisplayName(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjTester)
	ok := b.do(http.MethodPut, "/v1/me", writeHdr(csrf), `{"display_name":"  Quiet Heron "}`)
	var me map[string]any
	if err := json.Unmarshal([]byte(ok.Body), &me); err != nil || ok.StatusCode != http.StatusOK || me["display_name"] != "Quiet Heron" {
		t.Fatalf("set name: %d %v %v", ok.StatusCode, me, err)
	}
	for _, body := range []string{
		`{"display_name":""}`, `{"display_name":"` + strings.Repeat("a", 41) + `"}`,
		`{"display_name":"a\u0007b"}`, `{"display_name":"x","extra":1}`, `not json`,
	} {
		r := b.do(http.MethodPut, "/v1/me", writeHdr(csrf), body)
		if p := decodeProblem(t, r); r.StatusCode != http.StatusBadRequest || p.Type != "/problems/invalid" {
			t.Errorf("body %.20q: %d %+v", body, r.StatusCode, p)
		}
	}
	h := writeHdr(csrf)
	h.Set("Content-Type", "text/plain")
	r := b.do(http.MethodPut, "/v1/me", h, `{"display_name":"x"}`)
	if r.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: %d", r.StatusCode)
	}
}

func TestRateLimitPerAccount(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{limits: writeapi.Limits{WritePerMin: 6, ReadPerMin: 300, AuthPerMin: 30, Burst: 3}})
	b, csrf := signedIn(t, e, subjTester)
	e.advance(10 * time.Second) // sign-in is limited per client address, shared here
	other, otherCSRF := signedIn(t, e, subjSteward)
	put := func(br *browser, token string) *reply {
		return br.do(http.MethodPut, "/v1/me", writeHdr(token), `{"display_name":"Quiet Heron"}`)
	}
	statuses := make([]int, 0, 5)
	var last *reply
	for range 5 {
		last = put(b, csrf)
		statuses = append(statuses, last.StatusCode)
	}
	if want := []int{200, 200, 200, 429, 429}; !slices.Equal(statuses, want) {
		t.Fatalf("statuses %v, want %v", statuses, want)
	}
	if secs, err := strconv.Atoi(last.Header.Get("Retry-After")); err != nil || secs < 1 {
		t.Fatalf("Retry-After %q", last.Header.Get("Retry-After"))
	}
	if p := decodeProblem(t, last); p.Type != "/problems/rate-limited" {
		t.Fatalf("429 problem %+v", p)
	}
	if o := put(other, otherCSRF); o.StatusCode != http.StatusOK { // another account has its own allowance
		t.Fatalf("other account: %d", o.StatusCode)
	}
	e.advance(20 * time.Second) // tokens refill with time
	if again := put(b, csrf); again.StatusCode != http.StatusOK {
		t.Fatalf("after refill: %d", again.StatusCode)
	}
	if n := e.rec.count("rate_limited", ""); n != 2 {
		t.Errorf("rate-limited writes counted %d, want 2", n)
	}
}

func TestSessionExpires(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, _ := signedIn(t, e, subjTester)
	e.advance(writeapi.DefaultSessionTTL + time.Hour)
	if b.me()["signed_in"] != false {
		t.Fatal("expired session still signed in")
	}
}

func TestProvisionIsIdempotent(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	inv := []writeapi.Invite{{Provider: write.ProviderGoogle, Subject: subjSteward, Roles: []write.Role{write.RoleModerator}}}
	for range 2 {
		if err := e.api.Provision(t.Context(), inv); err != nil {
			t.Fatal(err)
		}
	}
	key, err := e.ports.Keys.HMAC(t.Context(), write.KeyIdentity, write.CurrentKeyVer,
		write.JoinParts("google", subjSteward))
	if err != nil {
		t.Fatal(err)
	}
	acct, created, err := e.ports.Identities.Resolve(t.Context(), write.ProviderGoogle, key,
		write.Account{ID: "other", DisplayName: "x", Status: write.AccountActive})
	if err != nil || created {
		t.Fatalf("account not provisioned once: %v %v", created, err)
	}
	roles, err := e.ports.Roles.ListForAccount(t.Context(), acct.ID)
	if err != nil || len(roles) != 1 || roles[0].Role != write.RoleModerator {
		t.Fatalf("roles %v %v", roles, err)
	}
}

// TestMeMatchesTheContract runs the real handlers through the contract
// harness, which validates every response against api/openapi.yaml.
func TestMeMatchesTheContract(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	h, err := contract.New(e.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	h.HTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	check := func(name, method, path string, hdr http.Header, body string, want int) {
		t.Helper()
		res, err := h.Do(t.Context(), method, path, nil, hdr, []byte(body))
		if err != nil || res.Status != want {
			t.Fatalf("%s: status %d (want %d), contract: %v", name, res.Status, want, err)
		}
	}
	check("signed out me", http.MethodGet, "/v1/me", nil, "", http.StatusOK)
	check("start", http.MethodGet, "/auth/google/start", nil, "", http.StatusFound)
	b, csrf := signedIn(t, e, subjSteward)
	with := func(h http.Header) http.Header { h.Set("Cookie", "__session="+b.cookies["__session"]); return h }
	check("me", http.MethodGet, "/v1/me", with(http.Header{}), "", http.StatusOK)
	name := `{"display_name":"Quiet Heron"}`
	check("put me", http.MethodPut, "/v1/me", with(writeHdr(csrf)), name, http.StatusOK)
	check("barrier problem", http.MethodPut, "/v1/me", with(writeHdr("nope")), name, http.StatusForbidden)
	check("signout", http.MethodPost, "/auth/signout", with(writeHdr(csrf)), "", http.StatusNoContent)
}

func TestNoProviderSubjectOrAddressInLogs(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjTester)
	_ = b.do(http.MethodPut, "/v1/me", writeHdr("bad"), `{"display_name":"x"}`)
	_ = b.do(http.MethodPut, "/v1/me", writeHdr(csrf), `{"display_name":"Quiet Heron"}`)
	logs := e.logs.String()
	for _, banned := range []string{subjTester, "127.0.0.1", b.cookies["__session"], csrf} {
		if strings.Contains(logs, banned) {
			t.Errorf("logs hold %q", banned)
		}
	}
}

func corsHeaders(r *reply) http.Header {
	out := http.Header{}
	for k, v := range r.Header {
		if strings.HasPrefix(k, "Access-Control-") {
			out[k] = v
		}
	}
	return out
}

// requireVary fails unless the answer varies on Origin.
func requireVary(t *testing.T, what string, r *reply) {
	t.Helper()
	if !strings.Contains(strings.Join(r.Header.Values("Vary"), ","), "Origin") {
		t.Errorf("%s Vary = %v", what, r.Header.Values("Vary"))
	}
}

// TestCORSPreflight: the web origin's preflight allows only the contract's methods and the two headers.
func TestCORSPreflight(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b := e.browser()
	pre := b.do(http.MethodOptions, "/v1/me", http.Header{
		"Origin":                         {webOrigin},
		"Access-Control-Request-Method":  {"PUT"},
		"Access-Control-Request-Headers": {"content-type, x-csrf-token"},
	}, "")
	if pre.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status %d", pre.StatusCode)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":      webOrigin,
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Allow-Methods":     "GET, POST, PUT, DELETE",
		"Access-Control-Allow-Headers":     "Content-Type, X-CSRF-Token",
		"Access-Control-Max-Age":           "600",
	}
	for k, v := range want {
		if got := pre.Header.Get(k); got != v {
			t.Errorf("preflight %s = %q, want %q", k, got, v)
		}
	}
	if got := corsHeaders(pre); len(got) != len(want) {
		t.Errorf("preflight CORS headers = %v", got)
	}
	requireVary(t, "preflight", pre)
}

// TestCORSAllowedOrigin: a real write from the web origin carries the headers, errors too, and a bearer
// token stays refused.
func TestCORSAllowedOrigin(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjTester)
	w := b.do(http.MethodPut, "/v1/me", writeHdr(csrf), `{"display_name":"Cors"}`)
	if w.StatusCode >= http.StatusBadRequest {
		t.Fatalf("write from the web origin: %d %s", w.StatusCode, w.Body)
	}
	if w.Header.Get("Access-Control-Allow-Origin") != webOrigin || w.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("write answer CORS headers = %v", corsHeaders(w))
	}
	requireVary(t, "write", w)
	// An error answer carries them too, so the page can read the problem.
	bad := b.do(http.MethodPut, "/v1/me", writeHdr("wrong"), `{}`)
	if bad.StatusCode < http.StatusBadRequest || bad.Header.Get("Access-Control-Allow-Origin") != webOrigin {
		t.Errorf("error answer: %d %v", bad.StatusCode, corsHeaders(bad))
	}
	bear := b.do(http.MethodGet, "/v1/me", http.Header{"Origin": {webOrigin}, "Authorization": {"Bearer abc"}}, "")
	if bear.StatusCode != http.StatusForbidden {
		t.Errorf("bearer from the web origin: %d", bear.StatusCode)
	}
}

// TestCORSOtherOrigins: any other origin, "null", or no Origin gets no CORS header on any route, and
// its writes are refused by the Origin barrier.
func TestCORSOtherOrigins(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, csrf := signedIn(t, e, subjTester)
	origins := map[string]http.Header{
		"other":     {"Origin": {"https://evil.example"}},
		"null":      {"Origin": {"null"}},
		"suffix":    {"Origin": {webOrigin + ".evil.example"}},
		"slash":     {"Origin": {webOrigin + "/"}},
		"no origin": {},
		"empty":     {"Origin": {""}},
	}
	for name, base := range origins {
		for _, route := range []string{"/v1/me", "/forms/comment", "/nothing", "/auth/google/start"} {
			if got := corsHeaders(b.do(http.MethodGet, route, base, "")); len(got) != 0 {
				t.Errorf("%s GET %s: CORS headers %v", name, route, got)
			}
		}
		pre := base.Clone()
		if pre == nil {
			pre = http.Header{}
		}
		pre.Set("Access-Control-Request-Method", "PUT")
		p := b.do(http.MethodOptions, "/v1/me", pre, "")
		if got := corsHeaders(p); len(got) != 0 || p.StatusCode < http.StatusBadRequest {
			t.Errorf("%s preflight: %d %v", name, p.StatusCode, got)
		}
		hdr := writeHdr(csrf)
		hdr.Del("Origin")
		maps.Copy(hdr, base)
		w := b.do(http.MethodPut, "/v1/me", hdr, `{"display_name":"Evil"}`)
		if w.StatusCode != http.StatusForbidden || decodeProblem(t, w).Barrier != "origin" || len(corsHeaders(w)) != 0 {
			t.Errorf("%s write: %d %s %v", name, w.StatusCode, w.Body, corsHeaders(w))
		}
	}
}
