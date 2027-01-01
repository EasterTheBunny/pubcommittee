package memwrite

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Roles is the in-memory write.Roles. It holds grants keyed by id under its
// own lock and returns copies. Grant checks account ids against the Accounts
// store it was built with.
type Roles struct {
	mu       sync.Mutex
	accounts write.Accounts
	byID     map[string]write.RoleGrant
}

var _ write.Roles = (*Roles)(nil)

// NewRoles returns an empty Roles that checks account ids against accounts.
func NewRoles(accounts write.Accounts) *Roles {
	return &Roles{accounts: accounts, byID: make(map[string]write.RoleGrant)}
}

// Grant stores a grant. data.ErrInvalid for an empty id, role, or scope or an
// End that is set and not after Start; data.ErrConflict if the id exists;
// data.ErrNotFound if the account does not exist.
func (s *Roles) Grant(ctx context.Context, g write.RoleGrant) error {
	if g.ID == "" || g.Role == "" || g.Scope == "" || (!g.End.IsZero() && !g.End.After(g.Start)) {
		return fmt.Errorf("grant %q: %w", g.ID, data.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[g.ID]; ok {
		return fmt.Errorf("grant %q: %w", g.ID, data.ErrConflict)
	}
	if _, err := s.accounts.Get(ctx, g.AccountID); err != nil {
		if errors.Is(err, data.ErrNotFound) {
			return fmt.Errorf("grant %q: account: %w", g.ID, data.ErrNotFound)
		}
		return fmt.Errorf("grant %q: account: %w", g.ID, err)
	}
	s.byID[g.ID] = g
	return nil
}

// Revoke ends a grant at end. data.ErrNotFound if none; data.ErrInvalid if end
// is not after the grant's Start. A grant that already ends at or before end
// keeps its earlier end.
func (s *Roles) Revoke(_ context.Context, id string, end time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.byID[id]
	if !ok {
		return fmt.Errorf("revoke grant %q: %w", id, data.ErrNotFound)
	}
	if !end.After(g.Start) {
		return fmt.Errorf("revoke grant %q: end not after start: %w", id, data.ErrInvalid)
	}
	if !g.End.IsZero() && !g.End.After(end) {
		return nil
	}
	g.End = end
	s.byID[id] = g
	return nil
}

// ListForAccount returns every grant of an account, ended or not, sorted by
// Start then id.
func (s *Roles) ListForAccount(_ context.Context, acct write.AccountID) ([]write.RoleGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.grantsWhere(func(g write.RoleGrant) bool { return g.AccountID == acct })
	slices.SortFunc(out, compareGrantsByStart)
	return out, nil
}

// ListActive pages through the grants of role in force at t, sorted by id.
func (s *Roles) ListActive(
	_ context.Context, role write.Role, t time.Time, p data.Page,
) (data.Paged[write.RoleGrant], error) {
	s.mu.Lock()
	out := s.grantsWhere(func(g write.RoleGrant) bool { return g.Role == role && g.ActiveAt(t) })
	s.mu.Unlock()
	slices.SortFunc(out, compareGrantsByID)
	page, err := Paginate(out, p)
	if err != nil {
		return data.Paged[write.RoleGrant]{}, fmt.Errorf("list active roles: %w", err)
	}
	return page, nil
}

// grantsWhere returns the grants match reports true for, in no order. The
// caller holds s.mu.
func (s *Roles) grantsWhere(match func(write.RoleGrant) bool) []write.RoleGrant {
	var out []write.RoleGrant
	for _, g := range s.byID {
		if match(g) {
			out = append(out, g)
		}
	}
	return out
}

// compareGrantsByStart orders grants by Start, then by id.
func compareGrantsByStart(a, b write.RoleGrant) int {
	return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(a.ID, b.ID))
}

// compareGrantsByID orders grants by id.
func compareGrantsByID(a, b write.RoleGrant) int {
	return cmp.Compare(a.ID, b.ID)
}
