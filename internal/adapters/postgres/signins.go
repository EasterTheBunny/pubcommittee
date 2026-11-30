package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// SignIns is the PostgreSQL write.SignIns. It stores each sign-in under
// sessionHash of its key, never the raw key.
type SignIns struct {
	db *DB
}

var _ write.SignIns = (*SignIns)(nil)

// NewSignIns returns a SignIns on db.
func NewSignIns(db *DB) *SignIns {
	return &SignIns{db: db}
}

// Create stores a sign-in; data.ErrConflict if the key exists, data.ErrInvalid
// for an empty key, provider, state, nonce, or verifier.
func (s *SignIns) Create(ctx context.Context, in write.SignIn) error {
	if in.Key == "" || in.Provider == "" || in.State == "" || in.Nonce == "" || in.Verifier == "" {
		return fmt.Errorf("create sign-in: %w", data.ErrInvalid)
	}
	_, err := s.db.pool.Exec(ctx,
		`INSERT INTO sign_ins (key_hash, provider, state, nonce, verifier, next, old_session_hash, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		sessionHash(in.Key), string(in.Provider), in.State, in.Nonce, in.Verifier, in.Next, in.OldSessionHash,
		in.ExpiresAt.UTC())
	if err != nil {
		return fmt.Errorf("create sign-in: %w", mapErr(err))
	}
	return nil
}

// Take returns the sign-in and deletes it in one statement, so two instances
// cannot both use it; data.ErrNotFound if none or expired at now (an expired
// record is deleted too).
func (s *SignIns) Take(ctx context.Context, key string, now time.Time) (write.SignIn, error) {
	in := write.SignIn{Key: key}
	var provider string
	err := s.db.pool.QueryRow(ctx,
		`DELETE FROM sign_ins WHERE key_hash = $1
		 RETURNING provider, state, nonce, verifier, next, old_session_hash, expires_at`,
		sessionHash(key)).Scan(&provider, &in.State, &in.Nonce, &in.Verifier, &in.Next, &in.OldSessionHash, &in.ExpiresAt)
	if err != nil {
		return write.SignIn{}, fmt.Errorf("take sign-in: %w", mapErr(err))
	}
	in.Provider = write.Provider(provider)
	in.ExpiresAt = in.ExpiresAt.UTC()
	if !now.Before(in.ExpiresAt) {
		return write.SignIn{}, fmt.Errorf("take sign-in: %w", data.ErrNotFound)
	}
	return in, nil
}

// DeleteExpired removes sign-ins expired at now and returns how many.
func (s *SignIns) DeleteExpired(ctx context.Context, now time.Time) (int, error) {
	tag, err := s.db.pool.Exec(ctx, `DELETE FROM sign_ins WHERE expires_at <= $1`, now.UTC())
	if err != nil {
		return 0, fmt.Errorf("delete expired sign-ins: %w", mapErr(err))
	}
	return int(tag.RowsAffected()), nil
}
