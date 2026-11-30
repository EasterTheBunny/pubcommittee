package writeapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// noNonce wraps a provider and drops the nonce from its claims, as a
// provider without one would.
type noNonce struct{ write.IdentityProvider }

func (p noNonce) Exchange(ctx context.Context, code, verifier, redirectURI string) (write.Claims, error) {
	c, err := p.IdentityProvider.Exchange(ctx, code, verifier, redirectURI)
	c.Nonce = ""
	return c, err //nolint:wrapcheck // a test wrapper passes the stand-in's answer through
}

// declared is noNonce that says so (as Facebook's adapter does).
type declared struct{ noNonce }

func (declared) Nonceless() {}

func TestEmptyNonceIsRefusedUnlessDeclared(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		wrap func(write.IdentityProvider) write.IdentityProvider
		want int
	}{
		"undeclared": {func(i write.IdentityProvider) write.IdentityProvider { return noNonce{i} }, http.StatusForbidden},
		"declared": {func(i write.IdentityProvider) write.IdentityProvider {
			return declared{noNonce{i}}
		}, http.StatusFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, envOpts{wrapIDP: c.wrap})
			if got := e.browser().signIn(subjTester).StatusCode; got != c.want {
				t.Errorf("callback status = %d, want %d", got, c.want)
			}
		})
	}
}
