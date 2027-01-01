package writeapi_test

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Environment of the live check against a running write-api (the compose
// stack or a container): WRITE_API_URL is its base URL as the test reaches
// it, and WRITE_API_ORIGIN the Origin it allows (its WEB_ORIGIN). Without
// WRITE_API_URL the test skips.
const (
	envLiveURL    = "WRITE_API_URL"
	envLiveOrigin = "WRITE_API_ORIGIN"
	liveTimeout   = 60 * time.Second
	liveBurst     = 40
)

// liveClient is a cookie holder over a real connection, no redirects.
type liveClient struct {
	t       *testing.T
	base    string
	cookies map[string]string
}

func (c *liveClient) do(ctx context.Context, method, target string, hdr http.Header, body string) *reply {
	c.t.Helper()
	if strings.HasPrefix(target, "/") {
		target = c.base + target
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	maps.Copy(req.Header, hdr)
	for n, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: n, Value: v}) //nolint:gosec // a test client replaying cookies
	}
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, ck := range resp.Cookies() {
		if ck.MaxAge < 0 {
			delete(c.cookies, ck.Name)
		} else {
			c.cookies[ck.Name] = ck.Value
		}
	}
	return &reply{StatusCode: resp.StatusCode, Header: resp.Header, Body: string(raw), cookies: resp.Cookies()}
}

// walk follows the sign-in redirects as the stand-in principal and returns the callback reply.
func (c *liveClient) walk(ctx context.Context, subject string) *reply {
	c.t.Helper()
	start := c.do(ctx, http.MethodGet, "/auth/google/start", nil, "")
	if start.StatusCode != http.StatusFound {
		c.t.Fatalf("start: %d", start.StatusCode)
	}
	authz, err := url.Parse(start.Header.Get("Location"))
	if err != nil {
		c.t.Fatal(err)
	}
	q := authz.Query()
	q.Set("principal", subject)
	authz.Path = strings.TrimSuffix(authz.Path, "/authorize") + "/pick"
	authz.RawQuery = q.Encode()
	pick := c.do(ctx, http.MethodGet, authz.String(), nil, "")
	if pick.StatusCode != http.StatusFound {
		c.t.Fatalf("pick: %d", pick.StatusCode)
	}
	return c.do(ctx, http.MethodGet, pick.Header.Get("Location"), nil, "")
}

// liveSession is a signed-in live client with the base URL and Origin it uses.
type liveSession struct {
	*liveClient

	ctx    context.Context //nolint:containedctx // a test fixture scoped to one test
	origin string
	csrf   string
}

func (l *liveSession) write(method, path, origin, token string, extra http.Header) *reply {
	h := http.Header{"Content-Type": {"application/json"}}
	if origin != "" {
		h.Set("Origin", origin)
	}
	if token != "" {
		h.Set("X-Csrf-Token", token)
	}
	maps.Copy(h, extra)
	return l.do(l.ctx, method, path, h, `{"display_name":"Live Check"}`)
}

// checkRefusals sends the writes that must be refused and one that must pass.
func (l *liveSession) checkRefusals() {
	l.t.Helper()
	bearer := http.Header{"Authorization": {"Bearer x"}}
	for name, r := range map[string]*reply{
		"wrong Origin": l.write(http.MethodPut, "/v1/me", "https://evil.example", l.csrf, nil),
		"stale token":  l.write(http.MethodPut, "/v1/me", l.origin, "stale", nil),
		"bearer":       l.write(http.MethodPut, "/v1/me", l.origin, l.csrf, bearer),
	} {
		if r.StatusCode != http.StatusForbidden {
			l.t.Errorf("%s: %d", name, r.StatusCode)
		}
	}
	if r := l.write(http.MethodPut, "/v1/me", l.origin, l.csrf, nil); r.StatusCode != http.StatusOK {
		l.t.Errorf("legitimate write: %d", r.StatusCode)
	}
}

// checkBurst sends writes until one is limited, which must carry Retry-After.
func (l *liveSession) checkBurst() {
	l.t.Helper()
	for range liveBurst {
		if r := l.write(http.MethodPut, "/v1/me", l.origin, l.csrf, nil); r.StatusCode == http.StatusTooManyRequests {
			if r.Header.Get("Retry-After") == "" {
				l.t.Error("429 without Retry-After")
			}
			return
		}
	}
	l.t.Errorf("a burst of %d writes was never limited", liveBurst)
}

// signOut waits for a rate-limit token if needed, signs out, and checks the session is gone.
func (l *liveSession) signOut() {
	l.t.Helper()
	for range liveBurst {
		if r := l.write(http.MethodPost, "/auth/signout", l.origin, l.csrf, nil); r.StatusCode == http.StatusNoContent {
			if after := l.do(l.ctx, http.MethodGet, "/v1/me", nil, ""); strings.Contains(after.Body, `"signed_in":true`) {
				l.t.Error("still signed in after sign-out")
			}
			return
		}
		time.Sleep(time.Second)
	}
	l.t.Error("sign-out never succeeded")
}

// TestLiveSignInAndBarriers drives a running write-api end to end: sign-in with
// the stand-in provider, the barriers, a burst over the limit, and sign-out.
func TestLiveSignInAndBarriers(t *testing.T) {
	t.Parallel()
	base := os.Getenv(envLiveURL)
	if base == "" {
		t.Skipf("%s not set", envLiveURL)
	}
	origin := os.Getenv(envLiveOrigin)
	if origin == "" {
		t.Fatalf("%s is required with %s", envLiveOrigin, envLiveURL)
	}
	ctx, cancel := context.WithTimeout(t.Context(), liveTimeout)
	defer cancel()
	c := &liveClient{t: t, base: strings.TrimRight(base, "/"), cookies: map[string]string{}}

	if out := c.walk(ctx, "standin-outsider"); out.StatusCode != http.StatusForbidden || c.cookies["__session"] != "" {
		t.Fatalf("uninvited account: %d", out.StatusCode)
	}
	if cb := c.walk(ctx, "standin-tester"); cb.StatusCode != http.StatusFound || c.cookies["__session"] == "" {
		t.Fatalf("invited sign-in: %d", cb.StatusCode)
	}
	var me struct {
		SignedIn bool   `json:"signed_in"`
		CSRF     string `json:"csrf_token"`
	}
	if err := json.Unmarshal([]byte(c.do(ctx, http.MethodGet, "/v1/me", nil, "").Body), &me); err != nil || !me.SignedIn {
		t.Fatalf("me after sign-in: %v %+v", err, me)
	}
	l := &liveSession{liveClient: c, ctx: ctx, origin: origin, csrf: me.CSRF}
	l.checkRefusals()
	l.checkBurst()
	l.signOut()
}
