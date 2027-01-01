package memwrite

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// SignIns is the in-memory write.SignIns, keyed by sign-in key under its own lock.
type SignIns struct {
	mu    sync.Mutex
	byKey map[string]write.SignIn
}

var _ write.SignIns = (*SignIns)(nil)

// NewSignIns returns an empty SignIns.
func NewSignIns() *SignIns {
	return &SignIns{byKey: make(map[string]write.SignIn)}
}

// Create stores a sign-in; data.ErrConflict if the key exists, data.ErrInvalid
// for an empty key, provider, state, nonce, or verifier.
func (s *SignIns) Create(_ context.Context, in write.SignIn) error {
	if in.Key == "" || in.Provider == "" || in.State == "" || in.Nonce == "" || in.Verifier == "" {
		return fmt.Errorf("create sign-in: %w", data.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byKey[in.Key]; ok {
		return fmt.Errorf("create sign-in: %w", data.ErrConflict)
	}
	s.byKey[in.Key] = in
	return nil
}

// Take returns the sign-in and deletes it; data.ErrNotFound if none or
// expired at now (an expired record is deleted).
func (s *SignIns) Take(_ context.Context, key string, now time.Time) (write.SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, ok := s.byKey[key]
	if !ok {
		return write.SignIn{}, fmt.Errorf("take sign-in: %w", data.ErrNotFound)
	}
	delete(s.byKey, key)
	if !now.Before(in.ExpiresAt) {
		return write.SignIn{}, fmt.Errorf("take sign-in: %w", data.ErrNotFound)
	}
	return in, nil
}

// DeleteExpired removes sign-ins expired at now and returns how many.
func (s *SignIns) DeleteExpired(_ context.Context, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, in := range s.byKey {
		if !now.Before(in.ExpiresAt) {
			delete(s.byKey, k)
			n++
		}
	}
	return n, nil
}
