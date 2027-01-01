package socialidp

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Google's published OpenID Connect endpoints.
const (
	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL = "https://oauth2.googleapis.com/token" //nolint:gosec // an address, not a credential
	googleJWKSURL  = "https://www.googleapis.com/oauth2/v3/certs"
	// googleScope is the only scope asked for: the ID token carries the subject, nothing else is read.
	googleScope = "openid"
	// jwksTTL is how long fetched keys are used; an unknown key id refetches no more than once per jwksMinRefetch.
	jwksTTL        = time.Hour
	jwksMinRefetch = time.Minute
	rs256          = "RS256"
	maxTokenLen    = 16 << 10
)

// googleIssuers returns the issuers Google documents for ID tokens.
func googleIssuers() []string { return []string{"https://accounts.google.com", "accounts.google.com"} }

// Endpoints overrides the provider addresses. Only tests set it; a nil
// Endpoints means the provider's own, over https.
type Endpoints struct {
	Auth    string
	Token   string
	JWKS    string // Google: the signing keys
	Debug   string // Facebook: the token debug address
	Issuers []string
}

// GoogleConfig configures the Google adapter. New validates it without I/O.
type GoogleConfig struct {
	ClientID     string
	ClientSecret string // read from Secret Manager by the caller; never logged
	Endpoints    *Endpoints
	HTTPClient   *http.Client     // nil: a client with a timeout that follows no redirect
	Now          func() time.Time // nil: time.Now
}

// Google is the Google sign-in provider. It is safe for concurrent use.
type Google struct {
	cfg     GoogleConfig
	ep      Endpoints
	client  *http.Client
	now     func() time.Time
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey // by key id; guarded by mu
	fetched time.Time                 // guarded by mu
}

var _ write.IdentityProvider = (*Google)(nil)

// NewGoogle validates cfg and returns the provider. It makes no network call.
func NewGoogle(cfg GoogleConfig) (*Google, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, fmt.Errorf("socialidp: google client id and secret are required: %w", data.ErrInvalid)
	}
	ep := Endpoints{Auth: googleAuthURL, Token: googleTokenURL, JWKS: googleJWKSURL, Issuers: googleIssuers()}
	test := cfg.Endpoints != nil
	if test {
		ep = *cfg.Endpoints
	}
	for name, raw := range map[string]string{"auth": ep.Auth, "token": ep.Token, "jwks": ep.JWKS} {
		if err := checkEndpoint(name, raw, test); err != nil {
			return nil, err
		}
	}
	if len(ep.Issuers) == 0 {
		return nil, fmt.Errorf("socialidp: google issuers: %w", data.ErrInvalid)
	}
	g := &Google{cfg: cfg, ep: ep, client: cfg.HTTPClient, now: cfg.Now}
	if g.client == nil {
		g.client = defaultClient()
	}
	if g.now == nil {
		g.now = time.Now
	}
	return g, nil
}

// AuthorizeURL returns the Google address the browser is sent to: code flow,
// the openid scope only, PKCE S256, and write-api's state and nonce.
func (g *Google) AuthorizeURL(req write.AuthRequest) string {
	q := url.Values{
		"response_type":         {paramCode},
		paramClientID:           {g.cfg.ClientID},
		paramRedirectURI:        {req.RedirectURI},
		"scope":                 {googleScope},
		"state":                 {req.State},
		"nonce":                 {req.Nonce},
		"code_challenge":        {req.CodeChallenge},
		"code_challenge_method": {"S256"},
	}
	return g.ep.Auth + "?" + q.Encode()
}

// Exchange trades the code and verifier for the ID token, checks its
// signature (against Google's published keys), issuer, audience, and expiry,
// and returns the subject and the token's nonce. write-api compares the nonce
// with the one it sent.
func (g *Google) Exchange(ctx context.Context, code, verifier, redirectURI string) (write.Claims, error) {
	if code == "" || verifier == "" {
		return write.Claims{}, fmt.Errorf("socialidp: code and verifier are required: %w", data.ErrInvalid)
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	form := tokenForm(g.cfg.ClientID, g.cfg.ClientSecret, code, verifier, redirectURI)
	if err := postForm(ctx, g.client, g.ep.Token, form, &tok); err != nil {
		return write.Claims{}, err
	}
	return g.verify(ctx, tok.IDToken)
}

// idClaims are the ID token claims read; nothing else is decoded.
type idClaims struct {
	Issuer   string   `json:"iss"`
	Subject  string   `json:"sub"`
	Audience audience `json:"aud"`
	Azp      string   `json:"azp"`
	Expiry   int64    `json:"exp"`
	IssuedAt int64    `json:"iat"`
	Nonce    string   `json:"nonce"`
}

// audience is a JWT aud: one string or a list.
type audience []string

// UnmarshalJSON accepts both forms.
func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return fmt.Errorf("aud: %w", err)
	}
	*a = many
	return nil
}

