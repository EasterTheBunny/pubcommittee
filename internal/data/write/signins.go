package write

import (
	"context"
	"time"
)

// SignIn is the server-side state of one sign-in in flight (M2-27). The
// browser carries only Key, in the `__session` cookie; everything else stays
// in private storage, so any instance can finish the sign-in and nothing but
// `__session` is ever set.
type SignIn struct {
	// Key is the random value in the browser's cookie. Adapters may store a
	// hash of it instead.
	Key      string
	Provider Provider
	State    string
	Nonce    string
	Verifier string // PKCE verifier
	// Next is where the browser lands after sign-in; empty means the web host.
	Next string
	// OldSessionHash is SessionHash of the id of the session the browser held
	// when the sign-in began, revoked (Sessions.DeleteByHash) when the sign-in
	// completes; empty when there was none. The raw id is never stored here.
	OldSessionHash string
	ExpiresAt      time.Time
}

// SignIns stores sign-ins in flight with a short expiry. Time is passed in so
// expiry is testable.
type SignIns interface {
	// Create stores a sign-in; ErrConflict if the key exists, ErrInvalid for
	// an empty key, provider, state, nonce, or verifier.
	Create(ctx context.Context, s SignIn) error
	// Take returns the sign-in and deletes it, so a record is used once;
	// ErrNotFound if none or expired at now (an expired record is deleted).
	// A sign-in is expired at exactly ExpiresAt.
	Take(ctx context.Context, key string, now time.Time) (SignIn, error)
	// DeleteExpired removes sign-ins expired at now and returns how many.
	DeleteExpired(ctx context.Context, now time.Time) (int, error)
}
