package memwrite

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Rekeyer moves the rows of the in-memory stores between key versions. It
// implements write.Rekeyer.
type Rekeyer struct {
	accounts  *Accounts
	signals   *Signals
	reasons   *RequestReasons
	reviewers *Reviewers
	lists     *MySignals
	push      *PushSubscriptions
}

var _ write.Rekeyer = (*Rekeyer)(nil)

// newestFirst checks the moves and orders them by the version they leave, the newest first.
func newestFirst(moves []write.KeyMove) ([]write.KeyMove, error) {
	for _, m := range moves {
		if err := m.Validate(); err != nil {
			return nil, fmt.Errorf("moves: %w", err)
		}
	}
	return slices.SortedStableFunc(slices.Values(moves), func(a, b write.KeyMove) int {
		return cmp.Compare(b.From.Version, a.From.Version)
	}), nil
}

// moveRow moves one row of rows, unless one is already stored under the new
// key: then merge (when set) makes the row to keep. It reports whether it moved.
func moveRow[T any](rows map[string]T, m write.KeyMove, rekey func(T) T, merge func(kept, dropped T) T) bool {
	from, to := m.From.String(), m.To.String()
	old, ok := rows[from]
	if !ok {
		return false
	}
	delete(rows, from)
	if kept, taken := rows[to]; taken {
		if merge != nil {
			rows[to] = merge(kept, old)
		}
		return false
	}
	rows[to] = rekey(old)
	return true
}

// MoveSignals moves signals and the request reasons under the same keys, and
// returns how many signals moved.
func (r *Rekeyer) MoveSignals(_ context.Context, moves []write.KeyMove) (int, error) {
	moves, err := newestFirst(moves)
	if err != nil {
		return 0, fmt.Errorf("move signals: %w", err)
	}
	r.signals.mu.Lock()
	defer r.signals.mu.Unlock()
	r.reasons.mu.Lock()
	defer r.reasons.mu.Unlock()
	moved := 0
	for _, m := range moves {
		if moveRow(r.signals.byKey, m, func(s write.Signal) write.Signal { s.Key = m.To; return s }, nil) {
			moved++
		}
		moveRow(r.reasons.byKey, m, func(rr write.RequestReason) write.RequestReason { rr.Key = m.To; return rr }, nil)
	}
	return moved, nil
}

// MoveReviewers moves reviewers and returns how many moved.
func (r *Rekeyer) MoveReviewers(_ context.Context, moves []write.KeyMove) (int, error) {
	moves, err := newestFirst(moves)
	if err != nil {
		return 0, fmt.Errorf("move reviewers: %w", err)
	}
	r.reviewers.mu.Lock()
	defer r.reviewers.mu.Unlock()
	moved := 0
	for _, m := range moves {
		rekey := func(rv write.Reviewer) write.Reviewer { rv.Key = m.To; return rv }
		merge := func(kept, dropped write.Reviewer) write.Reviewer {
			if dropped.FirstDay.Before(kept.FirstDay) {
				kept.FirstDay = dropped.FirstDay
			}
			return kept
		}
		if moveRow(r.reviewers.byKey, m, rekey, merge) {
			moved++
		}
	}
	return moved, nil
}

// MoveIdentity moves the identity link; a no-op when none is stored under the
// old key or one is already stored under the new key.
func (r *Rekeyer) MoveIdentity(_ context.Context, p write.Provider, m write.KeyMove) error {
	if err := m.Validate(); err != nil {
		return fmt.Errorf("move identity: %w", err)
	}
	s := r.accounts
	s.mu.Lock()
	defer s.mu.Unlock()
	from, to := identityKey(p, m.From), identityKey(p, m.To)
	link, ok := s.identities[from]
	if _, taken := s.identities[to]; !ok || taken {
		return nil
	}
	delete(s.identities, from)
	link.SubjectKey = m.To
	s.identities[to] = link
	return nil
}

// ResealMySignals encrypts again every own list not sealed with version.
func (r *Rekeyer) ResealMySignals(ctx context.Context, version int) (int, error) {
	m := r.lists
	m.mu.Lock()
	defer m.mu.Unlock()
	done := 0
	for acct, s := range m.byAcct {
		if s.Version == version {
			continue
		}
		entries, err := m.load(ctx, acct)
		if err != nil {
			return done, fmt.Errorf("reseal: %w", err)
		}
		if err := m.store(ctx, acct, entries); err != nil {
			return done, fmt.Errorf("reseal: %w", err)
		}
		done++
	}
	return done, nil
}

