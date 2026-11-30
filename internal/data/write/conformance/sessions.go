package conformance

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed times and sizes for the Sessions suite.
const (
	sessionTTL      = time.Hour
	sessionShortTTL = 30 * time.Minute
	sessionLongTTL  = 2 * time.Hour
	sessionsForA    = 3
	sessionsForB    = 1
	sessionExpired  = 2
	sessionCSRF     = "csrf-token"
	sessionAcctA    = write.AccountID("acct-a")
	sessionAcctB    = write.AccountID("acct-b")
)

// sessionBase is the fixed creation time of every session in the suite.
func sessionBase() time.Time {
	return time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)
}

// Sessions runs the Sessions suite. factory returns a fresh, empty adapter
// for each case.
func Sessions(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	t.Run("create then get", func(t *testing.T) {
		t.Parallel()
		sessionsCreateGet(t, factory)
	})
	t.Run("duplicate id is conflict, even when expired", func(t *testing.T) {
		t.Parallel()
		sessionsDuplicate(t, factory)
	})
	t.Run("invalid inputs are invalid", func(t *testing.T) {
		t.Parallel()
		sessionsInvalid(t, factory)
	})
	t.Run("get before expiry ok, at and after expiry not found", func(t *testing.T) {
		t.Parallel()
		sessionsExpiry(t, factory)
	})
	t.Run("delete, and delete by hash, then get is not found", func(t *testing.T) {
		t.Parallel()
		sessionsDelete(t, factory)
	})
	t.Run("delete missing is no-op", func(t *testing.T) {
		t.Parallel()
		sessionsDeleteMissing(t, factory)
	})
	t.Run("delete for account removes only that account", func(t *testing.T) {
		t.Parallel()
		sessionsDeleteForAccount(t, factory)
	})
	t.Run("delete expired removes only expired", func(t *testing.T) {
		t.Parallel()
		sessionsDeleteExpired(t, factory)
	})
}

// newSession returns a session created at sessionBase() and expiring after ttl.
func newSession(id string, acct write.AccountID, ttl time.Duration) write.Session {
	return write.Session{
		ID:        id,
		AccountID: acct,
		CSRFToken: sessionCSRF,
		CreatedAt: sessionBase(),
		ExpiresAt: sessionBase().Add(ttl),
	}
}

// mustCreate stores s and fails the test on error.
func mustCreate(t *testing.T, ss write.Sessions, s write.Session) {
	t.Helper()
	if err := ss.Create(context.Background(), s); err != nil {
		t.Fatalf("create %q: %v", s.ID, err)
	}
}

func sessionsCreateGet(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	want := newSession("s1", sessionAcctA, sessionTTL)
	mustCreate(t, ss, want)
	got, err := ss.Get(ctx, want.ID, sessionBase())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != want {
		t.Fatalf("get = %+v, want %+v", got, want)
	}
}

func sessionsDuplicate(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	mustCreate(t, ss, newSession("s1", sessionAcctA, sessionTTL))
	if err := ss.Create(ctx, newSession("s1", sessionAcctB, sessionTTL)); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("duplicate live id: %v", err)
	}
	expired := newSession("s2", sessionAcctA, sessionShortTTL)
	mustCreate(t, ss, expired)
	if _, err := ss.Get(ctx, expired.ID, expired.ExpiresAt.Add(time.Second)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("expired get: %v", err)
	}
	if err := ss.Create(ctx, newSession("s2", sessionAcctA, sessionTTL)); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("duplicate expired id: %v", err)
	}
}

