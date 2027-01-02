package kmsgcp_test

import (
	"os"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/kmsgcp"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// Environment variables of the real-KMS tests: two key rings that hold the
// same key ids but different keys. They are resource names, not secrets.
const (
	envRealRingA = "PC_KMS_TEST_RING_A"
	envRealRingB = "PC_KMS_TEST_RING_B"
)

// realRings returns the two key rings. It skips the test when neither is
// named, so these tests only ever run when the operator asks for them, and
// fails when the pair is incomplete or names one ring twice.
func realRings(t *testing.T) (a, b string) {
	t.Helper()
	a, b = os.Getenv(envRealRingA), os.Getenv(envRealRingB)
	if a == "" && b == "" {
		t.Skipf("real-KMS test skipped: set %s and %s to two key rings "+
			"(credentials come from Application Default Credentials)", envRealRingA, envRealRingB)
	}
	if a == "" || b == "" || a == b {
		t.Fatalf("%s and %s must name two different key rings", envRealRingA, envRealRingB)
	}
	return a, b
}

// realKeys opens the adapter on a real key ring. It never sets or reads a
// credential; the client finds the Application Default Credentials itself.
func realKeys(t *testing.T, keyRing string) write.Keys {
	t.Helper()
	api, closeAPI, err := kmsgcp.NewClient(t.Context())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { _ = closeAPI() })
	k, err := kmsgcp.New(kmsgcp.Config{KeyRing: keyRing, API: api})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return k
}

// TestRealKMSKeys runs the Keys suite against Cloud KMS (M2-03 stage C1). The
// suite's two seeds are the two key rings. It signs, encrypts, and decrypts
// fixed test bytes; it stores nothing and changes no key.
func TestRealKMSKeys(t *testing.T) {
	t.Parallel()
	a, b := realRings(t)
	conformance.Keys(t, func(t *testing.T, seed int) write.Keys {
		t.Helper()
		if seed == 1 {
			return realKeys(t, a)
		}
		return realKeys(t, b)
	})
}

// TestRealKMSEveryKey checks that each ring holds every key the adapter maps,
// with the right purpose. The suite alone uses only some of them.
func TestRealKMSEveryKey(t *testing.T) {
	t.Parallel()
	a, b := realRings(t)
	for name, keyRing := range map[string]string{"ring A": a, "ring B": b} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := realKeys(t, keyRing)
			checkRealMACs(t, k)
			checkRealEncryption(t, k)
		})
	}
}

// checkRealMACs signs one message with every HMAC key and expects version 1
// and a different result from each.
func checkRealMACs(t *testing.T, k write.Keys) {
	t.Helper()
	seen := map[string]write.KeyName{}
	for _, name := range []write.KeyName{
		write.KeySignal, write.KeyReviewer, write.KeyIdentity, write.KeyAuthor, write.KeyRate,
	} {
		got, err := k.HMAC(t.Context(), name, write.CurrentKeyVer, []byte("m"))
		if err != nil {
			t.Errorf("hmac %s: %v", name, err)
			continue
		}
		if got.Version != write.InitialKeyVer || got.Hex == "" {
			t.Errorf("hmac %s: version %d, empty %t", name, got.Version, got.Hex == "")
		}
		if other, dup := seen[got.Hex]; dup {
			t.Errorf("hmac %s and %s gave one result", name, other)
		}
		seen[got.Hex] = name
	}
}

// checkRealEncryption seals and opens a value with every encryption key.
func checkRealEncryption(t *testing.T, k write.Keys) {
	t.Helper()
	for _, name := range []write.KeyName{write.KeyMySignals, write.KeyPush} {
		sealed, err := k.Encrypt(t.Context(), name, []byte("secret"))
		if err != nil {
			t.Errorf("encrypt %s: %v", name, err)
			continue
		}
		if got, err := k.Decrypt(t.Context(), name, sealed); err != nil || string(got) != "secret" {
			t.Errorf("decrypt %s: %q %v", name, got, err)
		}
	}
}