// ResealPush encrypts again every push subscription not sealed with version.
func (r *Rekeyer) ResealPush(ctx context.Context, version int) (int, error) {
	p := r.push
	p.mu.Lock()
	defer p.mu.Unlock()
	done := 0
	for id, rec := range p.byID {
		if rec.sealed.Version == version {
			continue
		}
		plain, err := p.keys.Decrypt(ctx, write.KeyPush, rec.sealed)
		if err != nil {
			return done, fmt.Errorf("reseal push subscriptions: open: %w", err)
		}
		if rec.sealed, err = p.keys.Encrypt(ctx, write.KeyPush, plain); err != nil {
			return done, fmt.Errorf("reseal push subscriptions: seal: %w", err)
		}
		p.byID[id] = rec
		done++
	}
	return done, nil
}

// StaleItems pages through the distinct items with an active signal not at version.
func (r *Rekeyer) StaleItems(_ context.Context, version int, p data.Page) (data.Paged[data.ItemRef], error) {
	r.signals.mu.Lock()
	seen := map[string]data.ItemRef{}
	for _, s := range r.signals.byKey {
		if s.Key.Version != version && !s.Withdrawn {
			seen[s.Item.String()] = s.Item
		}
	}
	r.signals.mu.Unlock()
	items := make([]data.ItemRef, 0, len(seen))
	for _, k := range slices.Sorted(maps.Keys(seen)) {
		items = append(items, seen[k])
	}
	out, err := Paginate(items, p)
	if err != nil {
		return data.Paged[data.ItemRef]{}, fmt.Errorf("list stale items: %w", err)
	}
	return out, nil
}

// StaleBills pages through the distinct bill ids with a reviewer not at version.
func (r *Rekeyer) StaleBills(_ context.Context, version int, p data.Page) (data.Paged[string], error) {
	r.reviewers.mu.Lock()
	seen := map[string]struct{}{}
	for _, rv := range r.reviewers.byKey {
		if rv.Key.Version != version {
			seen[rv.Bill] = struct{}{}
		}
	}
	r.reviewers.mu.Unlock()
	out, err := Paginate(slices.Sorted(maps.Keys(seen)), p)
	if err != nil {
		return data.Paged[string]{}, fmt.Errorf("list stale bills: %w", err)
	}
	return out, nil
}

// countIf counts the rows of a store that stale reports, under its lock.
func countIf[K comparable, T any](mu *sync.Mutex, rows map[K]T, stale func(T) bool) int {
	mu.Lock()
	defer mu.Unlock()
	n := 0
	for _, r := range rows {
		if stale(r) {
			n++
		}
	}
	return n
}

// Left counts the rows not at the given versions.
func (r *Rekeyer) Left(_ context.Context, v write.StoredVersions) (write.KeysLeft, error) {
	signals := func(withdrawn bool) func(write.Signal) bool {
		return func(s write.Signal) bool { return s.Key.Version != v.HMAC && s.Withdrawn == withdrawn }
	}
	return write.KeysLeft{
		Signals:          countIf(&r.signals.mu, r.signals.byKey, signals(false)),
		WithdrawnSignals: countIf(&r.signals.mu, r.signals.byKey, signals(true)),
		RequestReasons: countIf(&r.reasons.mu, r.reasons.byKey,
			func(rr write.RequestReason) bool { return rr.Key.Version != v.HMAC }),
		Reviewers: countIf(&r.reviewers.mu, r.reviewers.byKey,
			func(rv write.Reviewer) bool { return rv.Key.Version != v.HMAC }),
		MySignals: countIf(&r.lists.mu, r.lists.byAcct,
			func(s write.Sealed) bool { return s.Version != v.MySignals }),
		PushSubscriptions: countIf(&r.push.mu, r.push.byID,
			func(p pushRecord) bool { return p.sealed.Version != v.Push }),
		Identities: countIf(&r.accounts.mu, r.accounts.identities,
			func(id write.Identity) bool { return id.SubjectKey.Version != v.HMAC }),
	}, nil
}
