// Package socialidp implements write.IdentityProvider for Google and Facebook,
// the two sign-in providers of tier 1 (design 08 § Social sign-in). Each asks
// for the least it can: Google the openid scope only (the ID token's subject),
// Facebook public_profile only (the user id). No name, email, or picture is
// requested or read; only the provider's subject leaves the adapter, and
// write-api hashes it at once through Keys.
//
// Both use the authorization code flow with PKCE (S256) and write-api's state.
// Client secrets are passed in by the caller (read from Secret Manager at
// start); this package never reads the environment and never logs or returns
// a secret, a code, or a token. The tests run against an in-process fake
// provider; the adapters never call a provider unless wired to.
package socialidp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

const (
	requestTimeout = 10 * time.Second
	// maxBody bounds every provider response read.
	maxBody = 1 << 20
	// clockSkew is the leeway on token times.
	clockSkew = time.Minute

	// Form and query parameter names shared by both providers.
	paramCode        = "code" // also the response_type value of the code flow
	paramClientID    = "client_id"
	paramRedirectURI = "redirect_uri"
)

// defaultClient has a timeout and never follows a redirect: a provider
// answer is read where it is asked, never somewhere it points to.
func defaultClient() *http.Client {
	return &http.Client{
		Timeout: requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// checkEndpoint requires an absolute URL, https unless allowHTTP (tests).
func checkEndpoint(name, raw string, allowHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && (!allowHTTP || u.Scheme != "http")) {
		return fmt.Errorf("socialidp: %s endpoint %q: %w", name, raw, data.ErrInvalid)
	}
	return nil
}

// do sends req and decodes a JSON object response into out. A 4xx is
// ErrInvalid (a code or token the provider refuses); a 5xx, 429, or transport
// failure is ErrUnavailable. The body is never put in an error.
func do(client *http.Client, req *http.Request, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("socialidp: request: %w", data.ErrUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("socialidp: read: %w", data.ErrUnavailable)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError:
		return fmt.Errorf("socialidp: status %d: %w", resp.StatusCode, data.ErrUnavailable)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("socialidp: status %d: %w", resp.StatusCode, data.ErrInvalid)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("socialidp: response is not the expected JSON: %w", data.ErrInvalid)
	}
	return nil
}

// postForm posts form to endpoint and decodes the answer.
func postForm(ctx context.Context, client *http.Client, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("socialidp: request: %w", data.ErrInvalid)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	return do(client, req, out)
}

// tokenForm is the token request both providers share; the secret goes in
// the POST body, never in a URL.
func tokenForm(clientID, clientSecret, code, verifier, redirectURI string) url.Values {
	return url.Values{
		"grant_type":     {"authorization_code"},
		paramCode:        {code},
		"code_verifier":  {verifier},
		paramRedirectURI: {redirectURI},
		paramClientID:    {clientID},
		"client_secret":  {clientSecret},
	}
}
