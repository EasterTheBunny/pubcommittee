package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Sessions is the PostgreSQL write.Sessions. It stores each session under
// sessionHash of its id, never the raw id.
type Sessions struct {
	db *DB
}

var _ write.Sessions = (*Sessions)(nil)

// NewSessions returns a Sessions on db.
func NewSessions(db *DB) *Sessions {
	return &Sessions{db: db}
}

// sessionHash returns the hex SHA-256 of a session id, the value the id_hash
// column stores. A copy of the table then holds no usable cookie value.
func sessionHash(id string) string {
	return write.SessionHash(id)
}

// Create stores a session; data.ErrConflict if the id exists, data.ErrInvalid
// for an empty id or account or an ExpiresAt not after CreatedAt.
func (s *Sessions) Create(ctx context.Context, sess write.Session) error {
	if sess.ID == "" || sess.AccountID == "" || !sess.ExpiresAt.After(sess.CreatedAt) {
		return fmt.Errorf("create session: %w", data.ErrInvalid)
	}
	_, err := s.db.pool.Exec(ctx,
		`INSERT INTO sessions (id_hash, account_id, csrf_token, created_at, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		sessionHash(sess.ID), string(sess.AccountID), sess.CSRFToken, sess.CreatedAt.UTC(), sess.ExpiresAt.UTC())
	if err != nil {
		return fmt.Errorf("create session: %w", mapErr(err))
	}
	return nil
}

// Get returns the session if it has not expired at now; data.ErrNotFound if
// none or expired. The returned ID is the id passed in.
func (s *Sessions) Get(ctx context.Context, id string, now time.Time) (write.Session, error) {
	sess := write.Session{ID: id}
	var acct string
	err := s.db.pool.QueryRow(ctx,
		`SELECT account_id, csrf_token, created_at, expires_at
		 FROM sessions WHERE id_hash = $1 AND expires_at > $2`,
		sessionHash(id), now.UTC()).Scan(&acct, &sess.CSRFToken, &sess.CreatedAt, &sess.ExpiresAt)
	if err != nil {
		return write.Session{}, fmt.Errorf("get session: %w", mapErr(err))
	}
	sess.AccountID = write.AccountID(acct)
	sess.CreatedAt = sess.CreatedAt.UTC()
	sess.ExpiresAt = sess.ExpiresAt.UTC()
	return sess, nil
}

// Delete removes a session; deleting a missing one is a no-op.
func (s *Sessions) Delete(ctx context.Context, id string) error {
	_, err := s.db.pool.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, sessionHash(id))
	if err != nil {
		return fmt.Errorf("delete session: %w", mapErr(err))
	}
	return nil
}

// DeleteByHash removes the session whose id has the given write.SessionHash;
// deleting a missing one is a no-op.
func (s *Sessions) DeleteByHash(ctx context.Context, hash string) error {
	_, err := s.db.pool.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, hash)
	if err != nil {
		return fmt.Errorf("delete session by hash: %w", mapErr(err))
	}
	return nil
}

// DeleteForAccount removes every session of an account and returns how many.
func (s *Sessions) DeleteForAccount(ctx context.Context, acct write.AccountID) (int, error) {
	tag, err := s.db.pool.Exec(ctx, `DELETE FROM sessions WHERE account_id = $1`, string(acct))
	if err != nil {
		return 0, fmt.Errorf("delete sessions for account: %w", mapErr(err))
	}
	return int(tag.RowsAffected()), nil
}

// DeleteExpired removes sessions expired at now (now is not before ExpiresAt)
// and returns how many.
func (s *Sessions) DeleteExpired(ctx context.Context, now time.Time) (int, error) {
	tag, err := s.db.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= $1`, now.UTC())
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", mapErr(err))
	}
	return int(tag.RowsAffected()), nil
}
