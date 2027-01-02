//go:build gcp || emulator

package main

import (
	"errors"
	"maps"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

const (
	testDSNRef = "projects/example-project/secrets/postgres-dsn/versions/latest"
	testRing   = "projects/example-project/locations/us-central1/keyRings/example-ring"
)

func cloudEnv(overrides map[string]string) func(string) string {
	m := map[string]string{"POSTGRES_DSN_SECRET_REF": testDSNRef, "KMS_KEY_RING": testRing}
	maps.Copy(m, overrides)
	return func(k string) string { return m[k] }
}

func TestCloudConfig(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv(nil))
	if err != nil || s.postgresRef != testDSNRef || s.kmsRing != testRing {
		t.Fatalf("settings = %+v, %v", s, err)
	}
	for name, o := range map[string]map[string]string{
		"no ring":          {"KMS_KEY_RING": ""},
		"bad ring":         {"KMS_KEY_RING": "projects/p/keyRings/x"},
		"no dsn ref":       {"POSTGRES_DSN_SECRET_REF": ""},
		"dsn given inline": {"POSTGRES_DSN_SECRET_REF": "postgres://user:pw@host/db"}, //nolint:gosec // a fake DSN, refused by the test
		"local dsn":        {"POSTGRES_DSN": "postgres://user:pw@host/db"},            //nolint:gosec // a fake DSN, refused by the test
		"local keys":       {"LOCAL_KEYS_SECRET": "fake"},
	} {
		if _, err := cloudConfig(cloudEnv(o)); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

// TestWireRefusesBeforeAnyCall: a missing setting stops start-up before Secret
// Manager, KMS, or Postgres is reached, and the emulator target is refused.
func TestWireRefusesBeforeAnyCall(t *testing.T) {
	t.Parallel()
	_, _, err := wire(t.Context(), nil, func(string) string { return "" }, 1)
	if !errors.Is(err, data.ErrInvalid) {
		t.Errorf("empty environment: err = %v, want ErrInvalid", err)
	}
}
