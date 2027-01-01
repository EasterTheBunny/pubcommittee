// Package webpush implements write.Notifier with the Web Push protocol
// (RFC 8030), message encryption (RFC 8291), and VAPID signing (RFC 8292).
// The payload is always write.PushPayload; the adapter takes no content.
// Only job-notify wires it, because only job-notify holds the VAPID private
// key.
package webpush

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"syscall"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	defaultTTL     = 24 * time.Hour
	jwtLifetime    = 12 * time.Hour // RFC 8292 allows at most 24 hours
	requestTimeout = 15 * time.Second
	maxReply       = 4 << 10
	sigLen         = 64 // r and s of an ES256 signature, 32 bytes each
)

// Config configures Notifier.
type Config struct {
	// PrivateKey is the VAPID private key: the 32-byte P-256 scalar, base64url.
	PrivateKey string
	// Subject is the contact URL of the sender, "mailto:" or "https:" (RFC 8292).
	Subject string
	// TTL is how long a push service holds a message for an offline device;
	// zero is 24 hours.
	TTL time.Duration
	// Client sends the requests; nil builds one that refuses redirects and
	// private addresses.
	Client *http.Client
	// Now returns the time; nil is time.Now.
	Now func() time.Time
}

// Notifier sends Web Push messages.
type Notifier struct {
	key     *ecdsa.PrivateKey
	public  string
	subject string
	ttl     time.Duration
	client  *http.Client
	now     func() time.Time
	// check validates an endpoint; tests in this package replace it to reach a local server.
	check func(string) error
}

var _ write.Notifier = (*Notifier)(nil)

// New validates cfg without any network call.
func New(cfg Config) (*Notifier, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cfg.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("webpush: private key is not base64url: %w", data.ErrInvalid)
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("webpush: private key: %w", data.ErrInvalid)
	}
	if cfg.Subject == "" {
		return nil, fmt.Errorf("webpush: subject is required: %w", data.ErrInvalid)
	}
	pub, err := PublicKey(cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	n := &Notifier{
		key: key, public: pub, subject: cfg.Subject, ttl: cfg.TTL, client: cfg.Client, now: cfg.Now,
		check: write.ValidatePushEndpoint,
	}
	if n.ttl == 0 {
		n.ttl = defaultTTL
	}
	if n.now == nil {
		n.now = time.Now
	}
	if n.client == nil {
		n.client = publicOnlyClient()
	}
	return n, nil
}

// GenerateKey returns a new VAPID key pair: the private scalar and the
// public key (uncompressed point), both base64url.
func GenerateKey() (private, public string, err error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("webpush: generate key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(k.Bytes()),
		base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

// PublicKey returns the public key of a private key, base64url: the value
// browsers pass as applicationServerKey.
func PublicKey(private string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(private)
	if err != nil {
		return "", fmt.Errorf("webpush: private key is not base64url: %w", data.ErrInvalid)
	}
	k, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return "", fmt.Errorf("webpush: private key: %w", data.ErrInvalid)
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

// Send encrypts write.PushPayload for the subscription and posts it. A 404
// or 410 answer is write.ErrSubscriptionGone; every other failure is
// transient.
func (n *Notifier) Send(ctx context.Context, sub write.PushSubscription) error {
	body, err := n.encryptFor(sub)
	if err != nil {
		return err
	}
	auth, err := n.authorization(sub.Endpoint)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("webpush: request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.FormatInt(int64(n.ttl/time.Second), 10))
	req.Header.Set("Urgency", "normal")
	resp, err := n.client.Do(req)
	if err != nil {
		// The error is unwrapped so the endpoint, which names a device, stays out of logs.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return fmt.Errorf("webpush: send: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxReply))
	return answer(resp.StatusCode)
}

// encryptFor encrypts the payload for the subscription. A subscription that
// cannot be used (a refused endpoint or malformed keys) is reported gone, so
// it is deleted and not tried again.
func (n *Notifier) encryptFor(sub write.PushSubscription) ([]byte, error) {
	if err := n.check(sub.Endpoint); err != nil {
		return nil, fmt.Errorf("webpush: %w", write.ErrSubscriptionGone)
	}
	uaPublic, err := base64.RawURLEncoding.DecodeString(sub.P256DH)
	if err != nil {
		return nil, fmt.Errorf("webpush: p256dh: %w", write.ErrSubscriptionGone)
	}
	authSecret, err := base64.RawURLEncoding.DecodeString(sub.Auth)
	if err != nil {
		return nil, fmt.Errorf("webpush: auth: %w", write.ErrSubscriptionGone)
	}
	body, err := encryptRandom([]byte(write.PushPayload), uaPublic, authSecret)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", write.ErrSubscriptionGone)
	}
	return body, nil
}

// answer maps the push service's status to the Notifier's result.
func answer(status int) error {
	switch {
	case status >= http.StatusOK && status < http.StatusMultipleChoices:
		return nil
	case status == http.StatusNotFound || status == http.StatusGone:
		return write.ErrSubscriptionGone
	default:
		return fmt.Errorf("webpush: push service answered %d: %w", status, data.ErrUnavailable)
	}
}

// authorization builds the VAPID header for the endpoint's origin (RFC 8292).
func (n *Notifier) authorization(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("webpush: endpoint: %w", data.ErrInvalid)
	}
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": n.now().Add(jwtLifetime).Unix(),
		"sub": n.subject,
	})
	if err != nil {
		return "", fmt.Errorf("webpush: claims: %w", err)
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signing))
	der, err := ecdsa.SignASN1(rand.Reader, n.key, digest[:])
	if err != nil {
		return "", fmt.Errorf("webpush: sign: %w", err)
	}
	var sig struct{ R, S asn1.RawValue }
	if _, err := asn1.Unmarshal(der, &sig); err != nil {
		return "", fmt.Errorf("webpush: signature: %w", err)
	}
	raw := make([]byte, sigLen)
	copy(raw[sigLen/2-len(trimZero(sig.R.Bytes)):sigLen/2], trimZero(sig.R.Bytes))
	copy(raw[sigLen-len(trimZero(sig.S.Bytes)):], trimZero(sig.S.Bytes))
	return "vapid t=" + signing + "." + enc.EncodeToString(raw) + ", k=" + n.public, nil
}

// trimZero drops the leading zero bytes an ASN.1 integer may carry.
func trimZero(b []byte) []byte {
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return b
}

// publicOnlyClient refuses redirects and refuses to connect to a loopback,
// private, link-local, or unspecified address, so a stored endpoint cannot
// reach an internal service.
func publicOnlyClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: requestTimeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("webpush: address: %w", data.ErrInvalid)
			}
			ip := ap.Addr().Unmap()
			if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() ||
				ip.IsMulticast() || ip.IsLinkLocalMulticast() {
				return fmt.Errorf("webpush: refusing a non-public address: %w", data.ErrInvalid)
			}
			return nil
		},
	}
	return &http.Client{
		Timeout:       requestTimeout,
		Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: requestTimeout},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
