package memwrite

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Sessions is the in-memory write.Sessions. It holds sessions keyed by id
// under its own lock and returns copies.
type Sessions struct {
	mu   sync.Mutex
	byID map[string]write.Session
}

var _ write.Sessions = (*Sessions)(nil)

// NewSessions returns an empty Sessions.
func NewSessions() *Sessions {
	return &Sessions{byID: make(map[string]write.Session)}
}

// Create stores a session; data.ErrConflict if the id exists (even if it has
// expired and is not yet deleted), data.ErrInvalid for an empty id or account
// or an ExpiresAt not after CreatedAt.
func (s *Sessions) Create(_ context.Context, sess write.Session) error {
	if sess.ID == "" || sess.AccountID == "" || !sess.ExpiresAt.After(sess.CreatedAt) {
		return fmt.Errorf("session %q: %w", sess.ID, data.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[sess.ID]; ok {
		return fmt.Errorf("session %q: %w", sess.ID, data.ErrConflict)
	}
	s.byID[sess.ID] = sess
	return nil
}

// Get returns the session if it has not expired at now; data.ErrNotFound if
// none or expired (a session is expired at exactly ExpiresAt).
func (s *Sessions) Get(_ context.Context, id string, now time.Time) (write.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok || !now.Before(sess.ExpiresAt) {
		return write.Session{}, fmt.Errorf("session %q: %w", id, data.ErrNotFound)
	}
	return sess, nil
}

// Delete removes a session; deleting a missing one is a no-op.
func (s *Sessions) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, id)
	return nil
}

// DeleteByHash removes the session whose id has the given write.SessionHash;
// deleting a missing one is a no-op.
func (s *Sessions) DeleteByHash(_ context.Context, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.byID {
		if write.SessionHash(id) == hash {
			delete(s.byID, id)
		}
	}
	return nil
}

// DeleteForAccount removes every session of an account and returns how many.
func (s *Sessions) DeleteForAccount(_ context.Context, acct write.AccountID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteWhere(func(sess write.Session) bool { return sess.AccountID == acct }), nil
}

// DeleteExpired removes sessions expired at now (now is not before ExpiresAt)
// and returns how many.
func (s *Sessions) DeleteExpired(_ context.Context, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteWhere(func(sess write.Session) bool { return !now.Before(sess.ExpiresAt) }), nil
}

// deleteWhere removes the sessions match reports true for and returns how
// many. The caller holds s.mu.
func (s *Sessions) deleteWhere(match func(write.Session) bool) int {
	n := 0
	for id, sess := range s.byID {
		if match(sess) {
			delete(s.byID, id)
			n++
		}
	}
	return n
}
