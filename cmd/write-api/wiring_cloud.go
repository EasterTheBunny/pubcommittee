//go:build gcp || emulator

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/adapters/kmsgcp"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/adapters/socialidp"
	"github.com/easterthebunny/pubcommittee/internal/cloudports"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// Environment variables of the cloud targets. Client ids are public and live
// in configuration; every secret is a reference (a Secret Manager version name),
// and its value is read at start, held in memory, and never logged. This file
// must never import a local-only adapter (depguard, test/ci/deps.sh).
const (
	envGoogleClientID    = "GOOGLE_CLIENT_ID"
	envGoogleSecretRef   = "GOOGLE_CLIENT_SECRET_REF"
	envFacebookAppID     = "FACEBOOK_APP_ID"
	envFacebookSecretRef = "FACEBOOK_APP_SECRET_REF" //nolint:gosec // the name of a variable that holds a reference
	envPostgresDSNRef    = "POSTGRES_DSN_SECRET_REF"
	envKMSKeyRing        = "KMS_KEY_RING"
	envKMSKeyVersion     = "KMS_KEY_VERSION"
	envKMSOldestVersion  = "KMS_OLDEST_KEY_VERSION"
	envKMSOldestIdentity = "KMS_OLDEST_IDENTITY_KEY_VERSION"
	envVAPIDPublic       = "VAPID_PUBLIC_KEY"
	cloudMaxConns        = 4
	envStorageEmulator   = "STORAGE_EMULATOR_HOST"
	envFirestoreEmulator = "FIRESTORE_EMULATOR_HOST"
)

// kmsRingPattern is a key ring resource name; KMS_KEY_RING is configuration, not a secret.
var kmsRingPattern = regexp.MustCompile(
	`^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/locations/[a-z0-9-]+/keyRings/[A-Za-z0-9_-]{1,63}$`)

// kmsSettings reads KMS_KEY_RING (required), KMS_KEY_VERSION (default 1), and
// KMS_OLDEST_KEY_VERSION (default 1) without any network call.
func kmsSettings(getenv func(string) string) (string, write.KeyRange, error) {
	ring := getenv(envKMSKeyRing)
	if !kmsRingPattern.MatchString(ring) {
		return "", write.KeyRange{}, fmt.Errorf("%s must be projects/<project>/locations/<location>/keyRings/<ring>: %w",
			envKMSKeyRing, data.ErrInvalid)
	}
	versions, err := write.ParseKeyRange(getenv(envKMSKeyVersion), getenv(envKMSOldestVersion))
	if err != nil {
		return "", write.KeyRange{}, fmt.Errorf("%s, %s: %w", envKMSKeyVersion, envKMSOldestVersion, err)
	}
	return ring, versions, nil
}

// cloudKeys builds the Keys port from Cloud KMS (kmsgcp), with the workload
// identity. It returns the release of the KMS client.
func cloudKeys(ctx context.Context, ring string, version int) (write.Keys, func() error, error) {
	api, closeAPI, err := kmsgcp.NewClient(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("kms client: %w", err)
	}
	keys, err := kmsgcp.New(kmsgcp.Config{KeyRing: ring, Version: version, API: api})
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("keys: %w", err), closeAPI())
	}
	return keys, closeAPI, nil
}

// secretReader reads a secret version by reference (gcpsecret.Reader).
type secretReader interface {
	Read(ctx context.Context, ref string) ([]byte, error)
}

// cloudSettings are the validated, secret-free settings of a cloud target.
type cloudSettings struct {
	cfg                                  writeapi.Config
	googleID, googleRef                  string
	facebookID, facebookRef, postgresRef string
	kmsRing                              string
	kmsVersions                          write.KeyRange
	vapidPublic                          string
}

// vapidKeyLen is the length of an uncompressed P-256 public key; it starts with 0x04.
const vapidKeyLen = 65

// vapidPublicKey reads VAPID_PUBLIC_KEY (required: it turns on the inbox and
// push routes): a base64url, unpadded, uncompressed P-256 point. The public
// key is configuration; the private key lives in job-notify's secret only.
func vapidPublicKey(getenv func(string) string) (string, error) {
	v := getenv(envVAPIDPublic)
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil || len(raw) != vapidKeyLen || raw[0] != 0x04 {
		return "", fmt.Errorf("%s must be the base64url (unpadded) uncompressed P-256 public key, %d bytes: %w",
			envVAPIDPublic, vapidKeyLen, data.ErrInvalid)
	}
	return v, nil
}

