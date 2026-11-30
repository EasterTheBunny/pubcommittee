package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	saltLen    = 16
	recordSize = 4096
	// finalDelimiter ends the plaintext of the last (here the only) record.
	finalDelimiter = 0x02
	authLen        = 16
	cekLen         = 16
	nonceLen       = 12
	keyIDLen       = 65 // an uncompressed P-256 point
)

var (
	errBadSize = errors.New("webpush: salt or auth secret has the wrong size")
	errTooLong = errors.New("webpush: payload does not fit one record")
)

// encrypt encrypts plaintext for one subscription with the aes128gcm content
// coding of RFC 8188, keyed as RFC 8291 describes. uaPublic is the browser's
// p256dh key (65 bytes), authSecret its auth secret (16 bytes). The result is
// the request body: salt, record size, the server's public key, and one
// record. salt and eph are random in use; tests pass fixed values.
func encrypt(plaintext, uaPublic, authSecret, salt []byte, eph *ecdh.PrivateKey) ([]byte, error) {
	if len(salt) != saltLen || len(authSecret) != authLen {
		return nil, errBadSize
	}
	uaKey, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, fmt.Errorf("webpush: subscription key: %w", err)
	}
	secret, err := eph.ECDH(uaKey)
	if err != nil {
		return nil, fmt.Errorf("webpush: key agreement: %w", err)
	}
	asPublic := eph.PublicKey().Bytes()
	cek, nonce, err := contentKeys(secret, authSecret, salt, uaPublic, asPublic)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, fmt.Errorf("webpush: cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("webpush: gcm: %w", err)
	}
	if len(plaintext)+1 > recordSize-gcm.Overhead() {
		return nil, errTooLong
	}
	record := gcm.Seal(nil, nonce, append(append([]byte(nil), plaintext...), finalDelimiter), nil)

	body := make([]byte, 0, saltLen+4+1+len(asPublic)+len(record))
	body = append(body, salt...)
	body = binary.BigEndian.AppendUint32(body, recordSize)
	body = append(body, keyIDLen)
	body = append(body, asPublic...)
	return append(body, record...), nil
}

// contentKeys derives the content encryption key and nonce (RFC 8291 § 3.4).
func contentKeys(ecdhSecret, authSecret, salt, uaPublic, asPublic []byte) (cek, nonce []byte, err error) {
	prkKey, err := hkdf.Extract(sha256.New, ecdhSecret, authSecret)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: hkdf: %w", err)
	}
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPublic...), asPublic...)
	ikm, err := hkdf.Expand(sha256.New, prkKey, string(keyInfo), sha256.Size)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: hkdf: %w", err)
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, nil, fmt.Errorf("webpush: hkdf: %w", err)
	}
	if cek, err = hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", cekLen); err != nil {
		return nil, nil, fmt.Errorf("webpush: hkdf: %w", err)
	}
	if nonce, err = hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", nonceLen); err != nil {
		return nil, nil, fmt.Errorf("webpush: hkdf: %w", err)
	}
	return cek, nonce, nil
}

// encryptRandom is encrypt with a fresh salt and a fresh server key pair.
func encryptRandom(plaintext, uaPublic, authSecret []byte) ([]byte, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("webpush: random: %w", err)
	}
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("webpush: key: %w", err)
	}
	return encrypt(plaintext, uaPublic, authSecret, salt, eph)
}
