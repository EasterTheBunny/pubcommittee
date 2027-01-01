package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// signInTTL is how long a sign-in in the suite lives.
const (
	signInTTL          = 10 * time.Minute
	signInExpiredCount = 2
)

// signInBase is the fixed creation time of every sign-in in the suite.
func signInBase() time.Time {
	return time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
}

func newSignIn(key string, ttl time.Duration) write.SignIn {
	return write.SignIn{
		Key: key, Provider: "google", State: "st-" + key, Nonce: "nc-" + key, Verifier: "vf-" + key,
		Next: "https://web.example/inbox", OldSessionHash: write.SessionHash("old-" + key), ExpiresAt: signInBase().Add(ttl),
	}
}

// SignIns runs the SignIns suite. factory returns a fresh, empty adapter for
// each case.
func SignIns(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	t.Run("create then take returns the record once", func(t *testing.T) {
		t.Parallel()
		signInsTakeOnce(t, factory)
	})
	t.Run("duplicate key is conflict", func(t *testing.T) {
		t.Parallel()
		signInsDuplicate(t, factory)
	})
	t.Run("invalid inputs are invalid", func(t *testing.T) {
		t.Parallel()
		signInsInvalid(t, factory)
	})
	t.Run("empty old session and next are kept empty", func(t *testing.T) {
		t.Parallel()
		signInsEmptyOptional(t, factory)
	})
	t.Run("take at or after expiry is not found and deletes", func(t *testing.T) {
		t.Parallel()
		signInsExpiry(t, factory)
	})
	t.Run("take unknown is not found", func(t *testing.T) {
		t.Parallel()
		signInsMissing(t, factory)
	})
	t.Run("delete expired removes only expired", func(t *testing.T) {
		t.Parallel()
		signInsDeleteExpired(t, factory)
	})
}

func signInsTakeOnce(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	ctx := context.Background()
	s := factory(t)
	want := newSignIn("k1", signInTTL)
	if err := s.Create(ctx, want); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.Take(ctx, "k1", signInBase())
	if err != nil || got != want {
		t.Fatalf("take = %+v, %v; want %+v", got, err, want)
	}
	if _, err := s.Take(ctx, "k1", signInBase()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("second take: %v", err)
	}
}

func signInsDuplicate(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	ctx := context.Background()
	s := factory(t)
	if err := s.Create(ctx, newSignIn("k1", signInTTL)); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, newSignIn("k1", signInTTL)); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
}

func signInsInvalid(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	s := factory(t)
	for name, mut := range map[string]func(*write.SignIn){
		"key":      func(i *write.SignIn) { i.Key = "" },
		"provider": func(i *write.SignIn) { i.Provider = "" },
		"state":    func(i *write.SignIn) { i.State = "" },
		"nonce":    func(i *write.SignIn) { i.Nonce = "" },
		"verifier": func(i *write.SignIn) { i.Verifier = "" },
	} {
		in := newSignIn("k1", signInTTL)
		mut(&in)
		if err := s.Create(context.Background(), in); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("empty %s: %v", name, err)
		}
	}
}

func signInsEmptyOptional(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	ctx := context.Background()
	s := factory(t)
	in := newSignIn("k1", signInTTL)
	in.Next, in.OldSessionHash = "", ""
	if err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Take(ctx, "k1", signInBase()); err != nil || got != in {
		t.Fatalf("take = %+v, %v; want %+v", got, err, in)
	}
}

func signInsExpiry(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	ctx := context.Background()
	s := factory(t)
	for _, k := range []string{"at", "after"} {
		if err := s.Create(ctx, newSignIn(k, signInTTL)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Take(ctx, "at", signInBase().Add(signInTTL)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("at expiry: %v", err)
	}
	if _, err := s.Take(ctx, "after", signInBase().Add(signInTTL+time.Second)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("after expiry: %v", err)
	}
	if _, err := s.Take(ctx, "at", signInBase()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("expired record survived: %v", err)
	}
}

func signInsMissing(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	if _, err := factory(t).Take(context.Background(), "missing", signInBase()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func signInsDeleteExpired(t *testing.T, factory func(t *testing.T) write.SignIns) {
	t.Helper()
	ctx := context.Background()
	s := factory(t)
	for k, ttl := range map[string]time.Duration{
		"a": signInTTL, "b": signInTTL - time.Minute, "live": signInTTL + time.Minute,
	} {
		if err := s.Create(ctx, newSignIn(k, ttl)); err != nil {
			t.Fatal(err)
		}
	}
	now := signInBase().Add(signInTTL)
	if n, err := s.DeleteExpired(ctx, now); err != nil || n != signInExpiredCount {
		t.Fatalf("delete expired: n=%d err=%v, want %d", n, err, signInExpiredCount)
	}
	if _, err := s.Take(ctx, "live", now); err != nil {
		t.Fatalf("live record removed: %v", err)
	}
	if n, err := s.DeleteExpired(ctx, now); err != nil || n != 0 {
		t.Fatalf("second delete expired: n=%d err=%v", n, err)
	}
}