// verify checks a compact RS256 ID token and returns its claims.
func (g *Google) verify(ctx context.Context, token string) (write.Claims, error) {
	bad := fmt.Errorf("socialidp: id token refused: %w", data.ErrInvalid)
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > maxTokenLen {
		return write.Claims{}, bad
	}
	kid, ok := tokenKeyID(parts[0])
	if !ok {
		return write.Claims{}, bad
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return write.Claims{}, bad
	}
	key, err := g.key(ctx, kid)
	if err != nil {
		return write.Claims{}, err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return write.Claims{}, bad
	}
	var c idClaims
	if decodePart(parts[1], &c) != nil || !g.claimsOK(c) {
		return write.Claims{}, bad
	}
	return write.Claims{Subject: c.Subject, Nonce: c.Nonce}, nil
}

// tokenKeyID returns the key id of an RS256 token header; any other
// algorithm (none, HS256) is refused.
func tokenKeyID(header string) (string, bool) {
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if decodePart(header, &hdr) != nil || hdr.Alg != rs256 || hdr.Kid == "" {
		return "", false
	}
	return hdr.Kid, true
}

// claimsOK checks issuer, audience, authorized party, subject, nonce
// presence, and the times.
func (g *Google) claimsOK(c idClaims) bool {
	now := g.now()
	switch {
	case !slices.Contains(g.ep.Issuers, c.Issuer),
		!slices.Contains(c.Audience, g.cfg.ClientID),
		len(c.Audience) > 1 && c.Azp != g.cfg.ClientID,
		c.Azp != "" && c.Azp != g.cfg.ClientID,
		c.Subject == "", c.Nonce == "",
		now.After(time.Unix(c.Expiry, 0).Add(clockSkew)),
		time.Unix(c.IssuedAt, 0).After(now.Add(clockSkew)):
		return false
	}
	return true
}

func decodePart(part string, out any) error {
	b, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

// key returns the signing key with id kid, fetching the published set when
// the cache is old or the id is unknown (at most once a minute).
func (g *Google) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	k, ok := g.keys[kid]
	fresh := now.Sub(g.fetched) < jwksTTL
	if ok && fresh {
		return k, nil
	}
	if !ok && now.Sub(g.fetched) < jwksMinRefetch {
		return nil, fmt.Errorf("socialidp: unknown signing key: %w", data.ErrInvalid)
	}
	keys, err := g.fetchKeys(ctx)
	if err != nil {
		return nil, err
	}
	g.keys, g.fetched = keys, now
	if k, ok = keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("socialidp: unknown signing key: %w", data.ErrInvalid)
}

// jwk is one RSA key of a JWK Set.
type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

func (g *Google) fetchKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.ep.JWKS, nil)
	if err != nil {
		return nil, fmt.Errorf("socialidp: jwks request: %w", data.ErrInvalid)
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := do(g.client, req, &set); err != nil {
		return nil, err
	}
	out := make(map[string]*rsa.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if pub := k.public(); pub != nil {
			out[k.Kid] = pub
		}
	}
	return out, nil
}

// public returns the RSA key, or nil for one that is not a usable RSA key.
func (k jwk) public() *rsa.PublicKey {
	if k.Kty != "RSA" || k.Kid == "" {
		return nil
	}
	n, errN := base64.RawURLEncoding.DecodeString(k.N)
	e, errE := base64.RawURLEncoding.DecodeString(k.E)
	if errN != nil || errE != nil || len(n) < minModulusBytes {
		return nil
	}
	exp, ok := exponent(e)
	if !ok {
		return nil
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exp}
}

// minModulusBytes is the smallest RSA modulus accepted (2048 bits).
const minModulusBytes = 256

// exponent decodes a public exponent of at most four bytes, at least 3.
func exponent(b []byte) (int, bool) {
	if len(b) == 0 || len(b) > 4 {
		return 0, false
	}
	v := new(big.Int).SetBytes(b).Int64()
	return int(v), v >= 3 && v <= 1<<31-1
}
