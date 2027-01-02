package writeapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	sessionCookie = "__session"
	headerCSRF    = "X-Csrf-Token" // the canonical form of X-CSRF-Token
	tokenBytes    = 32
)

// Principal is the signed-in person of a request: the account and the
// session that authenticated it.
type Principal struct {
	Account write.Account
	Session write.Session
}

// PrincipalHandler serves a request for a signed-in person.
type PrincipalHandler func(w http.ResponseWriter, r *http.Request, p Principal)

// Server is the write-api HTTP service.
type Server struct {
	ports  write.PrivatePorts
	review ReviewPorts
	mod    ModerationPorts
	// notifyPorts is set when the inbox and push routes are registered.
	notifyPorts NotifyPorts
	cfg         Config
	log         *slog.Logger
	rec         Recorder
	now         func() time.Time
	lim         *limiter
	invites     inviteList
	mux         *http.ServeMux
	// pages renders the forms and account pages (formpages.go).
	pages *template.Template
}

// portsMissing reports whether a port every service needs is not set.
func portsMissing(p write.PrivatePorts) bool {
	return p.Accounts == nil || p.Identities == nil || p.Sessions == nil || p.SignIns == nil ||
		p.Roles == nil || p.Rekeyer == nil || p.Keys == nil
}

// New validates the configuration and builds the Server; it makes no
// network call except hashing the invites through Keys. Routes of later tasks
// are added with HandleWrite and HandleSession before Handler is used.
func New(ctx context.Context, d Deps) (*Server, error) {
	cfg := d.Config
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if portsMissing(d.Ports) {
		return nil, fmt.Errorf("writeapi: ports missing: %w", data.ErrInvalid)
	}
	s := &Server{ports: d.Ports, cfg: cfg.withDefaults(), mux: http.NewServeMux(), pages: parsePages()}
	s.now, s.log, s.rec = s.cfg.Now, s.cfg.Log, s.cfg.Metrics
	s.lim = newLimiter(d.Ports.Keys, s.cfg.Limits, s.now)
	inv, err := newInviteList(ctx, d.Ports.Keys, cfg.Invites)
	if err != nil {
		return nil, err
	}
	s.invites = inv
	s.cfg.Invites = nil // raw subjects are not kept
	s.routes()
	if err := s.setOptional(d); err != nil {
		return nil, err
	}
	return s, nil
}

// setOptional registers the routes whose ports are optional.
func (s *Server) setOptional(d Deps) error {
	if err := s.setReview(d.Review); err != nil {
		return err
	}
	s.signalRoutes()
	if err := s.setNotify(d.Notify); err != nil {
		return err
	}
	return s.setModeration(d.Moderation)
}

// Handler returns the service handler. Every response is private and
// uncacheable, only the configured web origin gets credentialed CORS headers
// (cors.go), and a request that carries an Authorization header is refused
// before anything else (no bearer tokens, no API keys).
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if s.cors(w, r) {
			return
		}
		if r.Header.Get("Authorization") != "" {
			s.count(r, "refused", barrierBearer)
			problemForbidden(w, "bearer tokens and API keys are not accepted")
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

// Mux returns the route table so a service can mount non-API routes (the
// local stand-in provider) on it. Mount only before serving.
func (s *Server) Mux() *http.ServeMux { return s.mux }

func (s *Server) routes() {
	s.mux.Handle("GET /auth/{provider}/start", http.HandlerFunc(s.startSignIn))
	s.mux.Handle("GET /auth/{provider}/callback", http.HandlerFunc(s.finishSignIn))
	s.mux.Handle("POST /auth/signout", s.guard(true, s.signOut))
	s.mux.Handle("GET /v1/me", http.HandlerFunc(s.getMe))
	s.mux.Handle("PUT /v1/me", s.guard(true, s.setDisplayName))
	s.formRoutes()
	s.pageRoutes()
	s.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, http.StatusNotFound, typeNotFound, "not found", "")
	})
}

// HandleWrite registers a write route: the request passes every barrier
// before h runs. pattern is a Go 1.22 pattern with a method, for example
// "POST /v1/threads".
func (s *Server) HandleWrite(pattern string, h PrincipalHandler) {
	s.mux.Handle(pattern, s.guard(true, h))
}

// HandleSession registers a route for a signed-in person that changes
// nothing (a private read): a session and the read rate limit, no Origin or
// anti-forgery token.
func (s *Server) HandleSession(pattern string, h PrincipalHandler) {
	s.mux.Handle(pattern, s.guard(false, h))
}

// HandleSessionPost registers a private read that is sent as a POST so its
// input is not in a URL: it changes nothing, passes every barrier of a write
// (Origin, session, account state, anti-forgery token), and takes the read
// budget, not the write budget.
func (s *Server) HandleSessionPost(pattern string, h PrincipalHandler) {
	s.mux.Handle(pattern, s.guardClass(true, classRead, h))
}

// guard applies the barriers in order: Origin (writes), session, account
// state, rate limit, anti-forgery token (writes).
func (s *Server) guard(isWrite bool, h PrincipalHandler) http.Handler {
	class := classRead
	if isWrite {
		class = classWrite
	}
	return s.guardClass(isWrite, class, h)
}

