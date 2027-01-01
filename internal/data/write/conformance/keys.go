// Package conformance holds the suites every adapter of a write or private
// port must pass. It is the counterpart of internal/data/conformance for
// the ports in internal/data/write.
package conformance

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Seeds for the Keys factory.
const (
	seedA = 1
	seedB = 2
	// unknownVersion is a key version no adapter has.
	unknownVersion = 99
)

// KeysFactory returns Keys whose secret depends only on seed: the same seed
// gives the same keys, a different seed different keys.
type KeysFactory = func(t *testing.T, seed int) write.Keys

// Keys runs the Keys suite.
func Keys(t *testing.T, factory KeysFactory) {
	t.Helper()
	t.Run("hmac is deterministic, versioned, and key-specific", func(t *testing.T) {
		t.Parallel()
		keysHMAC(t, factory)
	})
	t.Run("unknown name or version is invalid", func(t *testing.T) {
		t.Parallel()
		keysInvalid(t, factory)
	})
	t.Run("encrypt round trip and failures", func(t *testing.T) {
		t.Parallel()
		keysEncrypt(t, factory)
	})
}

func keysHMAC(t *testing.T, factory KeysFactory) {
	t.Helper()
	ctx := context.Background()
	k := factory(t, seedA)
	a, err := k.HMAC(ctx, write.KeySignal, write.CurrentKeyVer, []byte("m"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := k.HMAC(ctx, write.KeySignal, write.InitialKeyVer, []byte("m"))
	if err != nil {
		t.Fatal(err)
	}
	if a != b || a.Version != write.InitialKeyVer || a.Hex == "" {
		t.Fatalf("current and version 1 differ: %+v %+v", a, b)
	}
	other, _ := k.HMAC(ctx, write.KeyAuthor, write.CurrentKeyVer, []byte("m"))
	if other.Hex == a.Hex {
		t.Fatal("different key names gave one result")
	}
	diff, _ := factory(t, seedB).HMAC(ctx, write.KeySignal, write.CurrentKeyVer, []byte("m"))
	if diff.Hex == a.Hex {
		t.Fatal("different secrets gave one result")
	}
}

func keysInvalid(t *testing.T, factory KeysFactory) {
	t.Helper()
	ctx := context.Background()
	k := factory(t, seedA)
	if _, err := k.HMAC(ctx, "nope", write.CurrentKeyVer, nil); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("unknown name: %v", err)
	}
	if _, err := k.HMAC(ctx, write.KeySignal, unknownVersion, nil); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("unknown version: %v", err)
	}
}

func keysEncrypt(t *testing.T, factory KeysFactory) {
	t.Helper()
	ctx := context.Background()
	k := factory(t, seedA)
	s, err := k.Encrypt(ctx, write.KeyMySignals, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(s.Data, []byte("secret")) {
		t.Fatal("ciphertext holds the plaintext")
	}
	got, err := k.Decrypt(ctx, write.KeyMySignals, s)
	if err != nil || string(got) != "secret" {
		t.Fatalf("round trip: %q %v", got, err)
	}
	if _, err := k.Decrypt(ctx, write.KeyPush, s); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("wrong key name: %v", err)
	}
	if _, err := factory(t, seedB).Decrypt(ctx, write.KeyMySignals, s); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("wrong secret: %v", err)
	}
	s.Data[len(s.Data)-1] ^= 1
	if _, err := k.Decrypt(ctx, write.KeyMySignals, s); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("tampered: %v", err)
	}
}
