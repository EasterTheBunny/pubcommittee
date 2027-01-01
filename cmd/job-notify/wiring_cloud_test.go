//go:build gcp || emulator

package main

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/webpush"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

const (
	testDSNRef  = "projects/example-project/secrets/postgres-dsn/versions/latest"
	testVAPIDRf = "projects/example-project/secrets/vapid-private-key/versions/latest"
	testRing    = "projects/example-project/locations/us-central1/keyRings/identity"
)

func cloudEnv(public string, overrides map[string]string) func(string) string {
	m := map[string]string{
		"GCP_PROJECT": "example-project", "GCS_BUCKET": "example-bucket",
		"POSTGRES_DSN_SECRET_REF": testDSNRef, "VAPID_PRIVATE_KEY_SECRET_REF": testVAPIDRf,
		"VAPID_PUBLIC_KEY": public, "VAPID_SUBJECT": "mailto:ops@example.test", "KMS_KEY_RING": testRing,
	}
	maps.Copy(m, overrides)
	return func(k string) string { return m[k] }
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

func TestCloudConfigAccepts(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv("pub", nil))
	if err != nil || s.kmsRing != testRing || s.kmsVersion != 1 || s.vapidRef != testVAPIDRf || s.postgresRef != testDSNRef {
		t.Fatalf("settings = %+v, %v", s, err)
	}
	if s, err = cloudConfig(cloudEnv("pub", map[string]string{"KMS_KEY_VERSION": "3", "VAPID_SUBJECT": "https://example.test"})); err != nil ||
		s.kmsVersion != 3 {
		t.Fatalf("version 3: %+v, %v", s, err)
	}
}

func TestCloudConfigRefuses(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]map[string]string{
		"no project":         {"GCP_PROJECT": ""},
		"no bucket":          {"GCS_BUCKET": ""},
		"no dsn ref":         {"POSTGRES_DSN_SECRET_REF": ""},
		"dsn given inline":   {"POSTGRES_DSN_SECRET_REF": "postgres://user:pw@host/db"}, //nolint:gosec // a fake DSN, refused by the test
		"no vapid ref":       {"VAPID_PRIVATE_KEY_SECRET_REF": ""},
		"vapid key inline":   {"VAPID_PRIVATE_KEY_SECRET_REF": "fake-private-key-value"},
		"no vapid public":    {"VAPID_PUBLIC_KEY": ""},
		"no subject":         {"VAPID_SUBJECT": ""},
		"subject not a url":  {"VAPID_SUBJECT": "ops@example.test"},
		"no kms ring":        {"KMS_KEY_RING": ""},
		"bad kms ring":       {"KMS_KEY_RING": "projects/p/keyRings/x"},
		"kms version zero":   {"KMS_KEY_VERSION": "0"},
		"kms version text":   {"KMS_KEY_VERSION": "one"},
		"local dsn":          {"POSTGRES_DSN": "postgres://user:pw@host/db"}, //nolint:gosec // a fake DSN, refused by the test
		"local keys secret":  {"LOCAL_KEYS_SECRET": "fake"},
		"local vapid dir":    {"VAPID_DIR": "/tmp/x"},
		"firestore emulator": {"FIRESTORE_EMULATOR_HOST": "localhost:1"},
		"storage emulator":   {"STORAGE_EMULATOR_HOST": "localhost:1"},
	} {
		if _, err := cloudConfig(cloudEnv("pub", o)); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestVAPIDNotifierMatchesThePublicKey(t *testing.T) {
	t.Parallel()
	private, public, err := webpush.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := cloudConfig(cloudEnv(public, nil))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := vapidNotifier(t.Context(), s, fakeSecrets{testVAPIDRf: private}); err != nil || n == nil {
		t.Fatalf("matching pair: %v", err)
	}
	checkVAPIDRefusals(t, s)
}

// checkVAPIDRefusals: a key of another pair, a missing secret, and a malformed
// key are all refused, and no error carries a key value.
func checkVAPIDRefusals(t *testing.T, s cloudSettings) {
	t.Helper()
	other, _, err := webpush.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	_, err = vapidNotifier(t.Context(), s, fakeSecrets{testVAPIDRf: other})
	if !errors.Is(err, data.ErrInvalid) || strings.Contains(err.Error(), other) {
		t.Errorf("mismatched pair: err = %v, want ErrInvalid without the key", err)
	}
	if _, err = vapidNotifier(t.Context(), s, fakeSecrets{}); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("missing secret: err = %v, want ErrNotFound", err)
	}
	if _, err = vapidNotifier(t.Context(), s, fakeSecrets{testVAPIDRf: "not-a-key"}); !errors.Is(err, data.ErrInvalid) ||
		strings.Contains(err.Error(), "not-a-key") {
		t.Errorf("malformed key: err = %v", err)
	}
}
