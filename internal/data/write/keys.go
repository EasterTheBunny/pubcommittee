// Package write holds the write-side and private ports of M2: accounts,
// identities, sessions, roles, signals, request reasons, push subscriptions,
// notify state, review-item writes, flags, count-snapshot writes, and the
// Keys port. read-api never links this package (test/ci/deps.sh enforces it),
// so "the public read path never touches private data" is a property of the
// build. Types shared with the read side live in package data.
package write

import (
	"context"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// KeyName names a key. Keys never leave the adapter that implements Keys.
type KeyName string

// Key names, one per purpose (architecture § SQL, § Identity).
const (
	KeySignal    KeyName = "signal"     // HMAC: signal_key
	KeyReviewer  KeyName = "reviewer"   // HMAC: reviewer_key (M2-08b)
	KeyIdentity  KeyName = "identity"   // HMAC: provider subject
	KeyAuthor    KeyName = "author"     // HMAC: author_key and flag reporter key
	KeyRate      KeyName = "rate"       // HMAC: rate-limit counters
	KeyMySignals KeyName = "my_signals" // encryption: my_signals
	KeyPush      KeyName = "push"       // encryption: push subscriptions
)

// Key versions. The Keys port takes a version; M2 runs on version 1 (M2-00).
const (
	// CurrentKeyVer asks for the current version of a key.
	CurrentKeyVer = 0
	// InitialKeyVer is the version M2 runs on.
	InitialKeyVer = 1
)

// keyedSeparator goes between the parts of a hashed message.
const keyedSeparator = "\x1f"

// Sealed is encrypted data and the version of the key that sealed it.
type Sealed struct {
	Version int    `json:"version"`
	Data    []byte `json:"data"`
}

// Keys does HMAC and encryption by named key. No adapter or service outside
// the Keys adapter holds raw key material. Every HMAC result carries the key
// version, so a later re-keying job can rewrite old results.
type Keys interface {
	// HMAC returns HMAC(key name at version, msg). Version CurrentKeyVer
	// means the current version. ErrInvalid for an unknown name or version.
	HMAC(ctx context.Context, name KeyName, version int, msg []byte) (data.Keyed, error)
	// Encrypt seals plaintext with the current version of the named key.
	Encrypt(ctx context.Context, name KeyName, plaintext []byte) (Sealed, error)
	// Decrypt opens s; ErrInvalid when the key, version, or data is wrong.
	Decrypt(ctx context.Context, name KeyName, s Sealed) ([]byte, error)
}

// JoinParts joins the parts of a hashed message with an unambiguous
// separator, so ("ab","c") and ("a","bc") hash differently.
func JoinParts(parts ...string) []byte {
	var b []byte
	for i, p := range parts {
		if i > 0 {
			b = append(b, keyedSeparator...)
		}
		b = append(b, p...)
	}
	return b
}

// SignalKey is HMAC(k_signal, account_id ‖ item_id): the only link between a
// person and a signal, and it needs the key.
type SignalKey = data.Keyed

// NewSignalKey computes the signal key of an account and item at the current
// key version.
func NewSignalKey(ctx context.Context, k Keys, a AccountID, item data.ItemRef) (SignalKey, error) {
	return SignalKeyAt(ctx, k, CurrentKeyVer, a, item)
}

// SignalKeyAt computes the signal key at a given key version.
func SignalKeyAt(ctx context.Context, k Keys, version int, a AccountID, item data.ItemRef) (SignalKey, error) {
	if err := item.Validate(); err != nil {
		return data.Keyed{}, fmt.Errorf("signal key: %w", err)
	}
	if a == "" {
		return data.Keyed{}, fmt.Errorf("signal key: empty account id: %w", data.ErrInvalid)
	}
	out, err := k.HMAC(ctx, KeySignal, version, JoinParts(string(a), item.String()))
	if err != nil {
		return data.Keyed{}, fmt.Errorf("signal key: %w", err)
	}
	return out, nil
}

// ReviewerKey is HMAC(k_reviewer, account_id ‖ bill_id): the only link between
// a person and the fact that they took a review action on a bill, and it needs
// the key. It is a different key from the signal key, so no stored value joins
// a reviewer row to a signal row, and one person's keys on two bills share
// nothing.
type ReviewerKey = data.Keyed

// NewReviewerKey computes the reviewer key of an account and bill id (the
// review.BillID form) at the current key version.
func NewReviewerKey(ctx context.Context, k Keys, a AccountID, bill string) (ReviewerKey, error) {
	return ReviewerKeyAt(ctx, k, CurrentKeyVer, a, bill)
}

// ReviewerKeyAt computes the reviewer key at a given key version.
func ReviewerKeyAt(ctx context.Context, k Keys, version int, a AccountID, bill string) (ReviewerKey, error) {
	if a == "" || bill == "" {
		return data.Keyed{}, fmt.Errorf("reviewer key: empty account or bill id: %w", data.ErrInvalid)
	}
	out, err := k.HMAC(ctx, KeyReviewer, version, JoinParts(string(a), bill))
	if err != nil {
		return data.Keyed{}, fmt.Errorf("reviewer key: %w", err)
	}
	return out, nil
}
