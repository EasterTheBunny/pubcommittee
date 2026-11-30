package adminapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/httpx"
)

// Routes and log kinds of product roles.
const (
	RolesRoute      = PathPrefix + "/roles"
	KindRoleGranted = "role-granted"
	KindRoleRevoked = "role-revoked"

	maxVerificationLen = 200
)

// grantableRole reports whether a grant may name role. Administrator access is not grantable here.
func grantableRole(role string) bool {
	return role == "steward" || role == "moderator" || role == "office"
}

// RoleBook grants and revokes product roles in the private store. It is a
// port of this package so admin-api links no private-store code: the
// implementation lives with the wiring that has the private ports.
type RoleBook interface {
	// Grant makes the person the provider identity names hold role for scope
	// from now on, and returns the grant's public role id, for example
	// "moderator-3". ErrNotFound if the person has no account.
	Grant(ctx context.Context, g RoleGrantRequest) (publicID string, err error)
	// Revoke ends a grant at end; ErrNotFound if none.
	Revoke(ctx context.Context, publicID string, end time.Time) error
}

// RoleGrantRequest is what a RoleBook needs to grant a role. GrantedBy is the
// public operator id of the administrator who grants it.
type RoleGrantRequest struct {
	Provider  string
	Subject   string
	Role      string
	Scope     string
	GrantedBy string
	Start     time.Time
}

// GrantBody is the body of POST /roles. The person is named by provider
// identity, which only the private store can resolve and which is never logged.
// Verification records how a steward or office grant was verified and is
// required for those roles; it is not published.
type GrantBody struct {
	Reasoned

	Provider     string `json:"provider"`
	Subject      string `json:"subject"`
	Role         string `json:"role"`
	Scope        string `json:"scope"`
	Verification string `json:"verification,omitempty"`
}

// RoleResult answers a grant or a revocation.
type RoleResult struct {
	// ID is the public role id of the grant.
	ID    string `json:"id"`
	LogID string `json:"log_id"`
}

func (s *Server) roleBook(w http.ResponseWriter) (RoleBook, bool) {
	if s.Roles == nil {
		httpx.WriteProblem(w, http.StatusServiceUnavailable, "", "this target has no role store")
		return nil, false
	}
	return s.Roles, true
}

// grantRole grants a product role. The grant is made first, since its public
// id comes from the store; if the public log entry then fails, the grant is
// ended at once, so no grant outlives a missing log entry.
func (s *Server) grantRole(w http.ResponseWriter, r *http.Request) {
	book, ok := s.roleBook(w)
	if !ok {
		return
	}
	var b GrantBody
	if !decode(w, r, &b, func() string { return b.Reason }) {
		return
	}
	if err := validGrant(b); err != nil {
		s.fail(w, err)
		return
	}
	ctx, op := r.Context(), operatorOf(r.Context())
	now := s.Now().UTC()
	id, err := book.Grant(ctx, RoleGrantRequest{
		Provider: b.Provider, Subject: b.Subject, Role: b.Role, Scope: b.Scope, GrantedBy: op.ID, Start: now,
	})
	if err != nil {
		s.fail(w, fmt.Errorf("grant role: %w", err))
		return
	}
	le := s.entry(KindRoleGranted, "role/"+id, b.Reason, op)
	if err := s.Ports.Moderation.Record(ctx, le); err != nil {
		if rerr := book.Revoke(ctx, id, now.Add(time.Nanosecond)); rerr != nil {
			s.Log.Error("role grant not logged and not revoked", "role", id)
		}
		s.fail(w, fmt.Errorf("log role grant: %w", err))
		return
	}
	writeJSON(w, RoleResult{ID: id, LogID: le.ID})
}

func validGrant(b GrantBody) error {
	switch {
	case !grantableRole(b.Role):
		return fmt.Errorf("role must be steward, moderator, or office: %w", data.ErrInvalid)
	case b.Provider == "" || b.Subject == "" || strings.TrimSpace(b.Scope) == "":
		return fmt.Errorf("provider, subject, and scope are required: %w", data.ErrInvalid)
	case b.Role != "moderator" && strings.TrimSpace(b.Verification) == "":
		return fmt.Errorf("a steward or office grant records its verification: %w", data.ErrInvalid)
	case utf8.RuneCountInString(b.Verification) > maxVerificationLen:
		return fmt.Errorf("verification is too long: %w", data.ErrInvalid)
	}
	return nil
}

// revokeRole ends a grant now.
func (s *Server) revokeRole(w http.ResponseWriter, r *http.Request) {
	book, ok := s.roleBook(w)
	if !ok {
		return
	}
	body, ok := bodyReasoned(w, r)
	if !ok {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	le := s.entry(KindRoleRevoked, "role/"+id, body.Reason, operatorOf(ctx))
	if err := s.Ports.Moderation.Record(ctx, le); err != nil {
		s.fail(w, fmt.Errorf("log role revocation: %w", err))
		return
	}
	if err := book.Revoke(ctx, id, s.Now().UTC()); err != nil {
		s.fail(w, fmt.Errorf("revoke role: %w", err))
		return
	}
	writeJSON(w, RoleResult{ID: id, LogID: le.ID})
}
