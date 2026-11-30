package socialidp_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/socialidp"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	clientID     = "client-1"
	clientSecret = "fake-secret-value"
	redirectURI  = "https://api.example.test/auth/google/callback"
	nonce        = "nonce-1"
	subject      = "sub-1"
	verifier     = "verifier-1"
	kid          = "key-1"
)

// clock is the fixed time of every test.
func clock() time.Time { return time.Unix(1_800_000_000, 0) }

// fake is an in-process provider: a token endpoint, a key set, and a token debug endpoint.
type fake struct {
	t        *testing.T
	srv      *httptest.Server
	key      *rsa.PrivateKey
	kid      string
	idToken  func() string // what the token endpoint returns as id_token
	tokenSt  int
	debug    string // JSON answer of the debug endpoint
	debugSt  int
	jwksHits atomic.Int32
	seen     chan url.Values // token requests
	debugReq chan *http.Request
}

func newFake(t *testing.T) *fake {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{
		t: t, key: key, kid: kid, tokenSt: 200, debugSt: 200,
		seen: make(chan url.Values, 8), debugReq: make(chan *http.Request, 8),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.seen <- r.PostForm
		if r.PostForm.Get("code") != "good-code" || r.PostForm.Get("code_verifier") != verifier {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		if f.tokenSt != 200 {
			w.WriteHeader(f.tokenSt)
			return
		}
		tok := map[string]string{"access_token": "user-token"}
		if f.idToken != nil {
			tok["id_token"] = f.idToken()
		}
		_ = json.NewEncoder(w).Encode(tok)
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		f.jwksHits.Add(1)
		pub := f.key.PublicKey
		set := map[string]any{"keys": []map[string]string{
			{"kty": "EC", "kid": "ec"},
			{
				"kty": "RSA", "kid": f.kid, "alg": "RS256", "use": "sig",
				"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes()),
			},
		}}
		_ = json.NewEncoder(w).Encode(set)
	})
	mux.HandleFunc("GET /debug", func(w http.ResponseWriter, r *http.Request) {
		f.debugReq <- r
		w.WriteHeader(f.debugSt)
		_, _ = w.Write([]byte(f.debug))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) endpoints() *socialidp.Endpoints {
	return &socialidp.Endpoints{
		Auth: f.srv.URL + "/auth", Token: f.srv.URL + "/token", JWKS: f.srv.URL + "/jwks",
		Debug: f.srv.URL + "/debug", Issuers: []string{"https://accounts.google.com"},
	}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// sign makes an RS256 token over the claims, with the header's alg and kid as given.
func (f *fake) sign(alg, keyID string, claims map[string]any) string {
	f.t.Helper()
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": keyID}) //nolint:errchkjson // test data
	c, _ := json.Marshal(claims)                                      //nolint:errchkjson // test data
	signing := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return signing + "." + b64(sig)
}

func goodClaims() map[string]any {
	return map[string]any{
		"iss": "https://accounts.google.com", "aud": clientID, "azp": clientID, "sub": subject,
		"nonce": nonce, "iat": clock().Unix(), "exp": clock().Add(time.Hour).Unix(),
	}
}

func (f *fake) google() *socialidp.Google {
	f.t.Helper()
	g, err := socialidp.NewGoogle(socialidp.GoogleConfig{
		ClientID: clientID, ClientSecret: clientSecret, Endpoints: f.endpoints(),
		Now: clock,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return g
}

func TestGoogleAuthorizeURL(t *testing.T) {
	t.Parallel()
	g, err := socialidp.NewGoogle(socialidp.GoogleConfig{ClientID: clientID, ClientSecret: clientSecret})
	if err != nil {
		t.Fatal(err)
	}
	raw := g.AuthorizeURL(write.AuthRequest{RedirectURI: redirectURI, State: "s", Nonce: nonce, CodeChallenge: "c"})
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "accounts.google.com" {
		t.Errorf("address = %s", raw)
	}
	q := u.Query()
	want := map[string]string{
		"response_type": "code", "client_id": clientID, "redirect_uri": redirectURI, "scope": "openid",
		"state": "s", "nonce": nonce, "code_challenge": "c", "code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if strings.Contains(raw, clientSecret) {
		t.Error("the address carries the secret")
	}
}

func TestGoogleExchange(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.idToken = func() string { return f.sign("RS256", kid, goodClaims()) }
	g := f.google()
	claims, err := g.Exchange(t.Context(), "good-code", verifier, redirectURI)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != subject || claims.Nonce != nonce {
		t.Errorf("claims = %+v", claims)
	}
	form := <-f.seen
	for k, v := range map[string]string{
		"grant_type": "authorization_code", "code": "good-code", "code_verifier": verifier,
		"redirect_uri": redirectURI, "client_id": clientID, "client_secret": clientSecret,
	} {
		if form.Get(k) != v {
			t.Errorf("token request %s = %q, want %q", k, form.Get(k), v)
		}
	}
	// The key set is cached: a second exchange does not fetch it again.
	if _, err := g.Exchange(t.Context(), "good-code", verifier, redirectURI); err != nil {
		t.Fatal(err)
	}
	if n := f.jwksHits.Load(); n != 1 {
		t.Errorf("key set fetched %d times, want 1", n)
	}
}

func TestGoogleRefusesBadIDTokens(t *testing.T) {
	t.Parallel()
	mod := func(k string, v any) map[string]any {
		c := goodClaims()
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
		return c
	}
	cases := map[string]func(f *fake) string{
		"wrong audience": func(f *fake) string { return f.sign("RS256", kid, mod("aud", "other-client")) },
		"audience list without azp": func(f *fake) string {
			c := mod("aud", []string{clientID, "other"})
			delete(c, "azp")
			return f.sign("RS256", kid, c)
		},
		"wrong azp":      func(f *fake) string { return f.sign("RS256", kid, mod("azp", "other")) },
		"wrong issuer":   func(f *fake) string { return f.sign("RS256", kid, mod("iss", "https://evil.example")) },
		"expired":        func(f *fake) string { return f.sign("RS256", kid, mod("exp", clock().Add(-time.Hour).Unix())) },
		"issued ahead":   func(f *fake) string { return f.sign("RS256", kid, mod("iat", clock().Add(time.Hour).Unix())) },
		"no subject":     func(f *fake) string { return f.sign("RS256", kid, mod("sub", nil)) },
		"no nonce":       func(f *fake) string { return f.sign("RS256", kid, mod("nonce", nil)) },
		"alg none":       func(f *fake) string { return f.sign("none", kid, goodClaims()) },
		"alg HS256":      func(f *fake) string { return f.sign("HS256", kid, goodClaims()) },
		"unknown key id": func(f *fake) string { return f.sign("RS256", "other-key", goodClaims()) },
		"not a token":    func(*fake) string { return "abc" },
		"empty":          func(*fake) string { return "" },
		"bad signature": func(f *fake) string {
			parts := strings.Split(f.sign("RS256", kid, goodClaims()), ".")
			parts[1] = b64([]byte(`{"iss":"https://accounts.google.com","aud":"` + clientID + `","azp":"` + clientID +
				`","sub":"forged","nonce":"` + nonce + `","iat":1800000000,"exp":1800003600}`))
			return strings.Join(parts, ".")
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			f.idToken = func() string { return mk(f) }
			_, err := f.google().Exchange(t.Context(), "good-code", verifier, redirectURI)
			if !errors.Is(err, data.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestGoogleRefusesTokenSignedByAnotherKey(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	other := newFake(t) // a different key pair under the same key id
	f.idToken = func() string { return other.sign("RS256", kid, goodClaims()) }
	if _, err := f.google().Exchange(t.Context(), "good-code", verifier, redirectURI); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

func TestGoogleErrors(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.idToken = func() string { return f.sign("RS256", kid, goodClaims()) }
	g := f.google()
	// An unknown code is the provider's refusal.
	if _, err := g.Exchange(t.Context(), "bad-code", verifier, redirectURI); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("bad code: err = %v, want ErrInvalid", err)
	}
	// A wrong verifier too.
	if _, err := g.Exchange(t.Context(), "good-code", "wrong", redirectURI); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("bad verifier: err = %v, want ErrInvalid", err)
	}
	// A provider outage is unavailable, not a refusal.
	f.tokenSt = http.StatusServiceUnavailable
	if _, err := g.Exchange(t.Context(), "good-code", verifier, redirectURI); !errors.Is(err, data.ErrUnavailable) {
		t.Errorf("outage: err = %v, want ErrUnavailable", err)
	}
	// So is a provider that cannot be reached; the error carries no secret.
	f.srv.Close()
	_, err := g.Exchange(t.Context(), "good-code", verifier, redirectURI)
	if !errors.Is(err, data.ErrUnavailable) || strings.Contains(err.Error(), clientSecret) {
		t.Errorf("unreachable: err = %v", err)
	}
}

func TestGoogleRedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the redirect target was called")
	}))
	t.Cleanup(target.Close)
	redir := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	t.Cleanup(redir.Close)
	g, err := socialidp.NewGoogle(socialidp.GoogleConfig{
		ClientID: clientID, ClientSecret: clientSecret,
		Endpoints: &socialidp.Endpoints{
			Auth: redir.URL, Token: redir.URL, JWKS: redir.URL, Issuers: []string{"x"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Exchange(t.Context(), "c", "v", redirectURI); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

func TestNewValidates(t *testing.T) {
	t.Parallel()
	if _, err := socialidp.NewGoogle(socialidp.GoogleConfig{ClientID: clientID}); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("google without secret: %v", err)
	}
	if _, err := socialidp.NewFacebook(socialidp.FacebookConfig{AppSecret: clientSecret}); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("facebook without id: %v", err)
	}
	plain := &socialidp.Endpoints{Auth: "http://x", Token: "http://x", JWKS: "http://x", Debug: "http://x", Issuers: []string{"i"}}
	// Test endpoints may be plain HTTP; the provider's own never are, and an
	// empty address is refused.
	plain.Token = ""
	if _, err := socialidp.NewGoogle(socialidp.GoogleConfig{ClientID: "a", ClientSecret: "b", Endpoints: plain}); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("empty endpoint: %v", err)
	}
}

func (f *fake) facebook() *socialidp.Facebook {
	f.t.Helper()
	fb, err := socialidp.NewFacebook(socialidp.FacebookConfig{
		AppID: clientID, AppSecret: clientSecret, Endpoints: f.endpoints(), Now: clock,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return fb
}

func TestFacebookAuthorizeURL(t *testing.T) {
	t.Parallel()
	fb, err := socialidp.NewFacebook(socialidp.FacebookConfig{AppID: clientID, AppSecret: clientSecret})
	if err != nil {
		t.Fatal(err)
	}
	raw := fb.AuthorizeURL(write.AuthRequest{RedirectURI: redirectURI, State: "s", Nonce: nonce, CodeChallenge: "c"})
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "www.facebook.com" || !strings.HasSuffix(u.Path, "/dialog/oauth") {
		t.Errorf("address = %s", raw)
	}
	q := u.Query()
	for k, v := range map[string]string{
		"scope": "public_profile", "state": "s", "code_challenge_method": "S256",
		"code_challenge": "c", "client_id": clientID, "response_type": "code",
	} {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if q.Has("nonce") || strings.Contains(raw, clientSecret) {
		t.Errorf("address carries a nonce or the secret: %s", raw)
	}
}

func TestFacebookExchange(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.debug = `{"data":{"app_id":"` + clientID + `","user_id":"fb-user-1","is_valid":true,"type":"USER"}}`
	claims, err := f.facebook().Exchange(t.Context(), "good-code", verifier, redirectURI)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != "fb-user-1" || claims.Nonce != "" {
		t.Errorf("claims = %+v", claims)
	}
	if got := (<-f.seen).Get("client_secret"); got != clientSecret {
		t.Errorf("token request secret = %q", got)
	}
	req := <-f.debugReq
	if req.URL.Query().Get("input_token") != "user-token" {
		t.Errorf("debug input_token = %q", req.URL.Query().Get("input_token"))
	}
	// The app token is in the header, never in the address.
	if req.Header.Get("Authorization") != "Bearer "+clientID+"|"+clientSecret || strings.Contains(req.URL.String(), clientSecret) {
		t.Errorf("app token placement wrong: %q %s", req.Header.Get("Authorization"), req.URL)
	}
}

func TestFacebookRefusals(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"other app":     `{"data":{"app_id":"other","user_id":"u","is_valid":true}}`,
		"invalid":       `{"data":{"app_id":"` + clientID + `","user_id":"u","is_valid":false}}`,
		"no user":       `{"data":{"app_id":"` + clientID + `","is_valid":true}}`,
		"expired":       `{"data":{"app_id":"` + clientID + `","user_id":"u","is_valid":true,"expires_at":1700000000}}`,
		"error body":    `{"error":{"message":"bad"}}`,
		"not json":      `nope`,
		"empty data":    `{"data":{}}`,
		"empty answer":  `{}`,
		"wrong app int": `{"data":{"app_id":5,"user_id":"u","is_valid":true}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			f.debug = body
			if _, err := f.facebook().Exchange(t.Context(), "good-code", verifier, redirectURI); !errors.Is(err, data.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestFacebookErrors(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.debug = `{"data":{"app_id":"` + clientID + `","user_id":"u","is_valid":true}}`
	fb := f.facebook()
	if _, err := fb.Exchange(t.Context(), "bad-code", verifier, redirectURI); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("bad code: %v", err)
	}
	f.debugSt = http.StatusBadGateway
	if _, err := fb.Exchange(t.Context(), "good-code", verifier, redirectURI); !errors.Is(err, data.ErrUnavailable) {
		t.Errorf("debug outage: %v", err)
	}
	f.srv.Close()
	_, err := fb.Exchange(t.Context(), "good-code", verifier, redirectURI)
	if !errors.Is(err, data.ErrUnavailable) || strings.Contains(err.Error(), clientSecret) {
		t.Errorf("unreachable: %v", err)
	}
}

func TestOnlyFacebookIsNonceless(t *testing.T) {
	t.Parallel()
	var g write.IdentityProvider = &socialidp.Google{}
	if _, ok := g.(write.NoncelessProvider); ok {
		t.Error("google must return the nonce")
	}
}
