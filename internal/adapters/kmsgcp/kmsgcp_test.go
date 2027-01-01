package kmsgcp_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/kmsgcp"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

const (
	ring = "projects/p/locations/l/keyRings/r"
	// ver is a crypto key version marker in a resource name.
	ver = "/cryptoKeyVersions/"
)

// fakeKMS is an in-process fake of the Cloud KMS calls. Every key has
// versions 1..versions; encryption uses the primary version. The seed makes
// a different "project".
type fakeKMS struct {
	seed     int
	versions int
	primary  int
}

func (f *fakeKMS) material(keyName string, version int) []byte {
	m := hmac.New(sha256.New, []byte("fake-seed-"+strconv.Itoa(f.seed)))
	m.Write([]byte(keyName + "@" + strconv.Itoa(version)))
	return m.Sum(nil)
}

func (f *fakeKMS) MacSign(_ context.Context, name string, msg []byte) ([]byte, error) {
	key, num, found := strings.Cut(name, ver)
	n, err := strconv.Atoi(num)
	if !found || err != nil || n < 1 || n > f.versions {
		return nil, fmt.Errorf("fake: not found: %w", data.ErrInvalid)
	}
	m := hmac.New(sha256.New, f.material(key, n))
	m.Write(msg)
	return m.Sum(nil), nil
}

func (f *fakeKMS) gcm(keyName string, version int) cipher.AEAD {
	b, _ := aes.NewCipher(f.material(keyName, version))
	g, _ := cipher.NewGCM(b)
	return g
}

func (f *fakeKMS) Encrypt(_ context.Context, key string, pt, aad []byte) ([]byte, string, error) {
	g := f.gcm(key, f.primary)
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", fmt.Errorf("fake: nonce: %w", err)
	}
	// Like KMS, the ciphertext names its version: one byte, then nonce and sealed data.
	ct := append([]byte{byte(f.primary & 0xff)}, g.Seal(nonce, nonce, pt, aad)...)
	return ct, key + ver + strconv.Itoa(f.primary), nil
}

func (f *fakeKMS) Decrypt(_ context.Context, key string, ct, aad []byte) ([]byte, error) {
	bad := fmt.Errorf("fake: invalid argument: %w", data.ErrInvalid)
	if len(ct) < 1 || int(ct[0]) < 1 || int(ct[0]) > f.versions {
		return nil, bad
	}
	g := f.gcm(key, int(ct[0]))
	body := ct[1:]
	if len(body) < g.NonceSize() {
		return nil, bad
	}
	out, err := g.Open(nil, body[:g.NonceSize()], body[g.NonceSize():], aad)
	if err != nil {
		return nil, bad
	}
	return out, nil
}

func newKeys(t *testing.T, seed int) write.Keys {
	t.Helper()
	k, err := kmsgcp.New(kmsgcp.Config{KeyRing: ring, API: &fakeKMS{seed: seed, versions: 1, primary: 1}})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeys(t *testing.T) {
	t.Parallel()
	conformance.Keys(t, newKeys)
}

func TestNewValidates(t *testing.T) {
	t.Parallel()
	for name, cfg := range map[string]kmsgcp.Config{
		"no ring":     {API: &fakeKMS{}},
		"bad ring":    {KeyRing: "projects/p", API: &fakeKMS{}},
		"no api":      {KeyRing: ring},
		"neg version": {KeyRing: ring, API: &fakeKMS{}, Version: -1},
	} {
		if _, err := kmsgcp.New(cfg); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestKeyIDs(t *testing.T) {
	t.Parallel()
	if id, ok := kmsgcp.KeyID(write.KeyMySignals); !ok || id != "k-my-signals" {
		t.Fatalf("got %q %v", id, ok)
	}
	if _, ok := kmsgcp.KeyID("nope"); ok {
		t.Fatal("unknown name has an id")
	}
}

func TestWrongKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	k := newKeys(t, 1)
	if _, err := k.HMAC(ctx, write.KeyMySignals, 0, nil); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("hmac on encryption key: %v", err)
	}
	if _, err := k.Encrypt(ctx, write.KeySignal, nil); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("encrypt on mac key: %v", err)
	}
	if _, err := k.Decrypt(ctx, write.KeySignal, write.Sealed{}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("decrypt on mac key: %v", err)
	}
}

// rotated runs the documented rotation steps on the fake: add version 2 and
// move the current version. It returns the keys before and after.
func rotated(t *testing.T) (before, after write.Keys) {
	t.Helper()
	f := &fakeKMS{seed: 1, versions: 1, primary: 1}
	before, err := kmsgcp.New(kmsgcp.Config{KeyRing: ring, API: f})
	if err != nil {
		t.Fatal(err)
	}
	f.versions, f.primary = 2, 2
	after, err = kmsgcp.New(kmsgcp.Config{KeyRing: ring, API: f, Version: 2})
	if err != nil {
		t.Fatal(err)
	}
	return before, after
}

func TestRotationHMAC(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	before, after := rotated(t)
	old, err := before.HMAC(ctx, write.KeySignal, write.CurrentKeyVer, []byte("m"))
	if err != nil {
		t.Fatal(err)
	}
	cur, err := after.HMAC(ctx, write.KeySignal, write.CurrentKeyVer, []byte("m"))
	if err != nil || cur.Version != 2 || cur.Hex == old.Hex {
		t.Fatalf("current after rotation: %+v %v", cur, err)
	}
	if again, err := after.HMAC(ctx, write.KeySignal, 1, []byte("m")); err != nil || again != old {
		t.Fatalf("version 1 after rotation: %+v %v", again, err)
	}
}

func TestRotationEncrypt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &fakeKMS{seed: 1, versions: 1, primary: 1}
	v1, err := kmsgcp.New(kmsgcp.Config{KeyRing: ring, API: f})
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := v1.Encrypt(ctx, write.KeyMySignals, []byte("s"))
	if err != nil {
		t.Fatal(err)
	}
	f.versions, f.primary = 2, 2
	if got, err := v1.Decrypt(ctx, write.KeyMySignals, sealed); err != nil || string(got) != "s" {
		t.Fatalf("old ciphertext after rotation: %q %v", got, err)
	}
	if s2, err := v1.Encrypt(ctx, write.KeyMySignals, []byte("s")); err != nil || s2.Version != 2 {
		t.Fatalf("new ciphertext version: %+v %v", s2, err)
	}
}
