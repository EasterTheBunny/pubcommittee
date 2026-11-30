package memwrite

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// identityKeySeparator joins the provider and the subject key in an identity map key.
const identityKeySeparator = "|"

// accountsDefaultLimit is the List page size when Page.Limit is zero, and
// accountsMaxLimit caps it.
const (
	accountsDefaultLimit = 100
	accountsMaxLimit     = 100
)

// Accounts is the in-memory store of accounts and identity links. One type
// implements both write.Accounts and write.Identities, so Resolve can create
// an account and its link under one lock.
type Accounts struct {
	mu         sync.Mutex
	accounts   map[write.AccountID]write.Account
	identities map[string]write.Identity
}

var (
	_ write.Accounts   = (*Accounts)(nil)
	_ write.Identities = (*Accounts)(nil)
)

// NewAccounts returns an empty store.
func NewAccounts() *Accounts {
	return &Accounts{
		accounts:   make(map[write.AccountID]write.Account),
		identities: make(map[string]write.Identity),
	}
}

// accountsPageLimit returns the page size List uses for a requested limit.
func accountsPageLimit(limit int) int {
	if limit <= 0 {
		return accountsDefaultLimit
	}
	return min(limit, accountsMaxLimit)
}

// List returns one page of account ids in ascending order. The cursor is the
// last id of the previous page; the page holds the ids greater than it, and
// Next is empty on the last page. No other account data is returned.
func (s *Accounts) List(_ context.Context, p data.Page) (data.Paged[write.AccountID], error) {
	limit := accountsPageLimit(p.Limit)
	after := write.AccountID(p.Cursor)
	s.mu.Lock()
	ids := make([]write.AccountID, 0, len(s.accounts))
	for id := range s.accounts {
		// The empty cursor is below every id, so it starts at the beginning.
		if id > after {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	slices.Sort(ids)
	var out data.Paged[write.AccountID]
	if len(ids) > limit {
		out.Items = ids[:limit]
		out.Next = string(ids[limit-1])
		return out, nil
	}
	out.Items = ids
	return out, nil
}

// identityKey is the map key of a provider identity.
func identityKey(p write.Provider, subject data.Keyed) string {
	return string(p) + identityKeySeparator + subject.String()
}

// Create stores a new account. ErrInvalid for an invalid account; ErrConflict
// if the id exists.
func (s *Accounts) Create(_ context.Context, a write.Account) error {
	if err := a.Validate(); err != nil {
		return fmt.Errorf("create account: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createLocked(a)
}

// createLocked stores a after the caller validated it; the caller holds the lock.
func (s *Accounts) createLocked(a write.Account) error {
	if _, ok := s.accounts[a.ID]; ok {
		return fmt.Errorf("create account: %w", data.ErrConflict)
	}
	s.accounts[a.ID] = a
	return nil
}

// Get returns an account; ErrNotFound if none.
func (s *Accounts) Get(_ context.Context, id write.AccountID) (write.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(id)
}

// getLocked returns the account of id; the caller holds the lock.
func (s *Accounts) getLocked(id write.AccountID) (write.Account, error) {
	a, ok := s.accounts[id]
	if !ok {
		return write.Account{}, fmt.Errorf("account: %w", data.ErrNotFound)
	}
	return a, nil
}

// Update changes an account and returns it. ErrNotFound if none; ErrInvalid
// for an empty display name or unknown status, and then the account is unchanged.
func (s *Accounts) Update(_ context.Context, id write.AccountID, u write.AccountUpdate) (write.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.getLocked(id)
	if err != nil {
		return write.Account{}, fmt.Errorf("update account: %w", err)
	}
	if u.DisplayName != nil {
		a.DisplayName = *u.DisplayName
	}
	if u.Tier != nil {
		a.Tier = *u.Tier
	}
	if u.Status != nil {
		a.Status = *u.Status
	}
	if err = a.Validate(); err != nil {
		return write.Account{}, fmt.Errorf("update account: %w", err)
	}
	s.accounts[id] = a
	return a, nil
}

// Delete removes an account and its identity links; ErrNotFound if none.
func (s *Accounts) Delete(_ context.Context, id write.AccountID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.getLocked(id); err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	delete(s.accounts, id)
	for key, link := range s.identities {
		if link.AccountID == id {
			delete(s.identities, key)
		}
	}
	return nil
}

// Resolve returns the account of the identity or, when there is none, creates
// fresh with the link in one step and reports created. ErrInvalid if fresh is
// invalid and there is no existing identity.
func (s *Accounts) Resolve(
	_ context.Context, provider write.Provider, subject data.Keyed, fresh write.Account,
) (write.Account, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := identityKey(provider, subject)
	if link, ok := s.identities[key]; ok {
		a, err := s.getLocked(link.AccountID)
		if err != nil {
			return write.Account{}, false, fmt.Errorf("resolve identity: %w", err)
		}
		return a, false, nil
	}
	if err := fresh.Validate(); err != nil {
		return write.Account{}, false, fmt.Errorf("resolve identity: %w", err)
	}
	if err := s.createLocked(fresh); err != nil {
		return write.Account{}, false, fmt.Errorf("resolve identity: %w", err)
	}
	s.identities[key] = write.Identity{Provider: provider, SubjectKey: subject, AccountID: fresh.ID}
	return fresh, true, nil
}

// Link links an identity to an existing account. Linking an identity already
// linked to the same account is a no-op; to another account it is ErrConflict.
// ErrNotFound if the account does not exist.
func (s *Accounts) Link(_ context.Context, id write.Identity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.getLocked(id.AccountID); err != nil {
		return fmt.Errorf("link identity: %w", err)
	}
	key := identityKey(id.Provider, id.SubjectKey)
	if have, ok := s.identities[key]; ok {
		if have.AccountID == id.AccountID {
			return nil
		}
		return fmt.Errorf("link identity: linked to another account: %w", data.ErrConflict)
	}
	s.identities[key] = id
	return nil
}

// ListForAccount returns the account's identities sorted by provider, then by
// subject key.
func (s *Accounts) ListForAccount(_ context.Context, acct write.AccountID) ([]write.Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []write.Identity
	for _, link := range s.identities {
		if link.AccountID == acct {
			out = append(out, link)
		}
	}
	slices.SortFunc(out, compareIdentities)
	return out, nil
}

// compareIdentities orders identities by provider, then by subject key.
func compareIdentities(a, b write.Identity) int {
	if c := cmp.Compare(a.Provider, b.Provider); c != 0 {
		return c
	}
	return cmp.Compare(a.SubjectKey.String(), b.SubjectKey.String())
}
