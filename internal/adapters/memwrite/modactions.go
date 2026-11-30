package memwrite

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// defaultModActionLimit is the ListByActor limit used when the caller passes zero or less.
const defaultModActionLimit = 50

// ModActions is the in-memory write.ModActions. It holds moderator actions
// keyed by id under its own lock and returns copies.
type ModActions struct {
	mu   sync.Mutex
	byID map[string]write.ModAction
}

var _ write.ModActions = (*ModActions)(nil)

// NewModActions returns an empty ModActions.
func NewModActions() *ModActions {
	return &ModActions{byID: make(map[string]write.ModAction)}
}

// Record stores an action. data.ErrInvalid for an action that fails Validate;
// data.ErrConflict if the id exists.
func (s *ModActions) Record(_ context.Context, a write.ModAction) error {
	if err := a.Validate(); err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[a.ID]; ok {
		return fmt.Errorf("moderator action %q: %w", a.ID, data.ErrConflict)
	}
	s.byID[a.ID] = a
	return nil
}

// Get returns an action; data.ErrNotFound if none.
func (s *ModActions) Get(_ context.Context, id string) (write.ModAction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.byID[id]
	if !ok {
		return write.ModAction{}, fmt.Errorf("moderator action %q: %w", id, data.ErrNotFound)
	}
	return a, nil
}

// MarkUndone sets UndoneAt on an action. data.ErrNotFound if none;
// data.ErrConflict if it is already undone.
func (s *ModActions) MarkUndone(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.byID[id]
	if !ok {
		return fmt.Errorf("moderator action %q: %w", id, data.ErrNotFound)
	}
	if !a.UndoneAt.IsZero() {
		return fmt.Errorf("moderator action %q already undone: %w", id, data.ErrConflict)
	}
	a.UndoneAt = at
	s.byID[id] = a
	return nil
}

// ListByActor returns the actor's actions, newest first (At, then id, descending),
// at most limit of them; 50 when limit is zero or less. The result is never nil.
func (s *ModActions) ListByActor(_ context.Context, actor data.Keyed, limit int) ([]write.ModAction, error) {
	if limit <= 0 {
		limit = defaultModActionLimit
	}
	key := actor.String()
	s.mu.Lock()
	out := make([]write.ModAction, 0)
	for _, a := range s.byID {
		if a.ActorKey.String() == key {
			out = append(out, a)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(out, compareModActionsNewestFirst)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// compareModActionsNewestFirst orders actions by At descending, then by id descending.
func compareModActionsNewestFirst(a, b write.ModAction) int {
	return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID))
}
