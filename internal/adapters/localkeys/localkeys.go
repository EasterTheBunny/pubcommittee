// Package localkeys implements write.Keys from one secret, for development,
// tests, and the memory target. It is never imported by a gcp build; the
// deployed Keys adapter is kmsgcp (M2-03). Each named key and version is
// derived from the secret, so one secret yields every key.
package localkeys

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// minSecret is the shortest accepted secret, in bytes.
const minSecret = 32

// Config configures Keys.
type Config struct {
	// Secret is the master secret, at least 32 bytes.
	Secret []byte
	// Version is the current key version; zero means write.InitialKeyVer.
	Version int
}

// Keys is a write.Keys backed by a local secret.
type Keys struct {
	secret  []byte
	current int
}

var _ write.Keys = (*Keys)(nil)

// New validates cfg without any I/O and returns Keys.
func New(cfg Config) (*Keys, error) {
	if len(cfg.Secret) < minSecret {
		return nil, fmt.Errorf("localkeys: secret must be at least %d bytes: %w", minSecret, data.ErrInvalid)
	}
	cur := cfg.Version
	if cur == 0 {
		cur = write.InitialKeyVer
	}
	if cur < 0 {
		return nil, fmt.Errorf("localkeys: version %d: %w", cur, data.ErrInvalid)
	}
	return &Keys{secret: append([]byte(nil), cfg.Secret...), current: cur}, nil
}

// NewFromFile reads the secret from a local file (raw text, trimmed).
func NewFromFile(path string) (*Keys, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("localkeys: read secret: %w", err)
	}
	return New(Config{Secret: []byte(strings.TrimSpace(string(raw)))})
}

// derive returns the 32-byte key of a name at a version (never CurrentKeyVer).
func (k *Keys) derive(name write.KeyName, version int) ([]byte, error) {
	switch name {
	case write.KeySignal, write.KeyReviewer, write.KeyIdentity, write.KeyAuthor, write.KeyRate,
		write.KeyMySignals, write.KeyPush:
	default:
		return nil, fmt.Errorf("localkeys: key %q: %w", name, data.ErrInvalid)
	}
	if version < 1 || version > k.current {
		return nil, fmt.Errorf("localkeys: key %q version %d: %w", name, version, data.ErrInvalid)
	}
	m := hmac.New(sha256.New, k.secret)
	m.Write([]byte(string(name) + "/" + strconv.Itoa(version)))
	return m.Sum(nil), nil
}

// HMAC implements write.Keys.
func (k *Keys) HMAC(ctx context.Context, name write.KeyName, version int, msg []byte) (data.Keyed, error) {
	if err := ctx.Err(); err != nil {
		return data.Keyed{}, fmt.Errorf("localkeys: %w", err)
	}
	if version == write.CurrentKeyVer {
		version = k.current
	}
	key, err := k.derive(name, version)
	if err != nil {
		return data.Keyed{}, err
	}
	m := hmac.New(sha256.New, key)
	m.Write(msg)
	return data.Keyed{Version: version, Hex: hex.EncodeToString(m.Sum(nil))}, nil
}

func (k *Keys) aead(name write.KeyName, version int) (cipher.AEAD, error) {
	key, err := k.derive(name, version)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("localkeys: cipher: %w", err)
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("localkeys: gcm: %w", err)
	}
	return g, nil
}

// Encrypt implements write.Keys with AES-256-GCM and a random nonce.
func (k *Keys) Encrypt(ctx context.Context, name write.KeyName, plaintext []byte) (write.Sealed, error) {
	if err := ctx.Err(); err != nil {
		return write.Sealed{}, fmt.Errorf("localkeys: %w", err)
	}
	g, err := k.aead(name, k.current)
	if err != nil {
		return write.Sealed{}, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return write.Sealed{}, fmt.Errorf("localkeys: nonce: %w", err)
	}
	return write.Sealed{Version: k.current, Data: g.Seal(nonce, nonce, plaintext, []byte(name))}, nil
}

// Decrypt implements write.Keys; any failure is data.ErrInvalid.
func (k *Keys) Decrypt(ctx context.Context, name write.KeyName, s write.Sealed) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("localkeys: %w", err)
	}
	g, err := k.aead(name, s.Version)
	if err != nil {
		return nil, err
	}
	if len(s.Data) < g.NonceSize() {
		return nil, fmt.Errorf("localkeys: short ciphertext: %w", data.ErrInvalid)
	}
	nonce, ct := s.Data[:g.NonceSize()], s.Data[g.NonceSize():]
	out, err := g.Open(nil, nonce, ct, []byte(name))
	if err != nil {
		return nil, fmt.Errorf("localkeys: open: %w", data.ErrInvalid)
	}
	return out, nil
}
