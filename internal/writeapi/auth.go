package writeapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	signInTTL     = 10 * time.Minute
	stateBytes    = 16
	verifierBytes = 32
	maxCodeLen    = 2048
	maxStateLen   = 512
	grantScope    = "us"
	grantedBy     = "invite"
	usCountry     = "US"
	day           = 24 * time.Hour
)

func (s *Server) provider(r *http.Request) (write.Provider, write.IdentityProvider, bool) {
	p := write.Provider(r.PathValue("provider"))
	idp, ok := s.cfg.Providers[p]
	return p, idp, ok && knownProvider(p)
}

func (s *Server) callbackURI(p write.Provider) string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + "/auth/" + string(p) + "/callback"
}

// setCookie sets the one cookie write-api uses: `__session`, host-only, path
// "/". It carries the session id, or while a sign-in is in flight the key of
// the sign-in record (M2-27). Firebase Hosting forwards no other cookie.
func (s *Server) setCookie(w http.ResponseWriter, value string, maxAge int) {
	// Secure is dropped only by COOKIE_INSECURE, for a local stack served over plain HTTP.
	//nolint:gosec // Secure follows configuration; HttpOnly and SameSite=Lax are always set
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: !s.cfg.CookieInsecure, SameSite: http.SameSiteLaxMode,
	})
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// startSignIn records the sign-in server side, keyed by a random value it
// puts in `__session`, and redirects the browser to the provider.
func (s *Server) startSignIn(w http.ResponseWriter, r *http.Request) {
	p, idp, ok := s.provider(r)
	if !ok {
		writeProblem(w, http.StatusNotFound, typeNotFound, "unknown provider", "")
		return
	}
	if !s.allow(w, r, classAuth, s.clientID(r)) {
		return
	}
	in := write.SignIn{Provider: p, ExpiresAt: s.now().UTC().Add(signInTTL)}
	if next := r.URL.Query().Get("next"); next != "" {
		in.Next = s.nextURL(next)
	}
	for _, f := range []struct {
		dst *string
		n   int
	}{{&in.Key, tokenBytes}, {&in.State, stateBytes}, {&in.Nonce, stateBytes}, {&in.Verifier, verifierBytes}} {
		v, err := randomToken(f.n)
		if err != nil {
			problemFor(w, data.ErrUnavailable)
			return
		}
		*f.dst = v
	}
	in.OldSessionHash = s.heldSession(r)
	// Best effort housekeeping; a failure only leaves expired rows for the next one.
	_, _ = s.ports.SignIns.DeleteExpired(r.Context(), s.now().UTC())
	if err := s.ports.SignIns.Create(r.Context(), in); err != nil {
		s.log.WarnContext(r.Context(), "create sign-in failed", "err", err)
		problemFor(w, err)
		return
	}
	s.setCookie(w, in.Key, int(signInTTL.Seconds()))
	loc := idp.AuthorizeURL(write.AuthRequest{
		RedirectURI: s.callbackURI(p), State: in.State, Nonce: in.Nonce, CodeChallenge: pkceChallenge(in.Verifier),
	})
	w.Header().Set("Location", loc)
	w.WriteHeader(http.StatusFound)
}

// heldSession returns the hash of the id of the session the browser holds,
// which a completed sign-in revokes; empty when there is none. A browser that starts
// twice holds the first sign-in's key, whose record is replaced and whose old
// session carries over.
func (s *Server) heldSession(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return ""
	}
	now := s.now().UTC()
	if _, err := s.ports.Sessions.Get(r.Context(), c.Value, now); err == nil {
		return write.SessionHash(c.Value)
	}
	if prev, err := s.ports.SignIns.Take(r.Context(), c.Value, now); err == nil {
		return prev.OldSessionHash
	}
	return ""
}

// takeSignIn returns the sign-in bound to this browser's `__session` cookie,
// and consumes it. A cookie with no record (another browser's session, an old
// key) is left alone, so a forged callback cannot sign anyone out.
func (s *Server) takeSignIn(w http.ResponseWriter, r *http.Request, p write.Provider) (write.SignIn, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return write.SignIn{}, false
	}
	in, err := s.ports.SignIns.Take(r.Context(), c.Value, s.now().UTC())
	if err != nil {
		return write.SignIn{}, false
	}
	s.setCookie(w, "", -1)
	if in.Provider != p {
		return write.SignIn{}, false
	}
	return in, true
}