// refuseUnsafe refuses an insecure cookie and any emulator host.
func refuseUnsafe(getenv func(string) string) error {
	if getenv(envCookieInsecure) != "" {
		return fmt.Errorf("%s is refused on a cloud target: the session cookie is always Secure: %w",
			envCookieInsecure, data.ErrInvalid)
	}
	if getenv(envStorageEmulator) != "" || getenv(envFirestoreEmulator) != "" {
		return fmt.Errorf("cloud target: an emulator host is set: %w", data.ErrInvalid)
	}
	return nil
}

// readKMS reads the key ring, the current key version, and the oldest version
// of stored rows and of sign-in identities, which outlive the others.
func (s *cloudSettings) readKMS(getenv func(string) string) error {
	var err error
	if s.kmsRing, s.kmsVersions, err = kmsSettings(getenv); err != nil {
		return err
	}
	identities, err := write.ParseKeyRange(getenv(envKMSKeyVersion), getenv(envKMSOldestIdentity))
	if err != nil {
		return fmt.Errorf("%s: %w", envKMSOldestIdentity, err)
	}
	s.cfg.OldestKeyVersion, s.cfg.OldestIdentityKeyVersion = s.kmsVersions.Oldest, identities.Oldest
	return nil
}

// cloudConfig reads and validates the settings without any network call. It
// refuses an insecure cookie, an emulator host, a web origin that is not
// https, and a public URL that is not one label in front of the web origin host, so a
// misconfigured service cannot start on the wrong site.
func cloudConfig(getenv func(string) string) (cloudSettings, error) {
	var s cloudSettings
	if err := refuseUnsafe(getenv); err != nil {
		return s, err
	}
	cfg, err := baseConfig(getenv, "")
	if err != nil {
		return s, err
	}
	if err := checkCloudHosts(cfg); err != nil {
		return s, err
	}
	s.cfg = cfg
	if s.vapidPublic, err = storageAndVAPID(getenv); err != nil {
		return s, err
	}
	if err := s.readKMS(getenv); err != nil {
		return s, err
	}
	s.googleID, s.googleRef = getenv(envGoogleClientID), getenv(envGoogleSecretRef)
	s.facebookID, s.facebookRef = getenv(envFacebookAppID), getenv(envFacebookSecretRef)
	s.postgresRef = getenv(envPostgresDSNRef)
	if s.googleID == "" || s.facebookID == "" {
		return s, fmt.Errorf("%s and %s are required: %w", envGoogleClientID, envFacebookAppID, data.ErrInvalid)
	}
	for _, ref := range []string{s.googleRef, s.facebookRef, s.postgresRef} {
		if err := gcpsecret.CheckRef(ref); err != nil {
			return s, err //nolint:wrapcheck // names the reference and wraps ErrInvalid
		}
	}
	return s, nil
}

// storageAndVAPID checks the project and bucket and returns the VAPID public key.
func storageAndVAPID(getenv func(string) string) (string, error) {
	if err := cloudports.Check(cloudports.GCP, getenv); err != nil {
		return "", fmt.Errorf("storage: %w", err)
	}
	return vapidPublicKey(getenv)
}

// checkCloudHosts requires an https web origin and an https public URL whose
// host is the web origin's host with exactly one label in front (prod:
// https://<domain> and https://account.<domain>; dev: https://dev.<domain> and
// https://account.dev.<domain>), with no path: the cookie is host-only on that
// host and the redirect URIs registered with the providers are on it.
func checkCloudHosts(cfg writeapi.Config) error {
	web, errWeb := httpsOrigin(cfg.WebOrigin)
	pub, errPub := httpsOrigin(cfg.PublicURL)
	if errWeb != nil || errPub != nil {
		return fmt.Errorf("%s and %s must be https origins without a path: %w", envWebOrigin, envPublicURL, data.ErrInvalid)
	}
	label, ok := strings.CutSuffix(pub.Host, "."+web.Host)
	if !ok || label == "" || strings.Contains(label, ".") {
		return fmt.Errorf("%s must be https://<label>.<host of %s> with one label, such as account.<domain>: %w",
			envPublicURL, envWebOrigin, data.ErrInvalid)
	}
	return nil
}

// httpsOrigin parses raw and requires https, a host, and no path or query.
func httpsOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return nil, fmt.Errorf("%q: %w", raw, data.ErrInvalid)
	}
	return u, nil
}

