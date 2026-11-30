package socialidp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// facebookVersion is the Graph API version in every address. Facebook retires
// versions about two years after release; moving it is a deliberate change,
// tested in dev.
const facebookVersion = "v23.0"

const (
	facebookAuthURL  = "https://www.facebook.com/" + facebookVersion + "/dialog/oauth"
	facebookTokenURL = "https://graph.facebook.com/" + facebookVersion + "/oauth/access_token"
	facebookDebugURL = "https://graph.facebook.com/debug_token"
	// facebookScope is the only scope asked for. public_profile is the default grant; the user id is all that is read.
	facebookScope = "public_profile"
)

// FacebookConfig configures the Facebook adapter. New validates it without I/O.
type FacebookConfig struct {
	AppID     string
	AppSecret string // read from Secret Manager by the caller; never logged
	Endpoints *Endpoints
	// HTTPClient nil: a client with a timeout that follows no redirect.
	HTTPClient *http.Client
	Now        func() time.Time // nil: time.Now
}

// Facebook is the Facebook sign-in provider. It is safe for concurrent use.
type Facebook struct {
	cfg    FacebookConfig
	ep     Endpoints
	client *http.Client
	now    func() time.Time
}

var _ write.NoncelessProvider = (*Facebook)(nil)

// NewFacebook validates cfg and returns the provider. It makes no network call.
func NewFacebook(cfg FacebookConfig) (*Facebook, error) {
	if cfg.AppID == "" || cfg.AppSecret == "" {
		return nil, fmt.Errorf("socialidp: facebook app id and secret are required: %w", data.ErrInvalid)
	}
	ep := Endpoints{Auth: facebookAuthURL, Token: facebookTokenURL, Debug: facebookDebugURL}
	test := cfg.Endpoints != nil
	if test {
		ep = *cfg.Endpoints
	}
	for name, raw := range map[string]string{"auth": ep.Auth, "token": ep.Token, "debug": ep.Debug} {
		if err := checkEndpoint(name, raw, test); err != nil {
			return nil, err
		}
	}
	f := &Facebook{cfg: cfg, ep: ep, client: cfg.HTTPClient, now: cfg.Now}
	if f.client == nil {
		f.client = defaultClient()
	}
	if f.now == nil {
		f.now = time.Now
	}
	return f, nil
}

// Nonceless marks Facebook's web login as carrying no nonce (write.NoncelessProvider).
func (*Facebook) Nonceless() {}

// AuthorizeURL returns the Facebook dialog address: code flow, the
// public_profile scope only, PKCE S256, and write-api's state. Facebook's web
// login has no nonce, so none is sent.
func (f *Facebook) AuthorizeURL(req write.AuthRequest) string {
	q := url.Values{
		"response_type":         {paramCode},
		paramClientID:           {f.cfg.AppID},
		paramRedirectURI:        {req.RedirectURI},
		"scope":                 {facebookScope},
		"state":                 {req.State},
		"code_challenge":        {req.CodeChallenge},
		"code_challenge_method": {"S256"},
	}
	return f.ep.Auth + "?" + q.Encode()
}

// Exchange trades the code for a user access token, then asks Facebook to
// debug that token with the app's own token: it must be valid, issued to this
// app, and name a user. The user id is the subject; the token is dropped at
// once and never stored.
func (f *Facebook) Exchange(ctx context.Context, code, verifier, redirectURI string) (write.Claims, error) {
	if code == "" || verifier == "" {
		return write.Claims{}, fmt.Errorf("socialidp: code and verifier are required: %w", data.ErrInvalid)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	form := tokenForm(f.cfg.AppID, f.cfg.AppSecret, code, verifier, redirectURI)
	if err := postForm(ctx, f.client, f.ep.Token, form, &tok); err != nil {
		return write.Claims{}, err
	}
	if tok.AccessToken == "" {
		return write.Claims{}, fmt.Errorf("socialidp: facebook returned no access token: %w", data.ErrInvalid)
	}
	return f.debug(ctx, tok.AccessToken)
}

// debug checks the user token against Facebook's debug endpoint. The app
// token travels in the Authorization header, not the address.
func (f *Facebook) debug(ctx context.Context, userToken string) (write.Claims, error) {
	u := f.ep.Debug + "?" + url.Values{"input_token": {userToken}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return write.Claims{}, fmt.Errorf("socialidp: request: %w", data.ErrInvalid)
	}
	req.Header.Set("Authorization", "Bearer "+f.cfg.AppID+"|"+f.cfg.AppSecret)
	req.Header.Set("Accept", "application/json")
	var out struct {
		Data struct {
			AppID     string `json:"app_id"`
			UserID    string `json:"user_id"`
			IsValid   bool   `json:"is_valid"`
			ExpiresAt int64  `json:"expires_at"`
		} `json:"data"`
	}
	if err := do(f.client, req, &out); err != nil {
		return write.Claims{}, err
	}
	d := out.Data
	// expires_at is 0 for a token that does not expire.
	expired := d.ExpiresAt != 0 && f.now().After(time.Unix(d.ExpiresAt, 0).Add(clockSkew))
	if !d.IsValid || d.AppID != f.cfg.AppID || d.UserID == "" || expired {
		return write.Claims{}, fmt.Errorf("socialidp: facebook token refused: %w", data.ErrInvalid)
	}
	return write.Claims{Subject: d.UserID}, nil
}