// finishSignIn checks state, exchanges the code, applies the test-user gate,
// resolves the account, and opens the session.
func (s *Server) finishSignIn(w http.ResponseWriter, r *http.Request) {
	p, idp, ok := s.provider(r)
	if !ok {
		writeProblem(w, http.StatusNotFound, typeNotFound, "unknown provider", "")
		return
	}
	if !s.allow(w, r, classAuth, s.clientID(r)) {
		return
	}
	in, code, ok := s.callbackInput(w, r, p)
	if !ok {
		return
	}
	subject, ok := s.exchange(w, r, p, idp, in, code)
	if !ok {
		return
	}
	acct, err := s.signInAccount(r, p, subject)
	switch {
	case errors.Is(err, errNotInvited):
		problemForbidden(w, "this account is not an invited tester")
		return
	case err != nil:
		s.log.WarnContext(r.Context(), "sign-in failed", "err", err)
		problemFor(w, err)
		return
	}
	if acct.Status != write.AccountActive {
		problemForbidden(w, "the account is suspended")
		return
	}
	s.replaceSession(w, r, acct.ID, in)
}

// callbackInput checks the query and the sign-in record bound to the cookie; it answers the
// problem itself when either is wrong.
func (s *Server) callbackInput(
	w http.ResponseWriter, r *http.Request, p write.Provider,
) (write.SignIn, string, bool) {
	q := r.URL.Query()
	code, state := q.Get("code"), q.Get("state")
	if code == "" || state == "" || len(code) > maxCodeLen || len(state) > maxStateLen {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "code and state are required", "")
		return write.SignIn{}, "", false
	}
	in, ok := s.takeSignIn(w, r, p)
	if !ok || subtle.ConstantTimeCompare([]byte(state), []byte(in.State)) != 1 {
		problemForbidden(w, "the sign-in did not start here or has expired")
		return write.SignIn{}, "", false
	}
	return in, code, true
}

// exchange trades the code for the provider subject and checks the nonce; it
// answers the problem itself on failure.
func (s *Server) exchange(
	w http.ResponseWriter, r *http.Request, p write.Provider, idp write.IdentityProvider, in write.SignIn, code string,
) (string, bool) {
	claims, err := idp.Exchange(r.Context(), code, in.Verifier, s.callbackURI(p))
	switch {
	case errors.Is(err, data.ErrUnavailable):
		problemFor(w, err)
		return "", false
	case err != nil:
		problemForbidden(w, "the provider refused the sign-in")
		return "", false
	}
	if claims.Subject == "" || !nonceOK(idp, claims.Nonce, in.Nonce) {
		problemForbidden(w, "the provider answer does not match the sign-in")
		return "", false
	}
	return claims.Subject, true
}

var errNotInvited = errors.New("identity is not invited")

// signInAccount applies the gate and returns the account of the identity,
// creating it (with the invite's roles) the first time.
func (s *Server) signInAccount(r *http.Request, p write.Provider, subject string) (write.Account, error) {
	key, moves, err := s.identityMoves(r.Context(), p, subject)
	if err != nil {
		return write.Account{}, err
	}
	roles, invited := s.invites.roles(key)
	if !invited {
		return write.Account{}, errNotInvited
	}
	if err := s.moveIdentity(r.Context(), p, moves); err != nil {
		return write.Account{}, err
	}
	return s.resolveAccount(r.Context(), p, key, roles, s.usAtSignup(r))
}

// usAtSignup reports whether the edge says the client is in the US. Only the
// boolean is kept; the address is not read.
func (s *Server) usAtSignup(r *http.Request) bool {
	c := s.cfg.DefaultCountry
	if h := s.cfg.CountryHeader; h != "" {
		if v := r.Header.Get(h); v != "" {
			c = v
		}
	}
	return strings.EqualFold(strings.TrimSpace(c), usCountry)
}