// guardClass is guard with the rate-limit class given; isWrite is true for
// a route that needs the Origin and the anti-forgery token (isWrite).
func (s *Server) guardClass(isWrite bool, class string, h PrincipalHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isWrite && !s.originOK(r) {
			s.count(r, "refused", BarrierOrigin)
			problemBarrier(w, BarrierOrigin, "the request does not come from the product's own pages")
			return
		}
		p, ok := s.authenticate(w, r)
		if !ok {
			s.count(r, "refused", barrierSession)
			return
		}
		if p.Account.Status != write.AccountActive {
			s.count(r, "refused", "suspended")
			problemForbidden(w, "the account is suspended")
			return
		}
		if !s.allow(w, r, class, string(p.Account.ID)) {
			s.count(r, "rate_limited", "")
			return
		}
		if isWrite && !csrfOK(r, p.Session) {
			s.count(r, "refused", BarrierAntiCSRF)
			problemBarrier(w, BarrierAntiCSRF, "the anti-forgery token is missing or wrong")
			return
		}
		if isWrite && class == classWrite {
			s.count(r, "accepted", "")
		}
		h(w, r, p)
	})
}

// count records one request without identity.
func (s *Server) count(r *http.Request, outcome, barrier string) {
	route := r.Pattern
	if route == "" {
		route = "unmatched"
	}
	s.rec.RecordWrite(r.Context(), route, outcome, barrier)
}

// originOK reports whether the Origin header is exactly the configured one.
func (s *Server) originOK(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o != "" && subtle.ConstantTimeCompare([]byte(o), []byte(s.cfg.WebOrigin)) == 1
}

func csrfOK(r *http.Request, sess write.Session) bool {
	t := r.Header.Get(headerCSRF)
	return t != "" && sess.CSRFToken != "" &&
		subtle.ConstantTimeCompare([]byte(t), []byte(sess.CSRFToken)) == 1
}

// allow takes a token or answers 429 (or 503 when the key service fails).
func (s *Server) allow(w http.ResponseWriter, r *http.Request, class, id string) bool {
	ok, retry, err := s.lim.allow(r.Context(), class, id)
	switch {
	case err != nil:
		s.log.WarnContext(r.Context(), "rate limiter unavailable", "err", err)
		writeProblem(w, http.StatusServiceUnavailable, typeUnavailable, "temporarily unavailable", "")
		return false
	case !ok:
		problemRateLimited(w, retry)
		return false
	}
	return true
}

// sessionFor returns the session and account of the request's cookie.
// ErrNotFound means no valid session.
func (s *Server) sessionFor(r *http.Request) (Principal, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return Principal{}, data.ErrNotFound
	}
	sess, err := s.ports.Sessions.Get(r.Context(), c.Value, s.now())
	if err != nil {
		return Principal{}, fmt.Errorf("session: %w", err)
	}
	acct, err := s.ports.Accounts.Get(r.Context(), sess.AccountID)
	if errors.Is(err, data.ErrNotFound) {
		_ = s.ports.Sessions.Delete(r.Context(), sess.ID)
		return Principal{}, fmt.Errorf("session account: %w", err)
	}
	if err != nil {
		return Principal{}, fmt.Errorf("session account: %w", err)
	}
	return Principal{Account: acct, Session: sess}, nil
}

// authenticate answers 401 or 503 itself and reports whether the request
// has a session.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	p, err := s.sessionFor(r)
	switch {
	case err == nil:
		return p, true
	case errors.Is(err, data.ErrNotFound):
		problemUnauthorized(w)
	default:
		s.log.WarnContext(r.Context(), "session lookup failed", "err", err)
		problemFor(w, err)
	}
	return Principal{}, false
}

// clientID returns the client address for rate limiting only; it is hashed by
// the limiter and never stored or logged.
func (s *Server) clientID(r *http.Request) string {
	if h := s.cfg.ClientIPHeader; h != "" {
		if v := r.Header.Get(h); v != "" {
			parts := strings.Split(v, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ActiveRoles returns the roles an account holds now, without repeats.
func (s *Server) ActiveRoles(ctx context.Context, acct write.AccountID) ([]write.Role, error) {
	grants, err := s.ports.Roles.ListForAccount(ctx, acct)
	if err != nil {
		return nil, fmt.Errorf("roles: %w", err)
	}
	now := s.now()
	var out []write.Role
	seen := map[write.Role]bool{}
	for _, g := range grants {
		if g.ActiveAt(now) && !seen[g.Role] {
			seen[g.Role] = true
			out = append(out, g.Role)
		}
	}
	return out, nil
}

// Ready reports whether the private store answers: an account lookup that
// finds nothing is healthy.
func (s *Server) Ready(ctx context.Context) error {
	if _, err := s.ports.Accounts.Get(ctx, "readiness-probe"); err != nil && !errors.Is(err, data.ErrNotFound) {
		return fmt.Errorf("private store: %w", err)
	}
	return nil
}
