package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

func b64() *base64.Encoding { return base64.RawURLEncoding }

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64().DecodeString(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return b
}

// TestRFC8291Keys checks the key schedule against the values of RFC 8291
// appendix A.
func TestRFC8291Keys(t *testing.T) {
	t.Parallel()
	uaPublic := mustB64(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	auth := mustB64(t, "BTBZMqHH6r4Tts7J_aSIgg")
	salt := mustB64(t, "DGv6ra1nlYgDCS1FRnbzlw")
	asPriv, err := ecdh.P256().NewPrivateKey(mustB64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	uaKey, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := asPriv.ECDH(uaKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := b64().EncodeToString(secret), "kyrL1jIIOHEzg3sM2ZWRHDRB62YACZhhSlknJ672kSs"; got != want {
		t.Fatalf("ecdh secret %s, want %s", got, want)
	}
	cek, nonce, err := contentKeys(secret, auth, salt, uaPublic, asPriv.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := b64().EncodeToString(cek), "oIhVW04MRdy2XN9CiKLxTg"; got != want {
		t.Errorf("cek %s, want %s", got, want)
	}
	if got, want := b64().EncodeToString(nonce), "4h_95klXJ5E_qnoN"; got != want {
		t.Errorf("nonce %s, want %s", got, want)
	}
}

// decrypt is the receiver's side of RFC 8291.
func decrypt(t *testing.T, body []byte, uaPriv *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	salt := body[:saltLen]
	if rs := binary.BigEndian.Uint32(body[saltLen : saltLen+4]); rs != recordSize {
		t.Fatalf("record size %d", rs)
	}
	idLen := int(body[saltLen+4])
	asPublic := body[saltLen+5 : saltLen+5+idLen]
	record := body[saltLen+5+idLen:]
	asKey, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := uaPriv.ECDH(asKey)
	if err != nil {
		t.Fatal(err)
	}
	cek, nonce, err := contentKeys(secret, auth, salt, uaPriv.PublicKey().Bytes(), asPublic)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, nonce, record, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if plain[len(plain)-1] != finalDelimiter {
		t.Fatalf("last byte %x", plain[len(plain)-1])
	}
	return plain[:len(plain)-1]
}

type device struct {
	priv *ecdh.PrivateKey
	auth []byte
	sub  write.PushSubscription
}

func newDevice(t *testing.T, endpoint string) device {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := bytes.Repeat([]byte{7}, authLen)
	return device{priv: priv, auth: auth, sub: write.PushSubscription{
		ID: "sub1", Endpoint: endpoint, P256DH: b64().EncodeToString(priv.PublicKey().Bytes()), Auth: b64().EncodeToString(auth),
	}}
}

func newNotifier(t *testing.T) (*Notifier, string) {
	t.Helper()
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	n, err := New(Config{PrivateKey: priv, Subject: "mailto:ops@example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	n.check = func(string) error { return nil }
	n.client = http.DefaultClient
	return n, pub
}

// TestPayloadIsContentFreeAndSigned sends to a local server and checks that
// the decrypted body is exactly {"kind":"updates"} and the VAPID signature
// verifies against the public key.
func TestPayloadIsContentFreeAndSigned(t *testing.T) {
	t.Parallel()
	n, pub := newNotifier(t)
	var body []byte
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		hdr = r.Header.Clone()
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	d := newDevice(t, srv.URL+"/push/abc")
	if err := n.Send(t.Context(), d.sub); err != nil {
		t.Fatal(err)
	}
	if got := string(decrypt(t, body, d.priv, d.auth)); got != `{"kind":"updates"}` {
		t.Fatalf("payload %q", got)
	}
	if hdr.Get("Content-Encoding") != "aes128gcm" || hdr.Get("TTL") == "" {
		t.Errorf("headers %v", hdr)
	}
	verifyVAPID(t, hdr.Get("Authorization"), pub, srv.URL)
}

func verifyVAPID(t *testing.T, header, pub, origin string) {
	t.Helper()
	rest, ok := strings.CutPrefix(header, "vapid t=")
	if !ok {
		t.Fatalf("authorization %q", header)
	}
	jwt, k, ok := strings.Cut(rest, ", k=")
	parts := strings.Split(jwt, ".")
	if !ok || k != pub || len(parts) != 3 {
		t.Fatalf("authorization %q", header)
	}
	claims, err := b64().DecodeString(parts[1])
	if err != nil || !strings.Contains(string(claims), `"aud":"`+origin+`"`) {
		t.Fatalf("claims %s (%v)", claims, err)
	}
	if !signatureVerifies(t, parts, pub) {
		t.Fatal("VAPID signature does not verify")
	}
}

// signatureVerifies checks the ES256 signature of "<header>.<claims>" against the public key.
func signatureVerifies(t *testing.T, parts []string, pub string) bool {
	t.Helper()
	sig := mustB64(t, parts[2])
	pk, err := ecdh.P256().NewPublicKey(mustB64(t, pub))
	if err != nil {
		t.Fatal(err)
	}
	ek, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pk.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return len(sig) == 64 && ecdsa.Verify(ek, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

func TestGoneAndTransientAnswers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status int
		gone   bool
	}{{http.StatusGone, true}, {http.StatusNotFound, true}, {http.StatusInternalServerError, false}, {http.StatusTooManyRequests, false}} {
		n, _ := newNotifier(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
		d := newDevice(t, srv.URL)
		err := n.Send(t.Context(), d.sub)
		srv.Close()
		if got := errors.Is(err, write.ErrSubscriptionGone); got != tc.gone || err == nil {
			t.Errorf("status %d: err %v, gone %v", tc.status, err, got)
		}
	}
}

func TestEndpointValidationAndPrivateAddressRefused(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"", "http://push.example.com/x", "https://127.0.0.1/x", "https://localhost/x",
		"https://user@push.example.com/x", "https://push.example.com:8443/x", "https://intranet/x",
	} {
		if err := write.ValidatePushEndpoint(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := write.ValidatePushEndpoint("https://push.example.com/send/abc"); err != nil {
		t.Errorf("good endpoint refused: %v", err)
	}
	// The default client refuses to connect to a loopback address.
	priv, _, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	n, err := New(Config{PrivateKey: priv, Subject: "mailto:ops@example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	n.check = func(string) error { return nil }
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request reached a loopback server")
	}))
	t.Cleanup(srv.Close)
	d := newDevice(t, srv.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := n.Send(ctx, d.sub); err == nil || errors.Is(err, write.ErrSubscriptionGone) {
		t.Fatalf("send to loopback: %v", err)
	}
}