// resolveAccount finds or creates the account of an identity and grants the
// invite's roles to a new one.
func (s *Server) resolveAccount(
	ctx context.Context, p write.Provider, key data.Keyed, roles []write.Role, us bool,
) (write.Account, error) {
	id, err := randomToken(stateBytes)
	if err != nil {
		return write.Account{}, fmt.Errorf("account id: %w", data.ErrUnavailable)
	}
	name, err := pseudonym()
	if err != nil {
		return write.Account{}, fmt.Errorf("display name: %w", data.ErrUnavailable)
	}
	now := s.now().UTC()
	fresh := write.Account{
		ID: write.AccountID(id), CreatedOn: now.Truncate(day), Tier: 1,
		DisplayName: name, USAtSignup: us, Status: write.AccountActive,
	}
	acct, created, err := s.ports.Identities.Resolve(ctx, p, key, fresh)
	if err != nil {
		return write.Account{}, fmt.Errorf("resolve identity: %w", err)
	}
	if !created {
		return acct, nil
	}
	for _, role := range roles {
		// The grant id is the public role id of the holder, for example "moderator-3".
		g := write.RoleGrant{AccountID: acct.ID, Role: role, Scope: grantScope, GrantedBy: grantedBy, Start: now}
		if _, err := write.GrantPublic(ctx, s.ports.Roles, g); err != nil {
			return write.Account{}, fmt.Errorf("grant role: %w", err)
		}
	}
	return acct, nil
}

// Provision creates the account of every invite that has none, with its
// roles. It is idempotent and serves `scripts/local.sh seed`. Raw subjects
// are used only here.
func (s *Server) Provision(ctx context.Context, invites []Invite) error {
	for _, inv := range invites {
		key, moves, err := s.identityMoves(ctx, inv.Provider, inv.Subject)
		if err != nil {
			return err
		}
		if err := s.moveIdentity(ctx, inv.Provider, moves); err != nil {
			return err
		}
		if _, err := s.resolveAccount(ctx, inv.Provider, key, inv.Roles, s.cfg.DefaultCountry == usCountry); err != nil {
			return err
		}
	}
	return nil
}

// replaceSession ends the session the browser held when the sign-in began, opens a new one
// (new id and token, so nothing carries over), and redirects to the web host.
func (s *Server) replaceSession(w http.ResponseWriter, r *http.Request, acct write.AccountID, in write.SignIn) {
	ctx := r.Context()
	if in.OldSessionHash != "" {
		_ = s.ports.Sessions.DeleteByHash(ctx, in.OldSessionHash)
	}
	id, err1 := randomToken(tokenBytes)
	csrf, err2 := randomToken(tokenBytes)
	if err1 != nil || err2 != nil {
		problemFor(w, data.ErrUnavailable)
		return
	}
	now := s.now().UTC()
	sess := write.Session{ID: id, AccountID: acct, CSRFToken: csrf, CreatedAt: now, ExpiresAt: now.Add(s.cfg.SessionTTL)}
	if err := s.ports.Sessions.Create(ctx, sess); err != nil {
		s.log.WarnContext(ctx, "create session failed", "err", err)
		problemFor(w, err)
		return
	}
	// Best effort housekeeping; a failure only leaves expired rows for the next sign-in.
	_, _ = s.ports.Sessions.DeleteExpired(ctx, now)
	s.setCookie(w, id, int(s.cfg.SessionTTL.Seconds()))
	dest := s.cfg.WebURL
	if in.Next != "" {
		dest = in.Next
	}
	w.Header().Set("Location", dest)
	w.WriteHeader(http.StatusFound)
}

// signOut deletes the session record and clears the cookie.
func (s *Server) signOut(w http.ResponseWriter, r *http.Request, p Principal) {
	if err := s.ports.Sessions.Delete(r.Context(), p.Session.ID); err != nil {
		problemFor(w, err)
		return
	}
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// nonceOK compares the nonce the provider returned with the one sent. Only a
// provider that declares it carries no nonce (Facebook's web login) may return
// none; the state, the PKCE verifier, and the start cookie still bind it.
func nonceOK(idp write.IdentityProvider, got, want string) bool {
	if got == "" {
		_, nonceless := idp.(write.NoncelessProvider)
		return nonceless
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
