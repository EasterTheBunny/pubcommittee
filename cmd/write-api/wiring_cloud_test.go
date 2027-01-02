//go:build gcp || emulator

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	testGoogleRef   = "projects/example-project/secrets/google-client-secret/versions/latest"
	testFacebookRef = "projects/example-project/secrets/facebook-app-secret/versions/latest"
	testDSNRef      = "projects/example-project/secrets/postgres-dsn/versions/latest"
	testRing        = "projects/example-project/locations/us-central1/keyRings/identity"
)

// testVAPIDPublic is a fake uncompressed P-256 point: 0x04 and 64 filler bytes.
func testVAPIDPublic() string {
	return base64.RawURLEncoding.EncodeToString(append([]byte{4}, bytes.Repeat([]byte{7}, 64)...))
}

func cloudEnv(overrides map[string]string) func(string) string {
	m := map[string]string{
		"WEB_ORIGIN": "https://example.test", "PUBLIC_URL": "https://account.example.test",
		"GOOGLE_CLIENT_ID": "google-client-id", "GOOGLE_CLIENT_SECRET_REF": testGoogleRef,
		"FACEBOOK_APP_ID": "facebook-app-id", "FACEBOOK_APP_SECRET_REF": testFacebookRef,
		"POSTGRES_DSN_SECRET_REF": testDSNRef, "KMS_KEY_RING": testRing,
		"GCP_PROJECT": "example-project", "GCS_BUCKET": "example-bucket", "VAPID_PUBLIC_KEY": testVAPIDPublic(),
	}
	maps.Copy(m, overrides)
	return func(k string) string { return m[k] }
}

