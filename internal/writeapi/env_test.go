package writeapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localidp"
	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

const (
	meRoute   = "PUT /v1/me"
	webOrigin = "http://localhost:3000"
	secret    = "0123456789abcdef0123456789abcdef-test"
)

// Fake principals of the stand-in provider.
const (
	subjTester    = "standin-tester"
	subjSteward   = "standin-steward"
	subjOutside   = "standin-outsider"
	subjModerator = "standin-moderator"
	subjSteward2  = "standin-steward-2"
)

// recorder counts write-api requests by outcome and barrier.
type recorder struct {
	mu   sync.Mutex
	seen map[string]int
}

func (r *recorder) RecordWrite(_ context.Context, route, outcome, barrier string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]int{}
	}
	r.seen[route+"|"+outcome+"|"+barrier]++
}

func (r *recorder) count(outcome, barrier string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seen[meRoute+"|"+outcome+"|"+barrier]
}

// env is a running write-api with the stand-in provider on one test server.
type env struct {
	t     *testing.T
	srv   *httptest.Server
	api   *writeapi.Server
	ports write.PrivatePorts
	logs  *safeBuf
	rec   *recorder
	now   *time.Time
	mu    sync.Mutex
}

type envOpts struct {
	ports      write.PrivatePorts // zero means memory ports
	limits     writeapi.Limits
	review     *writeapi.ReviewPorts                               // nil leaves the review routes off
	moderation *writeapi.ModerationPorts                           // nil leaves the moderation and steward routes off
	notify     *writeapi.NotifyPorts                               // nil leaves the inbox and push routes off
	markupHit  bool                                                // a markup request counts as a review action (M2-08b)
	maxLines   int                                                 // the suggested-edit line limit; 0 is the default 3, negative is no limit
	wrapIDP    func(write.IdentityProvider) write.IdentityProvider // nil uses the stand-in as it is
}

// provider returns the stand-in, or what wrapIDP makes of it.
func (o envOpts) provider(idp write.IdentityProvider) write.IdentityProvider {
	if o.wrapIDP == nil {
		return idp
	}
	return o.wrapIDP(idp)
}

// suggestionLines maps the test option to Config.SuggestionMaxLines.
func (o envOpts) suggestionLines() int {
	switch {
	case o.maxLines < 0:
		return 0
	case o.maxLines == 0:
		return writeapi.DefaultSuggestionMaxLines
	}
	return o.maxLines
}

func newKeys(t *testing.T) write.Keys {
	t.Helper()
	k, err := localkeys.New(localkeys.Config{Secret: []byte(secret)})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// safeBuf is a bytes.Buffer safe for the logger's concurrent use.
type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.b.Write(p)
	return n, err //nolint:wrapcheck // bytes.Buffer never fails
}