func sessionsInvalid(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	noID := newSession("", sessionAcctA, sessionTTL)
	noAcct := newSession("s1", "", sessionTTL)
	zeroTTL := newSession("s2", sessionAcctA, 0)
	negTTL := newSession("s3", sessionAcctA, -sessionShortTTL)
	for name, s := range map[string]write.Session{
		"empty id":               noID,
		"empty account":          noAcct,
		"expiry equals creation": zeroTTL,
		"expiry before creation": negTTL,
	} {
		if err := ss.Create(ctx, s); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func sessionsExpiry(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	s := newSession("s1", sessionAcctA, sessionTTL)
	mustCreate(t, ss, s)
	before := s.ExpiresAt.Add(-time.Second)
	if _, err := ss.Get(ctx, s.ID, before); err != nil {
		t.Fatalf("before expiry: %v", err)
	}
	if _, err := ss.Get(ctx, s.ID, s.ExpiresAt); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("at expiry: %v", err)
	}
	if _, err := ss.Get(ctx, s.ID, s.ExpiresAt.Add(time.Second)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("after expiry: %v", err)
	}
}

func sessionsDelete(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	s := newSession("s1", sessionAcctA, sessionTTL)
	mustCreate(t, ss, s)
	if err := ss.Delete(ctx, s.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := ss.Get(ctx, s.ID, sessionBase()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	sessionsDeleteByHash(t, factory)
}

func sessionsDeleteMissing(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	if err := factory(t).Delete(context.Background(), "missing"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
}

func sessionsDeleteForAccount(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	for i := range sessionsForA {
		mustCreate(t, ss, newSession(sessionID("a", i), sessionAcctA, sessionTTL))
	}
	for i := range sessionsForB {
		mustCreate(t, ss, newSession(sessionID("b", i), sessionAcctB, sessionTTL))
	}
	n, err := ss.DeleteForAccount(ctx, sessionAcctA)
	if err != nil || n != sessionsForA {
		t.Fatalf("delete for account: n=%d err=%v, want %d", n, err, sessionsForA)
	}
	if _, err := ss.Get(ctx, sessionID("a", 0), sessionBase()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("account a session survived: %v", err)
	}
	if _, err := ss.Get(ctx, sessionID("b", 0), sessionBase()); err != nil {
		t.Fatalf("account b session removed: %v", err)
	}
}

func sessionsDeleteExpired(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	mustCreate(t, ss, newSession("exp-1", sessionAcctA, sessionTTL))
	mustCreate(t, ss, newSession("exp-2", sessionAcctB, sessionShortTTL))
	mustCreate(t, ss, newSession("live", sessionAcctA, sessionLongTTL))
	now := sessionBase().Add(sessionTTL)
	n, err := ss.DeleteExpired(ctx, now)
	if err != nil || n != sessionExpired {
		t.Fatalf("delete expired: n=%d err=%v, want %d", n, err, sessionExpired)
	}
	if _, err := ss.Get(ctx, "live", now); err != nil {
		t.Fatalf("live session removed: %v", err)
	}
	if n, err := ss.DeleteExpired(ctx, now); err != nil || n != 0 {
		t.Fatalf("second delete expired: n=%d err=%v, want 0", n, err)
	}
}

// sessionID returns a fixed id for the i-th session of a kind ("a" or "b").
func sessionID(kind string, i int) string {
	return kind + "-session-" + strconv.Itoa(i)
}

func sessionsDeleteByHash(t *testing.T, factory func(t *testing.T) write.Sessions) {
	t.Helper()
	ctx := context.Background()
	ss := factory(t)
	mustCreate(t, ss, newSession("s1", sessionAcctA, sessionTTL))
	mustCreate(t, ss, newSession("s2", sessionAcctA, sessionTTL))
	if err := ss.DeleteByHash(ctx, write.SessionHash("s1")); err != nil {
		t.Fatalf("delete by hash: %v", err)
	}
	if _, err := ss.Get(ctx, "s1", sessionBase()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("get after delete by hash: %v", err)
	}
	if _, err := ss.Get(ctx, "s2", sessionBase()); err != nil {
		t.Fatalf("other session removed: %v", err)
	}
	if err := ss.DeleteByHash(ctx, write.SessionHash("missing")); err != nil {
		t.Fatalf("delete missing by hash: %v", err)
	}
}
