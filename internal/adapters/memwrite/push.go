package memwrite

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Compile-time checks that the memory adapters implement their ports.
var (
	_ write.PushSubscriptions = (*PushSubscriptions)(nil)
	_ write.NotifyStates      = (*NotifyStates)(nil)
)

// pushSecrets is the part of a subscription that is encrypted with KeyPush.
type pushSecrets struct {
	Endpoint string `json:"endpoint"`
	P256DH   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// pushRecord is one stored subscription. The endpoint and keys exist only
// inside sealed; the id, account, and days are kept in clear.
type pushRecord struct {
	id         string
	accountID  write.AccountID
	sealed     write.Sealed
	createdDay time.Time
	lastOKDay  time.Time
}

// PushSubscriptions is the in-memory write.PushSubscriptions. It seals each
// subscription's endpoint and keys with write.KeyPush and opens them on read.
type PushSubscriptions struct {
	keys write.Keys
	mu   sync.Mutex
	byID map[string]pushRecord
}

// NewPushSubscriptions returns an empty store that seals with keys.
func NewPushSubscriptions(keys write.Keys) *PushSubscriptions {
	return &PushSubscriptions{keys: keys, byID: make(map[string]pushRecord)}
}

// validatePush reports ErrInvalid for an empty id, account, or endpoint.
func validatePush(s write.PushSubscription) error {
	switch {
	case s.ID == "":
		return fmt.Errorf("push subscription: empty id: %w", data.ErrInvalid)
	case s.AccountID == "":
		return fmt.Errorf("push subscription: empty account id: %w", data.ErrInvalid)
	case s.Endpoint == "":
		return fmt.Errorf("push subscription: empty endpoint: %w", data.ErrInvalid)
	}
	return nil
}

// Put stores or replaces a subscription by id; ErrInvalid for an empty id,
// account, or endpoint.
func (p *PushSubscriptions) Put(ctx context.Context, s write.PushSubscription) error {
	if err := validatePush(s); err != nil {
		return err
	}
	plain, err := json.Marshal(pushSecrets{Endpoint: s.Endpoint, P256DH: s.P256DH, Auth: s.Auth})
	if err != nil {
		return fmt.Errorf("push subscription %q: marshal: %w", s.ID, err)
	}
	sealed, err := p.keys.Encrypt(ctx, write.KeyPush, plain)
	if err != nil {
		return fmt.Errorf("push subscription %q: seal: %w", s.ID, err)
	}
	rec := pushRecord{
		id:         s.ID,
		accountID:  s.AccountID,
		sealed:     sealed,
		createdDay: s.CreatedDay,
		lastOKDay:  s.LastOKDay,
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.byID[s.ID] = rec
	return nil
}

// Delete removes one subscription; ErrNotFound if none.
func (p *PushSubscriptions) Delete(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.byID[id]; !ok {
		return fmt.Errorf("push subscription %q: %w", id, data.ErrNotFound)
	}
	delete(p.byID, id)
	return nil
}

// DeleteForAccount removes every subscription of an account and returns how many.
func (p *PushSubscriptions) DeleteForAccount(_ context.Context, acct write.AccountID) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for id, r := range p.byID {
		if r.accountID == acct {
			delete(p.byID, id)
			n++
		}
	}
	return n, nil
}

// recordsFor returns a copy of the account's records, sorted by id.
func (p *PushSubscriptions) recordsFor(acct write.AccountID) []pushRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []pushRecord
	for _, r := range p.byID {
		if r.accountID == acct {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b pushRecord) int {
		switch {
		case a.id < b.id:
			return -1
		case a.id > b.id:
			return 1
		}
		return 0
	})
	return out
}

// open decrypts one record into a subscription.
func (p *PushSubscriptions) open(ctx context.Context, r pushRecord) (write.PushSubscription, error) {
	plain, err := p.keys.Decrypt(ctx, write.KeyPush, r.sealed)
	if err != nil {
		return write.PushSubscription{}, fmt.Errorf("push subscription %q: open: %w", r.id, err)
	}
	var sec pushSecrets
	if uerr := json.Unmarshal(plain, &sec); uerr != nil {
		return write.PushSubscription{}, fmt.Errorf("push subscription %q: decode: %w", r.id, data.ErrInvalid)
	}
	return write.PushSubscription{
		ID:         r.id,
		AccountID:  r.accountID,
		Endpoint:   sec.Endpoint,
		P256DH:     sec.P256DH,
		Auth:       sec.Auth,
		CreatedDay: r.createdDay,
		LastOKDay:  r.lastOKDay,
	}, nil
}

// ListForAccount returns the account's subscriptions, decrypted, by id.
func (p *PushSubscriptions) ListForAccount(
	ctx context.Context, acct write.AccountID,
) ([]write.PushSubscription, error) {
	recs := p.recordsFor(acct)
	out := make([]write.PushSubscription, 0, len(recs))
	for _, r := range recs {
		s, err := p.open(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// MarkOK records the day a push last succeeded; ErrNotFound if none.
func (p *PushSubscriptions) MarkOK(_ context.Context, id string, day time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.byID[id]
	if !ok {
		return fmt.Errorf("push subscription %q: %w", id, data.ErrNotFound)
	}
	r.lastOKDay = day
	p.byID[id] = r
	return nil
}

// ListAccounts pages through accounts that have at least one subscription,
// ordered by id, for job-notify.
func (p *PushSubscriptions) ListAccounts(_ context.Context, pg data.Page) (data.Paged[write.AccountID], error) {
	p.mu.Lock()
	seen := make(map[write.AccountID]bool, len(p.byID))
	for _, r := range p.byID {
		seen[r.accountID] = true
	}
	p.mu.Unlock()
	accts := make([]write.AccountID, 0, len(seen))
	for a := range seen {
		accts = append(accts, a)
	}
	slices.Sort(accts)
	out, err := Paginate(accts, pg)
	if err != nil {
		return data.Paged[write.AccountID]{}, fmt.Errorf("push accounts: %w", err)
	}
	return out, nil
}

// NotifyStates is the in-memory write.NotifyStates.
type NotifyStates struct {
	mu     sync.Mutex
	byAcct map[write.AccountID]write.NotifyState
}

// NewNotifyStates returns an empty notify state store.
func NewNotifyStates() *NotifyStates {
	return &NotifyStates{byAcct: make(map[write.AccountID]write.NotifyState)}
}

// Get returns the state; an account with none has empty cursors and no error.
func (n *NotifyStates) Get(_ context.Context, acct write.AccountID) (write.NotifyState, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	s, ok := n.byAcct[acct]
	if !ok {
		return write.NotifyState{AccountID: acct}, nil
	}
	return s, nil
}

// Put replaces the state; ErrInvalid for an empty account id.
func (n *NotifyStates) Put(_ context.Context, s write.NotifyState) error {
	if s.AccountID == "" {
		return fmt.Errorf("notify state: empty account id: %w", data.ErrInvalid)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.byAcct[s.AccountID] = s
	return nil
}

// Delete removes the state; a no-op if none.
func (n *NotifyStates) Delete(_ context.Context, acct write.AccountID) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.byAcct, acct)
	return nil
}