func (s *safeBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newEnv(t *testing.T, o envOpts) *env {
	t.Helper()
	ctx := t.Context()
	ports := o.ports
	if ports.Accounts == nil {
		ports = memwrite.NewPrivatePorts(newKeys(t))
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	idp, err := localidp.New(localidp.Config{
		BaseURL: base, Path: "/standin/google",
		Principals: []localidp.Principal{
			{Subject: subjTester, Label: "Tester"},
			{Subject: subjSteward, Label: "Steward"},
			{Subject: subjOutside, Label: "Outsider"},
			{Subject: subjModerator, Label: "Moderator"},
			{Subject: subjSteward2, Label: "Second steward"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	logbuf := &safeBuf{}
	e := &env{t: t, ports: ports, rec: &recorder{}}
	start := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	e.now = &start
	cfg := writeapi.Config{
		WebOrigin: webOrigin, WebURL: webOrigin + "/", PublicURL: base,
		Providers: map[write.Provider]write.IdentityProvider{write.ProviderGoogle: o.provider(idp)},
		Invites: []writeapi.Invite{
			{Provider: write.ProviderGoogle, Subject: subjTester},
			{Provider: write.ProviderGoogle, Subject: subjSteward, Roles: []write.Role{write.RoleSteward}},
			{Provider: write.ProviderGoogle, Subject: subjModerator, Roles: []write.Role{write.RoleModerator}},
			{Provider: write.ProviderGoogle, Subject: subjSteward2, Roles: []write.Role{write.RoleSteward}},
		},
		DefaultCountry: "US", Limits: o.limits, Metrics: e.rec, MarkupRequestsCount: o.markupHit,
		SuggestionMaxLines: o.suggestionLines(),
		Log:                slog.New(slog.NewJSONHandler(logbuf, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:                func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return *e.now },
	}
	api, err := writeapi.New(ctx, writeapi.Deps{Ports: ports, Review: o.review, Moderation: o.moderation, Notify: o.notify, Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	api.Mux().Handle("/standin/google/", idp.Handler())
	e.api = api
	e.srv = httptest.NewUnstartedServer(api.Handler())
	e.srv.Listener = ln
	e.srv.Start()
	t.Cleanup(e.srv.Close)
	e.logs = logbuf
	return e
}

// clock returns the service clock.
func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return *e.now
}

// advance moves the service clock.
func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	*e.now = e.now.Add(d)
}

// reply is a response with its body read and closed.
type reply struct {
	StatusCode int
	Header     http.Header
	Body       string
	cookies    []*http.Cookie
}

// Cookies returns the cookies the response set.
func (r *reply) Cookies() []*http.Cookie { return r.cookies }

// browser is a cookie holder that does not follow redirects.
type browser struct {
	e       *env
	cookies map[string]string
}

func (e *env) browser() *browser { return &browser{e: e, cookies: map[string]string{}} }

func (b *browser) do(method, target string, hdr http.Header, body string) *reply {
	b.e.t.Helper()
	if strings.HasPrefix(target, "/") {
		target = b.e.srv.URL + target
	}
	req, err := http.NewRequestWithContext(b.e.t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		b.e.t.Fatal(err)
	}
	maps.Copy(req.Header, hdr)
	jar := make([]string, 0, len(b.cookies))
	for n, v := range b.cookies {
		jar = append(jar, n+"="+v)
	}
	if len(jar) > 0 {
		req.Header.Set("Cookie", strings.Join(jar, "; "))
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		b.e.t.Fatal(err)
	}
	for _, c := range resp.Cookies() {
		if c.Name != "__session" { // write-api sets exactly one cookie (M2-27)
			b.e.t.Errorf("Set-Cookie %q on %s %s; only __session is allowed", c.Name, method, target)
		}
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return &reply{StatusCode: resp.StatusCode, Header: resp.Header, Body: string(raw), cookies: resp.Cookies()}
}

// signIn walks the whole flow as the principal and returns the callback response.
func (b *browser) signIn(subject string) *reply {
	b.e.t.Helper()
	return b.do(http.MethodGet, b.startAndPick(subject), nil, "")
}

// startAndPick starts a sign-in, picks the principal at the stand-in, and
// returns the callback address the stand-in sends the browser to.
func (b *browser) startAndPick(subject string) string {
	b.e.t.Helper()
	start := b.do(http.MethodGet, "/auth/google/start", nil, "")
	if start.StatusCode != http.StatusFound {
		b.e.t.Fatalf("start: status %d", start.StatusCode)
	}
	authz, err := url.Parse(start.Header.Get("Location"))
	if err != nil {
		b.e.t.Fatal(err)
	}
	page := b.do(http.MethodGet, authz.String(), nil, "")
	if page.StatusCode != http.StatusOK || !strings.Contains(page.Body, subject) {
		b.e.t.Fatalf("picker: status %d, lacks %s", page.StatusCode, subject)
	}
	q := authz.Query()
	q.Set("principal", subject)
	pick := b.do(http.MethodGet, b.e.srv.URL+"/standin/google/pick?"+q.Encode(), nil, "")
	if pick.StatusCode != http.StatusFound {
		b.e.t.Fatalf("pick: status %d", pick.StatusCode)
	}
	return pick.Header.Get("Location")
}

// me returns the decoded GET /v1/me body.
func (b *browser) me() map[string]any {
	b.e.t.Helper()
	resp := b.do(http.MethodGet, "/v1/me", nil, "")
	var out map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		b.e.t.Fatal(err)
	}
	return out
}

// writeHdr returns the headers of a legitimate write from the product's pages.
func writeHdr(csrf string) http.Header {
	h := http.Header{"Origin": {webOrigin}, "Content-Type": {"application/json"}}
	if csrf != "" {
		h.Set("X-Csrf-Token", csrf)
	}
	return h
}