// cloudProviders reads the two client secrets from Secret Manager and builds
// the Google and Facebook providers. Providers' endpoints are their own.
func cloudProviders(
	ctx context.Context, s cloudSettings, secrets secretReader,
) (map[write.Provider]write.IdentityProvider, error) {
	gSecret, err := secrets.Read(ctx, s.googleRef)
	if err != nil {
		return nil, fmt.Errorf("google client secret: %w", err)
	}
	fSecret, err := secrets.Read(ctx, s.facebookRef)
	if err != nil {
		return nil, fmt.Errorf("facebook app secret: %w", err)
	}
	google, err := socialidp.NewGoogle(socialidp.GoogleConfig{
		ClientID: s.googleID, ClientSecret: strings.TrimSpace(string(gSecret)),
	})
	if err != nil {
		return nil, fmt.Errorf("google: %w", err)
	}
	facebook, err := socialidp.NewFacebook(socialidp.FacebookConfig{
		AppID: s.facebookID, AppSecret: strings.TrimSpace(string(fSecret)),
	})
	if err != nil {
		return nil, fmt.Errorf("facebook: %w", err)
	}
	return map[write.Provider]write.IdentityProvider{
		write.ProviderGoogle: google, write.ProviderFacebook: facebook,
	}, nil
}

// wire builds write-api on the managed Postgres (its DSN read from Secret
// Manager), the cloud keys, the Google and Facebook providers, and the review
// data: threads, comments, suggestions, and the public log in Firestore, the
// bill text and the change feed in the bucket, flags and moderator history in
// Postgres (decision 2 of M2-28). It validates every setting before any call.
func wire(ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string) (wired, error) {
	if err := checkTarget(); err != nil {
		return wired{}, err
	}
	s, err := cloudConfig(getenv)
	if err != nil {
		return wired{}, err
	}
	keys, closeKeys, err := cloudKeys(ctx, s.kmsRing, s.kmsVersions.Current)
	if err != nil {
		return wired{}, err
	}
	db, err := cloudDB(ctx, &s)
	if err != nil {
		return wired{}, errors.Join(err, closeKeys())
	}
	stores, err := cloudports.Open(ctx, cloudports.GCP, getenv)
	if err != nil {
		db.Close()
		return wired{}, errors.Join(fmt.Errorf("cloud ports: %w", err), closeKeys())
	}
	ports := writeports.WrapPrivate(tel.Instruments, "postgres", postgres.NewPrivatePorts(db, keys))
	review, moderation, notify := cloudReview(tel, db, stores, s.vapidPublic)
	closeAll := func() {
		_ = stores.Close() // the process is ending; nothing to do with a close error
		db.Close()
		_ = closeKeys()
	}
	deps := writeapi.Deps{Ports: ports, Review: review, Moderation: moderation, Notify: notify, Config: s.cfg}
	return wired{Deps: deps, Close: closeAll}, nil
}

// cloudReview builds the review, moderation, and notification ports: public
// documents in Firestore, the bill text and feed in the bucket, and the
// private flags and moderator history in Postgres.
func cloudReview(
	tel *telemetry.Telemetry, db *postgres.DB, stores *cloudports.Ports, vapidPublic string,
) (*writeapi.ReviewPorts, *writeapi.ModerationPorts, *writeapi.NotifyPorts) {
	items, _, _ := writeports.WrapReviewPorts(tel.Instruments, "firestore", stores.Docs, nil, nil)
	_, flags, _ := writeports.WrapReviewPorts(tel.Instruments, "postgres", nil, postgres.NewFlags(db), nil)
	review := &writeapi.ReviewPorts{Items: items, Reader: stores.Docs, Text: stores.Objects, Docs: stores.Docs}
	moderation := &writeapi.ModerationPorts{Flags: flags, Log: stores.Docs, Actions: postgres.NewModActions(db)}
	return review, moderation, &writeapi.NotifyPorts{Feed: stores.Objects, PublicKey: vapidPublic}
}

// cloudDB reads the secrets, sets the providers on s.cfg, and opens and
// migrates the managed Postgres.
func cloudDB(ctx context.Context, s *cloudSettings) (*postgres.DB, error) {
	secrets, err := gcpsecret.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
	if s.cfg.Providers, err = cloudProviders(ctx, *s, secrets); err != nil {
		return nil, err
	}
	dsn, err := secrets.Read(ctx, s.postgresRef)
	if err != nil {
		return nil, fmt.Errorf("postgres dsn: %w", err)
	}
	db, err := postgres.Open(ctx, postgres.Config{DSN: strings.TrimSpace(string(dsn)), MaxConns: cloudMaxConns})
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}
