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

// Flags is the in-memory write.Flags. It holds flags keyed by id under its
// own lock and returns copies.
type Flags struct {
	mu   sync.Mutex
	byID map[string]write.Flag
}

var _ write.Flags = (*Flags)(nil)

// NewFlags returns an empty Flags.
func NewFlags() *Flags {
	return &Flags{byID: make(map[string]write.Flag)}
}

// Create stores a flag. data.ErrInvalid for a flag that fails Validate;
// data.ErrConflict if the id exists, or if the same reporter already flagged
// the same target (one flag per reporter and target).
func (s *Flags) Create(_ context.Context, f write.Flag) error {
	if err := f.Validate(); err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[f.ID]; ok {
		return fmt.Errorf("flag %q: %w", f.ID, data.ErrConflict)
	}
	reporter := f.ReporterKey.String()
	for _, other := range s.byID {
		if other.ReporterKey.String() == reporter && other.Target == f.Target {
			return fmt.Errorf("flag %q target %q: %w", f.ID, f.Target, data.ErrConflict)
		}
	}
	s.byID[f.ID] = f
	return nil
}

// Get returns a flag; data.ErrNotFound if none.
func (s *Flags) Get(_ context.Context, id string) (write.Flag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.byID[id]
	if !ok {
		return write.Flag{}, fmt.Errorf("flag %q: %w", id, data.ErrNotFound)
	}
	return f, nil
}

// SetState resolves a flag. data.ErrInvalid for a state other than open,
// upheld, or dismissed; data.ErrNotFound if none.
func (s *Flags) SetState(_ context.Context, id string, st write.FlagState) error {
	if !knownFlagState(st) {
		return fmt.Errorf("flag %q state %q: %w", id, st, data.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.byID[id]
	if !ok {
		return fmt.Errorf("flag %q: %w", id, data.ErrNotFound)
	}
	f.State = st
	s.byID[id] = f
	return nil
}

// ListByState pages through the flags in state, oldest day first, then by id.
// The cursor is opaque and owned by Paginate.
func (s *Flags) ListByState(
	_ context.Context, st write.FlagState, p data.Page,
) (data.Paged[write.Flag], error) {
	s.mu.Lock()
	var out []write.Flag
	for _, f := range s.byID {
		if f.State == st {
			out = append(out, f)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(out, compareFlagsByDay)
	page, err := Paginate(out, p)
	if err != nil {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags: %w", err)
	}
	return page, nil
}

// knownFlagState reports whether st is one of the flag states.
func knownFlagState(st write.FlagState) bool {
	switch st {
	case write.FlagOpen, write.FlagUpheld, write.FlagDismissed:
		return true
	default:
		return false
	}
}

// compareFlagsByDay orders flags by Day, then by id.
func compareFlagsByDay(a, b write.Flag) int {
	return cmp.Or(a.Day.Compare(b.Day), cmp.Compare(a.ID, b.ID))
}