func TestCloudConfigAccepts(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv(map[string]string{"INVITES": "google:fake-subject"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.cfg.WebOrigin != "https://example.test" || s.cfg.PublicURL != "https://account.example.test" ||
		s.cfg.CookieInsecure || len(s.cfg.Invites) != 1 {
		t.Errorf("config = %+v", s.cfg)
	}
}

func TestCloudConfigHostsPerEnvironment(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]map[string]string{
		"prod": {},
		"dev":  {"WEB_ORIGIN": "https://dev.example.test", "PUBLIC_URL": "https://account.dev.example.test"},
	} {
		if _, err := cloudConfig(cloudEnv(c)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestKMSSettings(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv(nil))
	if err != nil || s.kmsRing != testRing || s.kmsVersions != (write.KeyRange{Oldest: 1, Current: 1}) {
		t.Fatalf("defaults: %+v, %v", s, err)
	}
	s, err = cloudConfig(cloudEnv(map[string]string{"KMS_KEY_VERSION": "3", "KMS_OLDEST_KEY_VERSION": "2"}))
	if err != nil || s.kmsVersions != (write.KeyRange{Oldest: 2, Current: 3}) ||
		s.cfg.OldestKeyVersion != 2 || s.cfg.OldestIdentityKeyVersion != 1 {
		t.Fatalf("versions 2 to 3: %+v, %v", s, err)
	}
}

func TestCloudConfigRefuses(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]map[string]string{
		"insecure cookie":          {"COOKIE_INSECURE": "1"},
		"insecure cookie zero":     {"COOKIE_INSECURE": "0"},
		"storage emulator":         {"STORAGE_EMULATOR_HOST": "localhost:1"},
		"firestore emulator":       {"FIRESTORE_EMULATOR_HOST": "localhost:1"},
		"web origin http":          {"WEB_ORIGIN": "http://example.test", "PUBLIC_URL": "https://account.example.test"},
		"public url http":          {"PUBLIC_URL": "http://account.example.test"},
		"public url same host":     {"PUBLIC_URL": "https://example.test"},
		"public url two labels":    {"PUBLIC_URL": "https://a.account.example.test"},
		"public url old api label": {"PUBLIC_URL": "https://api.other.test"},
		"no kms ring":              {"KMS_KEY_RING": ""},
		"bad kms ring":             {"KMS_KEY_RING": "projects/p/keyRings/x"},
		"kms version zero":         {"KMS_KEY_VERSION": "0"},
		"kms version text":         {"KMS_KEY_VERSION": "one"},
		"kms oldest above current": {"KMS_OLDEST_KEY_VERSION": "2"},
		"kms identity above":       {"KMS_OLDEST_IDENTITY_KEY_VERSION": "2"},
		"public url other domain":  {"PUBLIC_URL": "https://api.other.test"},
		"public url with path":     {"PUBLIC_URL": "https://account.example.test/x"},
		"no web origin":            {"WEB_ORIGIN": ""},
		"no google id":             {"GOOGLE_CLIENT_ID": ""},
		"no facebook id":           {"FACEBOOK_APP_ID": ""},
		"google secret not a ref":  {"GOOGLE_CLIENT_SECRET_REF": "fake-secret-value"},
		"no facebook secret ref":   {"FACEBOOK_APP_SECRET_REF": ""},
		"no dsn ref":               {"POSTGRES_DSN_SECRET_REF": ""},
		"dsn given inline":         {"POSTGRES_DSN_SECRET_REF": "postgres://user:pw@host/db"}, //nolint:gosec // a fake DSN, refused by the test
		"no project":               {"GCP_PROJECT": ""},
		"no bucket":                {"GCS_BUCKET": ""},
		"no vapid public key":      {"VAPID_PUBLIC_KEY": ""},
		"vapid key not base64url":  {"VAPID_PUBLIC_KEY": "not a key!"},
		"vapid key too short":      {"VAPID_PUBLIC_KEY": "BAAA"},
		"vapid private as public":  {"VAPID_PUBLIC_KEY": "projects/p/secrets/vapid/versions/1"},
		"bad invites":              {"INVITES": "nonsense"},
		"web origin with a path":   {"WEB_ORIGIN": "https://example.test/app"},
		"secret ref other version": {"GOOGLE_CLIENT_SECRET_REF": "projects/p/secrets/s"}, //nolint:gosec // a fake name, refused by the test
	} {
		if _, err := cloudConfig(cloudEnv(o)); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

// fakeSecrets serves fake values by reference.
type fakeSecrets map[string]string

func (f fakeSecrets) Read(_ context.Context, ref string) ([]byte, error) {
	v, ok := f[ref]
	if !ok {
		return nil, data.ErrNotFound
	}
	return []byte(v + "\n"), nil
}

func TestCloudProviders(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	secrets := fakeSecrets{testGoogleRef: "fake-google-secret", testFacebookRef: "fake-facebook-secret"}
	got, err := cloudProviders(t.Context(), s, secrets)
	if err != nil {
		t.Fatal(err)
	}
	g, f := got[write.ProviderGoogle], got[write.ProviderFacebook]
	if g == nil || f == nil || len(got) != 2 {
		t.Fatalf("providers = %v", got)
	}
	if _, ok := g.(write.NoncelessProvider); ok {
		t.Error("google must not be nonceless")
	}
	if _, ok := f.(write.NoncelessProvider); !ok {
		t.Error("facebook must be nonceless")
	}
	req := write.AuthRequest{RedirectURI: s.cfg.PublicURL + "/auth/google/callback", State: "s", Nonce: "n", CodeChallenge: "c"}
	for name, p := range map[string]write.IdentityProvider{"google": g, "facebook": f} {
		checkAuthorizeURL(t, name, p, req)
	}
}

// checkAuthorizeURL checks that the provider sends the browser to an https address that carries the redirect URI
// and no secret.
func checkAuthorizeURL(t *testing.T, name string, p write.IdentityProvider, req write.AuthRequest) {
	t.Helper()
	raw := p.AuthorizeURL(req)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || strings.Contains(raw, "secret") {
		t.Errorf("%s authorize url %q: %v", name, raw, err)
		return
	}
	if u.Query().Get("redirect_uri") != req.RedirectURI {
		t.Errorf("%s redirect_uri = %q", name, u.Query().Get("redirect_uri"))
	}
}

func TestCloudProvidersSecretFailuresNameTheReferenceNotTheValue(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	_, err = cloudProviders(t.Context(), s, fakeSecrets{testGoogleRef: "fake-google-secret"})
	if !errors.Is(err, data.ErrNotFound) || strings.Contains(err.Error(), "fake-google-secret") {
		t.Errorf("err = %v", err)
	}
	// An empty secret value is refused by the adapter.
	_, err = cloudProviders(t.Context(), s, fakeSecrets{testGoogleRef: "", testFacebookRef: "x"})
	if !errors.Is(err, data.ErrInvalid) {
		t.Errorf("empty google secret: err = %v, want ErrInvalid", err)
	}
}

func TestWireRefusesBeforeAnyCall(t *testing.T) {
	t.Parallel()
	if _, err := wire(t.Context(), nil, cloudEnv(map[string]string{"COOKIE_INSECURE": "1"})); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("insecure cookie: err = %v, want ErrInvalid", err)
	}
}
