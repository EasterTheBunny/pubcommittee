package write

import (
	"context"
	"fmt"
	"strconv"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// AuthorKeyVer is the version of KeyAuthor that new author keys and per-bill
// pseudonyms use, whatever the current version of the other keys. Author keys
// are stored in the public review documents and a pseudonym is what readers
// know a writer by, so KeyAuthor is not rotated with the others: its first
// version must stay enabled.
const AuthorKeyVer = InitialKeyVer

// KeyRange is the key versions stored results may be under: Current is the
// version new HMAC results use, Oldest the lowest version rows may still be at.
type KeyRange struct {
	Oldest  int
	Current int
}

// ParseKeyRange reads the two version settings; an empty one is InitialKeyVer.
// ErrInvalid for a version below 1 or an oldest version above the current one.
func ParseKeyRange(current, oldest string) (KeyRange, error) {
	r := KeyRange{Oldest: InitialKeyVer, Current: InitialKeyVer}
	for _, v := range []struct {
		text string
		into *int
	}{{current, &r.Current}, {oldest, &r.Oldest}} {
		if v.text == "" {
			continue
		}
		n, err := strconv.Atoi(v.text)
		if err != nil || n < InitialKeyVer {
			return KeyRange{}, fmt.Errorf("key version %q: %w", v.text, data.ErrInvalid)
		}
		*v.into = n
	}
	if r.Oldest > r.Current {
		return KeyRange{}, fmt.Errorf("oldest key version %d is above the current version %d: %w",
			r.Oldest, r.Current, data.ErrInvalid)
	}
	return r, nil
}

// KeyMove takes one row from the key it is stored under to the same row's key
// at the current version.
type KeyMove struct {
	From data.Keyed
	To   data.Keyed
}

// Validate reports ErrInvalid for an empty key or a move within one version.
func (m KeyMove) Validate() error {
	if m.From.IsZero() || m.To.IsZero() || m.From.Version == m.To.Version {
		return fmt.Errorf("key move: %w", data.ErrInvalid)
	}
	return nil
}

// KeyMoves computes HMAC(name, msg) at the current version and the moves that
// bring a row stored at an older version, down to oldest, to it: the newest
// older version first. There are none when oldest is the current version.
func KeyMoves(ctx context.Context, k Keys, name KeyName, oldest int, msg []byte) (data.Keyed, []KeyMove, error) {
	cur, err := k.HMAC(ctx, name, CurrentKeyVer, msg)
	if err != nil {
		return data.Keyed{}, nil, fmt.Errorf("current key: %w", err)
	}
	var moves []KeyMove
	for v := cur.Version - 1; v >= max(oldest, InitialKeyVer); v-- {
		old, err := k.HMAC(ctx, name, v, msg)
		if err != nil {
			return data.Keyed{}, nil, fmt.Errorf("key at version %d: %w", v, err)
		}
		moves = append(moves, KeyMove{From: old, To: cur})
	}
	return cur, moves, nil
}

// SignalKeyMoves is KeyMoves for the signal key of an account and item.
func SignalKeyMoves(
	ctx context.Context, k Keys, oldest int, a AccountID, item data.ItemRef,
) (SignalKey, []KeyMove, error) {
	if err := item.Validate(); err != nil {
		return data.Keyed{}, nil, fmt.Errorf("signal key: %w", err)
	}
	if a == "" {
		return data.Keyed{}, nil, fmt.Errorf("signal key: empty account id: %w", data.ErrInvalid)
	}
	key, moves, err := KeyMoves(ctx, k, KeySignal, oldest, JoinParts(string(a), item.String()))
	if err != nil {
		return data.Keyed{}, nil, fmt.Errorf("signal key: %w", err)
	}
	return key, moves, nil
}

// ReviewerKeyMoves is KeyMoves for the reviewer key of an account and bill id.
func ReviewerKeyMoves(
	ctx context.Context, k Keys, oldest int, a AccountID, bill string,
) (ReviewerKey, []KeyMove, error) {
	if a == "" || bill == "" {
		return data.Keyed{}, nil, fmt.Errorf("reviewer key: empty account or bill id: %w", data.ErrInvalid)
	}
	key, moves, err := KeyMoves(ctx, k, KeyReviewer, oldest, JoinParts(string(a), bill))
	if err != nil {
		return data.Keyed{}, nil, fmt.Errorf("reviewer key: %w", err)
	}
	return key, moves, nil
}

// StoredVersions are the versions rows should be at: HMAC for every HMAC
// result, and the version each encryption key seals with now.
type StoredVersions struct {
	HMAC      int
	MySignals int
	Push      int
}

// KeysLeft counts the rows that are not at their StoredVersions.
type KeysLeft struct {
	// Signals are active signals. WithdrawnSignals are not reachable from the
	// person's list, count nowhere, and need no key again.
	Signals           int `json:"signals"`
	WithdrawnSignals  int `json:"withdrawn_signals"`
	RequestReasons    int `json:"request_reasons"`
	Reviewers         int `json:"reviewers"`
	MySignals         int `json:"my_signals"`
	PushSubscriptions int `json:"push_subscriptions"`
	// Identities move only when the person signs in: the subject is not stored.
	Identities int `json:"identities"`
}

// Done reports whether the re-keying job has nothing left to move. Withdrawn
// signals and identities are not its work.
func (l KeysLeft) Done() bool {
	return l.Signals+l.RequestReasons+l.Reviewers+l.MySignals+l.PushSubscriptions == 0
}

// Rekeyer moves stored rows from older key versions to the current one. No
// method takes an account id, or says whose a row is. Every move can be
// repeated: a row already moved is left alone.
type Rekeyer interface {
	// MoveSignals moves signals and the request reasons under the same keys,
	// in one atomic step, and returns how many signals moved. When a row is
	// already stored under To, that row stays and the one under From goes, so
	// no person counts twice. ErrInvalid for an invalid move.
	MoveSignals(ctx context.Context, moves []KeyMove) (int, error)
	// MoveReviewers does the same for reviewers; of two rows of one person the
	// earlier first day is kept.
	MoveReviewers(ctx context.Context, moves []KeyMove) (int, error)
	// MoveIdentity moves the identity link; a no-op when none is stored under
	// From, or when one is already stored under To.
	MoveIdentity(ctx context.Context, p Provider, m KeyMove) error
	// ResealMySignals encrypts again every own list not sealed with the given
	// version of KeyMySignals, and returns how many.
	ResealMySignals(ctx context.Context, version int) (int, error)
	// ResealPush does the same for push subscriptions and KeyPush.
	ResealPush(ctx context.Context, version int) (int, error)
	// StaleItems pages through the distinct items with an active signal that
	// is not at version, ordered by kind then id.
	StaleItems(ctx context.Context, version int, p data.Page) (data.Paged[data.ItemRef], error)
	// StaleBills pages through the distinct bill ids with a reviewer that is
	// not at version, ordered by id.
	StaleBills(ctx context.Context, version int, p data.Page) (data.Paged[string], error)
	// Left counts the rows not at the given versions.
	Left(ctx context.Context, v StoredVersions) (KeysLeft, error)
}
