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

// Reviewers is the in-memory record of who took part in a bill. It implements
// write.Reviewers and has its own lock.
type Reviewers struct {
	mu    sync.Mutex
	byKey map[string]write.Reviewer
}

var _ write.Reviewers = (*Reviewers)(nil)

// NewReviewers returns an empty record of reviewers.
func NewReviewers() *Reviewers {
	return &Reviewers{byKey: map[string]write.Reviewer{}}
}

// Record stores the reviewer. A second record with the same key is a no-op:
// the first day stays. data.ErrInvalid for an invalid reviewer.
func (r *Reviewers) Record(_ context.Context, rv write.Reviewer) error {
	if err := rv.Validate(); err != nil {
		return fmt.Errorf("record reviewer: %w", err)
	}
	k := rv.Key.String()
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byKey[k]; ok {
		return nil
	}
	r.byKey[k] = rv
	return nil
}

// Count returns the distinct reviewers of the bill whose first action was on
// or before the day until.
func (r *Reviewers) Count(_ context.Context, bill string, until time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, rv := range r.byKey {
		if rv.Bill == bill && !rv.FirstDay.After(until) {
			n++
		}
	}
	return n, nil
}

// ListBills pages through the distinct bill ids with at least one reviewer,
// ordered by id.
func (r *Reviewers) ListBills(_ context.Context, p data.Page) (data.Paged[string], error) {
	r.mu.Lock()
	seen := map[string]struct{}{}
	for _, rv := range r.byKey {
		seen[rv.Bill] = struct{}{}
	}
	r.mu.Unlock()
	bills := slices.Sorted(maps.Keys(seen))
	out, err := Paginate(bills, p)
	if err != nil {
		return data.Paged[string]{}, fmt.Errorf("list reviewer bills: %w", err)
	}
	return out, nil
}

// ListForBill pages through every reviewer of the bill, ordered by key.
func (r *Reviewers) ListForBill(
	_ context.Context, bill string, p data.Page,
) (data.Paged[write.Reviewer], error) {
	r.mu.Lock()
	var items []write.Reviewer
	for _, k := range slices.Sorted(maps.Keys(r.byKey)) {
		if rv := r.byKey[k]; rv.Bill == bill {
			items = append(items, rv)
		}
	}
	r.mu.Unlock()
	out, err := Paginate(items, p)
	if err != nil {
		return data.Paged[write.Reviewer]{}, fmt.Errorf("list reviewers of %s: %w", bill, err)
	}
	return out, nil
}
