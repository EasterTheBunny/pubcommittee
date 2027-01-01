//go:build gcp || emulator

package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/adapters/webpush"
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Environment variables of the cloud targets. Every secret is a reference (a
// Secret Manager version name): its value is read at start, held in memory,
// and never logged. The VAPID public key and subject are configuration. This
// file must never import a local-only adapter (depguard, test/ci/deps.sh).
const (
	envPostgresDSNRef = "POSTGRES_DSN_SECRET_REF"
	envVAPIDPrivRef   = "VAPID_PRIVATE_KEY_SECRET_REF"
	envVAPIDPublic    = "VAPID_PUBLIC_KEY"
	envKMSKeyRing     = "KMS_KEY_RING"
	envKMSKeyVersion  = "KMS_KEY_VERSION"
	envSubject        = "VAPID_SUBJECT"
	envLocalDSN       = "POSTGRES_DSN" // local-only switches, refused on a cloud target
	envLocalKeys      = "LOCAL_KEYS_SECRET"
	cloudMaxConns     = 2
)

// kmsRingPattern is a key ring resource name; KMS_KEY_RING is configuration, not a secret.
var kmsRingPattern = regexp.MustCompile(
	`^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/locations/[a-z0-9-]+/keyRings/[A-Za-z0-9_-]{1,63}$`)

// secretReader reads a secret version by reference (gcpsecret.Reader).
type secretReader interface {
	Read(ctx context.Context, ref string) ([]byte, error)
}

// cloudSettings are the validated, secret-free settings of a cloud target.
type cloudSettings struct {
	postgresRef, vapidRef, vapidPublic, subject string
	kmsRing                                     string
	kmsVersion                                  int
}

// cloudConfig reads and validates the settings without any network call. It
// refuses local-only switches, an emulator host, a missing project or bucket,
// and a reference that is not a Secret Manager version name.
func cloudConfig(getenv func(string) string) (cloudSettings, error) {
	var s cloudSettings
	for _, k := range []string{envLocalDSN, envLocalKeys, "VAPID_DIR"} {
		if getenv(k) != "" {
			return s, fmt.Errorf("%s is refused on a cloud target: use the secret references: %w", k, data.ErrInvalid)
		}
	}
	if err := cloudports.Check(cloudports.GCP, getenv); err != nil {
		return s, fmt.Errorf("storage: %w", err)
	}
	var err error
	if s.kmsRing, s.kmsVersion, err = kmsSettings(getenv); err != nil {
		return s, err
	}
	s.postgresRef, s.vapidRef = getenv(envPostgresDSNRef), getenv(envVAPIDPrivRef)
	for _, c := range []struct{ name, ref string }{{envPostgresDSNRef, s.postgresRef}, {envVAPIDPrivRef, s.vapidRef}} {
		if err := gcpsecret.CheckRef(c.ref); err != nil {
			return s, fmt.Errorf("%s: %w", c.name, err)
		}
	}
	s.vapidPublic, s.subject = getenv(envVAPIDPublic), getenv(envSubject)
	if s.vapidPublic == "" {
		return s, fmt.Errorf("%s is required: %w", envVAPIDPublic, data.ErrInvalid)
	}
	if !strings.HasPrefix(s.subject, "mailto:") && !strings.HasPrefix(s.subject, "https://") {
		return s, fmt.Errorf("%s must be a mailto: or https:// contact: %w", envSubject, data.ErrInvalid)
	}
	return s, nil
}

// kmsSettings reads KMS_KEY_RING (required) and KMS_KEY_VERSION (default 1).
func kmsSettings(getenv func(string) string) (string, int, error) {
	ring := getenv(envKMSKeyRing)
	if !kmsRingPattern.MatchString(ring) {
		return "", 0, fmt.Errorf("%s must be projects/<project>/locations/<location>/keyRings/<ring>: %w",
			envKMSKeyRing, data.ErrInvalid)
	}
	version := write.InitialKeyVer
	if v := getenv(envKMSKeyVersion); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return "", 0, fmt.Errorf("%s %q: %w", envKMSKeyVersion, v, data.ErrInvalid)
		}
		version = n
	}
	return ring, version, nil
}

// vapidNotifier reads the VAPID private key by reference, builds the Web Push
// notifier, and checks that it matches the configured public key, so a
// rotated key pair fails here and not at the first push.
func vapidNotifier(ctx context.Context, s cloudSettings, secrets secretReader) (*webpush.Notifier, error) {
	raw, err := secrets.Read(ctx, s.vapidRef)
	if err != nil {
		return nil, fmt.Errorf("vapid private key: %w", err)
	}
	private := strings.TrimSpace(string(raw))
	pub, err := webpush.PublicKey(private)
	if err != nil {
		return nil, fmt.Errorf("vapid private key: %w", err)
	}
	if pub != s.vapidPublic {
		return nil, fmt.Errorf("%s does not match the key in %s: %w", envVAPIDPublic, envVAPIDPrivRef, data.ErrInvalid)
	}
	push, err := webpush.New(webpush.Config{PrivateKey: private, Subject: s.subject})
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	return push, nil
}

// initVAPID is for the local target only: cloud keys are made by the operator.
func initVAPID(string, io.Writer) error {
	return fmt.Errorf("--init-vapid is local only; the operator makes the cloud key pair: %w", data.ErrInvalid)
}
