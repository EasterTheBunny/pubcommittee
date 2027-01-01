package memwrite

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Signals is the in-memory signal ledger. It implements write.Signals and has
// its own lock.
type Signals struct {
	mu    sync.Mutex
	byKey map[string]write.Signal
}

var _ write.Signals = (*Signals)(nil)

// NewSignals returns an empty signal ledger.
func NewSignals() *Signals {
	return &Signals{byKey: map[string]write.Signal{}}
}

// Create stores a signal. A stored active signal with the same key is
// data.ErrConflict; a withdrawn one is replaced by the new signal, active.
func (s *Signals) Create(_ context.Context, sig write.Signal) error {
	if err := sig.Validate(); err != nil {
		return fmt.Errorf("create signal: %w", err)
	}
	k := sig.Key.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.byKey[k]; ok && !old.Withdrawn {
		return fmt.Errorf("create signal %s: %w", k, data.ErrConflict)
	}
	sig.Withdrawn = false
	s.byKey[k] = sig
	return nil
}

// Replace sets the signal of the key to sig, active, whatever is stored.
func (s *Signals) Replace(_ context.Context, sig write.Signal) error {
	if err := sig.Validate(); err != nil {
		return fmt.Errorf("replace signal: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sig.Withdrawn = false
	s.byKey[sig.Key.String()] = sig
	return nil
}

// Apply makes the changes of c under one lock, so no reader sees part of them.
func (s *Signals) Apply(_ context.Context, c write.Change) error {
	for _, sig := range c.Set {
		if err := sig.Validate(); err != nil {
			return fmt.Errorf("apply signals: %w", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sig := range c.Set {
		sig.Withdrawn = false
		s.byKey[sig.Key.String()] = sig
	}
	for _, key := range c.Withdraw {
		if sig, ok := s.byKey[key.String()]; ok {
			sig.Withdrawn = true
			s.byKey[key.String()] = sig
		}
	}
	return nil
}

// ListItems pages through the distinct items with at least one signal,
// withdrawn included, ordered by kind then id.
func (s *Signals) ListItems(_ context.Context, p data.Page) (data.Paged[data.ItemRef], error) {
	s.mu.Lock()
	seen := map[string]data.ItemRef{}
	for _, sig := range s.byKey {
		seen[sig.Item.String()] = sig.Item
	}
	s.mu.Unlock()
	items := make([]data.ItemRef, 0, len(seen))
	for _, k := range slices.Sorted(maps.Keys(seen)) {
		items = append(items, seen[k])
	}
	out, err := Paginate(items, p)
	if err != nil {
		return data.Paged[data.ItemRef]{}, fmt.Errorf("list signal items: %w", err)
	}
	return out, nil
}

// Get returns the signal with the key, withdrawn or not; data.ErrNotFound if none.
func (s *Signals) Get(_ context.Context, key write.SignalKey) (write.Signal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sig, ok := s.byKey[key.String()]
	if !ok {
		return write.Signal{}, fmt.Errorf("get signal %s: %w", key.String(), data.ErrNotFound)
	}
	return sig, nil
}

// Withdraw marks the signal withdrawn. Withdrawing a withdrawn signal is a
// no-op; data.ErrNotFound if none.
func (s *Signals) Withdraw(_ context.Context, key write.SignalKey) error {
	k := key.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	sig, ok := s.byKey[k]
	if !ok {
		return fmt.Errorf("withdraw signal %s: %w", k, data.ErrNotFound)
	}
	sig.Withdrawn = true
	s.byKey[k] = sig
	return nil
}

// Aggregate returns the totals of active signals of the item created on or
// before the day until.
func (s *Signals) Aggregate(_ context.Context, item data.ItemRef, until time.Time) (write.Totals, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t write.Totals
	for _, sig := range s.byKey {
		if sig.Withdrawn || sig.Item != item || sig.CreatedDay.After(until) {
			continue
		}
		switch sig.Value {
		case write.SignalSupport:
			t.Support++
		case write.SignalOppose:
			t.Oppose++
		}
	}
	return t, nil
}

// ListForItem pages through every signal of the item, withdrawn included,
// ordered by key.
func (s *Signals) ListForItem(_ context.Context, item data.ItemRef, p data.Page) (data.Paged[write.Signal], error) {
	s.mu.Lock()
	var items []write.Signal
	for _, k := range slices.Sorted(maps.Keys(s.byKey)) {
		if sig := s.byKey[k]; sig.Item == item {
			items = append(items, sig)
		}
	}
	s.mu.Unlock()
	out, err := Paginate(items, p)
	if err != nil {
		return data.Paged[write.Signal]{}, fmt.Errorf("list signals of %s: %w", item.String(), err)
	}
	return out, nil
}

// RequestReasons is the in-memory store of request reasons. It implements
// write.RequestReasons and has its own lock.
type RequestReasons struct {
	mu    sync.Mutex
	byKey map[string]write.RequestReason
}

var _ write.RequestReasons = (*RequestReasons)(nil)

// NewRequestReasons returns an empty store of request reasons.
func NewRequestReasons() *RequestReasons {
	return &RequestReasons{byKey: map[string]write.RequestReason{}}
}

// Put stores or replaces the reason of a request; data.ErrInvalid for an
// empty key.
func (r *RequestReasons) Put(_ context.Context, rr write.RequestReason) error {
	if rr.Key.IsZero() {
		return fmt.Errorf("request reason: empty key: %w", data.ErrInvalid)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byKey[rr.Key.String()] = rr
	return nil
}

// Delete removes the reason of a request; a no-op if none.
func (r *RequestReasons) Delete(_ context.Context, key write.SignalKey) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.byKey, key.String())
	return nil
}

// ListForBill pages through the reasons of the bill, ordered by key.
func (r *RequestReasons) ListForBill(
	_ context.Context, bill data.BillRef, p data.Page,
) (data.Paged[write.RequestReason], error) {
	r.mu.Lock()
	var items []write.RequestReason
	for _, k := range slices.Sorted(maps.Keys(r.byKey)) {
		if rr := r.byKey[k]; rr.Bill == bill {
			items = append(items, rr)
		}
	}
	r.mu.Unlock()
	out, err := Paginate(items, p)
	if err != nil {
		return data.Paged[write.RequestReason]{}, fmt.Errorf("list request reasons of %s: %w", bill.String(), err)
	}
	return out, nil
}
