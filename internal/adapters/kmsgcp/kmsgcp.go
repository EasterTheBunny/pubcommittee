// Package kmsgcp implements write.Keys with Cloud KMS. HMAC keys are KMS MAC
// keys (HMAC_SHA256) and the encrypted keys (my_signals, push) are symmetric
// encryption keys, so no key material ever reaches this process, an image, an
// environment variable, or a log. The package is linked by write-api and the
// notify job only; read-api never links it (test/ci/deps.sh).
package kmsgcp

import (
	"context"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// API is the part of the Cloud KMS API this adapter calls, in plain types.
// The real implementation is NewClient; tests use an in-process fake.
type API interface {
	// MacSign returns the MAC of msg under a crypto key version name
	// (projects/.../cryptoKeys/<id>/cryptoKeyVersions/<n>).
	MacSign(ctx context.Context, versionName string, msg []byte) ([]byte, error)
	// Encrypt seals plaintext under a crypto key's primary version and returns
	// the ciphertext and the name of the version used.
	Encrypt(ctx context.Context, keyName string, plaintext, aad []byte) (ciphertext []byte, versionName string, err error)
	// Decrypt opens ciphertext; KMS picks the version from the ciphertext.
	Decrypt(ctx context.Context, keyName string, ciphertext, aad []byte) ([]byte, error)
}

// Config configures Keys.
type Config struct {
	// KeyRing is the key ring resource name:
	// projects/<project>/locations/<location>/keyRings/<ring>.
	KeyRing string
	// Version is the current HMAC key version (the cryptoKeyVersion number
	// shared by every HMAC key); zero means write.InitialKeyVer.
	Version int
	// API makes the KMS calls.
	API API
}

// Keys is a write.Keys backed by Cloud KMS.
type Keys struct {
	ring    string
	current int
	api     API
}

var _ write.Keys = (*Keys)(nil)

var ringPattern = regexp.MustCompile(`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+$`)

// KeyID returns the crypto key id of a key name inside the key ring, or
// false for an unknown name. M2-16 creates keys with these ids.
func KeyID(name write.KeyName) (string, bool) {
	switch name {
	case write.KeySignal, write.KeyReviewer, write.KeyIdentity, write.KeyAuthor, write.KeyRate,
		write.KeyMySignals, write.KeyPush:
		return "k-" + strings.ReplaceAll(string(name), "_", "-"), true
	}
	return "", false
}

// isMAC reports whether a key name is an HMAC key (the others encrypt).
func isMAC(name write.KeyName) bool {
	return name != write.KeyMySignals && name != write.KeyPush
}

// New validates cfg without any I/O and returns Keys.
func New(cfg Config) (*Keys, error) {
	if !ringPattern.MatchString(cfg.KeyRing) {
		return nil, fmt.Errorf("kmsgcp: key ring must be projects/<p>/locations/<l>/keyRings/<r>: %w", data.ErrInvalid)
	}
	if cfg.API == nil {
		return nil, fmt.Errorf("kmsgcp: API is required: %w", data.ErrInvalid)
	}
	cur := cfg.Version
	if cur == 0 {
		cur = write.InitialKeyVer
	}
	if cur < 0 {
		return nil, fmt.Errorf("kmsgcp: version %d: %w", cur, data.ErrInvalid)
	}
	return &Keys{ring: cfg.KeyRing, current: cur, api: cfg.API}, nil
}

func (k *Keys) keyName(name write.KeyName) (string, error) {
	id, ok := KeyID(name)
	if !ok {
		return "", fmt.Errorf("kmsgcp: key %q: %w", name, data.ErrInvalid)
	}
	return k.ring + "/cryptoKeys/" + id, nil
}

// HMAC implements write.Keys with a KMS MacSign call.
func (k *Keys) HMAC(ctx context.Context, name write.KeyName, version int, msg []byte) (data.Keyed, error) {
	if err := ctx.Err(); err != nil {
		return data.Keyed{}, fmt.Errorf("kmsgcp: %w", err)
	}
	if !isMAC(name) {
		return data.Keyed{}, fmt.Errorf("kmsgcp: key %q is not an HMAC key: %w", name, data.ErrInvalid)
	}
	key, err := k.keyName(name)
	if err != nil {
		return data.Keyed{}, err
	}
	if version == write.CurrentKeyVer {
		version = k.current
	}
	if version < 1 {
		return data.Keyed{}, fmt.Errorf("kmsgcp: key %q version %d: %w", name, version, data.ErrInvalid)
	}
	mac, err := k.api.MacSign(ctx, key+"/cryptoKeyVersions/"+strconv.Itoa(version), msg)
	if err != nil {
		return data.Keyed{}, fmt.Errorf("kmsgcp: mac sign %q: %w", name, err)
	}
	return data.Keyed{Version: version, Hex: hex.EncodeToString(mac)}, nil
}

// Encrypt implements write.Keys; the key name is the additional
// authenticated data, so a ciphertext opens only under the name that sealed it.
func (k *Keys) Encrypt(ctx context.Context, name write.KeyName, plaintext []byte) (write.Sealed, error) {
	if err := ctx.Err(); err != nil {
		return write.Sealed{}, fmt.Errorf("kmsgcp: %w", err)
	}
	if isMAC(name) {
		return write.Sealed{}, fmt.Errorf("kmsgcp: key %q does not encrypt: %w", name, data.ErrInvalid)
	}
	key, err := k.keyName(name)
	if err != nil {
		return write.Sealed{}, err
	}
	ct, used, err := k.api.Encrypt(ctx, key, plaintext, []byte(name))
	if err != nil {
		return write.Sealed{}, fmt.Errorf("kmsgcp: encrypt %q: %w", name, err)
	}
	ver, ok := versionOf(used)
	if !ok {
		return write.Sealed{}, fmt.Errorf("kmsgcp: encrypt %q: unreadable key version: %w", name, data.ErrUnavailable)
	}
	return write.Sealed{Version: ver, Data: ct}, nil
}

// Decrypt implements write.Keys; a wrong key, ciphertext, or name is data.ErrInvalid.
func (k *Keys) Decrypt(ctx context.Context, name write.KeyName, s write.Sealed) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("kmsgcp: %w", err)
	}
	if isMAC(name) {
		return nil, fmt.Errorf("kmsgcp: key %q does not encrypt: %w", name, data.ErrInvalid)
	}
	key, err := k.keyName(name)
	if err != nil {
		return nil, err
	}
	out, err := k.api.Decrypt(ctx, key, s.Data, []byte(name))
	if err != nil {
		return nil, fmt.Errorf("kmsgcp: decrypt %q: %w", name, err)
	}
	return out, nil
}

// versionOf reads the version number from a crypto key version name.
func versionOf(versionName string) (int, bool) {
	_, num, found := strings.Cut(versionName, "/cryptoKeyVersions/")
	ver, err := strconv.Atoi(num)
	return ver, found && err == nil && ver >= 1
}
