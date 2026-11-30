package write

import "context"

// AuthRequest is what write-api sends a provider to start one sign-in
// (OAuth authorization code with PKCE, `state`, and `nonce`).
type AuthRequest struct {
	RedirectURI   string // write-api's callback for this provider
	State         string
	Nonce         string
	CodeChallenge string // base64url(SHA-256(verifier)), method S256
}

// Claims are the only facts write-api keeps from a provider: the provider's
// subject id, hashed at once through Keys, and the nonce to check. Names and
// email addresses are never requested or returned (architecture § Sign-in).
type Claims struct {
	Subject string
	Nonce   string
}

// IdentityProvider is one sign-in provider. The deployed implementations are
// Google and Facebook (cloud phase); local and CI use the stand-in
// (adapters/localidp), which is never linked into a gcp build.
type IdentityProvider interface {
	// AuthorizeURL returns the address the browser is sent to.
	AuthorizeURL(req AuthRequest) string
	// Exchange trades the code and PKCE verifier for the claims; ErrInvalid
	// when the code is unknown, used, expired, or the verifier is wrong, and
	// ErrUnavailable when the provider cannot be reached.
	Exchange(ctx context.Context, code, verifier, redirectURI string) (Claims, error)
}

// NoncelessProvider is implemented by a provider whose sign-in protocol
// carries no nonce (Facebook's web login returns an access token, not an ID
// token). write-api then accepts empty Claims.Nonce from it, and only from it:
// the state check, the PKCE verifier, and the start cookie still bind the
// callback to the browser that began it. Every other provider must return the
// nonce it was sent.
type NoncelessProvider interface {
	IdentityProvider
	Nonceless()
}
