package writeapi_test

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// TestSignInStateIsBoundToTheBrowser: a callback with the state of another
// browser's sign-in is refused, and so is one with no sign-in of its own.
func TestSignInStateIsBoundToTheBrowser(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	a, c := e.browser(), e.browser()
	callback := a.startAndPick(subjTester)

	// A browser that never started a sign-in.
	if got := c.do(http.MethodGet, callback, nil, ""); got.StatusCode != http.StatusForbidden {
		t.Fatalf("callback with no sign-in: status %d", got.StatusCode)
	}
	// A browser that started its own sign-in, finishing it with A's state.
	other := c.startAndPick(subjSteward)
	u, err := url.Parse(other)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := url.Parse(callback)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("state", mine.Query().Get("state"))
	u.RawQuery = q.Encode()
	if got := c.do(http.MethodGet, u.String(), nil, ""); got.StatusCode != http.StatusForbidden {
		t.Fatalf("callback with another browser's state: status %d", got.StatusCode)
	}
	if c.me()["signed_in"] != false {
		t.Fatal("signed in by a foreign state")
	}
	// The record of the first browser is untouched: it still finishes.
	if got := a.do(http.MethodGet, callback, nil, ""); got.StatusCode != http.StatusFound || a.me()["signed_in"] != true {
		t.Fatalf("own callback: status %d", got.StatusCode)
	}
}

// TestForgedCallbackDoesNotSignOut: a callback reaching a signed-in browser
// without a sign-in record leaves its session alone.
func TestForgedCallbackDoesNotSignOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, _ := signedIn(t, e, subjTester)
	if got := b.do(http.MethodGet, "/auth/google/callback?code=x&state=y", nil, ""); got.StatusCode != http.StatusForbidden {
		t.Fatalf("forged callback: status %d", got.StatusCode)
	}
	if b.me()["signed_in"] != true {
		t.Fatal("forged callback ended the session")
	}
}

// TestSignInWhileSignedInRevokesTheOldSession: completing a second sign-in
// ends the session held when it began; abandoning it leaves that session be.
func TestSignInWhileSignedInRevokesTheOldSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b, _ := signedIn(t, e, subjTester)
	old := b.cookies["__session"]
	b.startAndPick(subjTester)
	if _, err := e.ports.Sessions.Get(t.Context(), old, e.clock()); err != nil {
		t.Fatalf("old session ended before the sign-in finished: %v", err)
	}
	b.cookies["__session"] = old // a browser that abandoned the second sign-in
	callback := b.startAndPick(subjTester)
	if got := b.do(http.MethodGet, callback, nil, ""); got.StatusCode != http.StatusFound {
		t.Fatalf("callback: %d", got.StatusCode)
	}
	if _, err := e.ports.Sessions.Get(t.Context(), old, e.clock()); err == nil {
		t.Fatal("old session still live after the new sign-in")
	}
	if b.me()["signed_in"] != true {
		t.Fatal("not signed in after the second sign-in")
	}
}

// TestSignInExpires: a sign-in finished after its expiry is refused and its
// record is gone.
func TestSignInExpires(t *testing.T) {
	t.Parallel()
	e := newEnv(t, envOpts{})
	b := e.browser()
	callback := b.startAndPick(subjTester)
	key := b.cookies["__session"]
	e.advance(11 * time.Minute)
	if got := b.do(http.MethodGet, callback, nil, ""); got.StatusCode != http.StatusForbidden {
		t.Fatalf("expired callback: status %d", got.StatusCode)
	}
	if _, err := e.ports.SignIns.Take(t.Context(), key, e.clock()); err == nil || !isNotFound(err) {
		t.Fatalf("expired record: %v", err)
	}
}

func isNotFound(err error) bool { return err != nil && errors.Is(err, data.ErrNotFound) }
