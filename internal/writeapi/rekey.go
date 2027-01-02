package writeapi

import (
	"context"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// After a key rotation, rows stay under the older key version until the
// re-keying job (cmd/job-rekey) moves them. Until then a lookup at the current
// version alone would miss them: a person could signal twice, or sign in to a
// new, empty account. So each helper here first moves the one row the request
// is about, then answers its current key. When the oldest version configured is
// the current one there is nothing to move and no extra call.

// signalKey returns the account's current signal key for the item, after
// moving a signal (and its request reason) stored under an older version to it.
func (s *Server) signalKey(ctx context.Context, acct write.AccountID, item data.ItemRef) (write.SignalKey, error) {
	key, moves, err := write.SignalKeyMoves(ctx, s.ports.Keys, s.cfg.OldestKeyVersion, acct, item)
	if err != nil {
		return data.Keyed{}, fmt.Errorf("moves: %w", err)
	}
	if len(moves) > 0 {
		if _, err := s.ports.Rekeyer.MoveSignals(ctx, moves); err != nil {
			return data.Keyed{}, fmt.Errorf("move signal: %w", err)
		}
	}
	return key, nil
}

// reviewerKey returns the account's current reviewer key for the bill id,
// after moving a record stored under an older version to it.
func (s *Server) reviewerKey(ctx context.Context, acct write.AccountID, bill string) (write.ReviewerKey, error) {
	key, moves, err := write.ReviewerKeyMoves(ctx, s.ports.Keys, s.cfg.OldestKeyVersion, acct, bill)
	if err != nil {
		return data.Keyed{}, fmt.Errorf("moves: %w", err)
	}
	if len(moves) > 0 {
		if _, err := s.ports.Rekeyer.MoveReviewers(ctx, moves); err != nil {
			return data.Keyed{}, fmt.Errorf("move reviewer: %w", err)
		}
	}
	return key, nil
}

// identityMoves returns the current identity key and the moves to it from
// older versions. An older version that cannot be read fails the sign-in: the
// alternative is a second account for the same person.
func (s *Server) identityMoves(
	ctx context.Context, p write.Provider, subject string,
) (data.Keyed, []write.KeyMove, error) {
	key, moves, err := write.KeyMoves(
		ctx, s.ports.Keys, write.KeyIdentity, s.cfg.OldestIdentityKeyVersion, identityMessage(p, subject))
	if err != nil {
		return data.Keyed{}, nil, fmt.Errorf("identity key: %w", err)
	}
	return key, moves, nil
}

// moveIdentity applies the moves of identityMoves, the newest version first.
func (s *Server) moveIdentity(ctx context.Context, p write.Provider, moves []write.KeyMove) error {
	for _, m := range moves {
		if err := s.ports.Rekeyer.MoveIdentity(ctx, p, m); err != nil {
			return fmt.Errorf("move identity: %w", err)
		}
	}
	return nil
}
