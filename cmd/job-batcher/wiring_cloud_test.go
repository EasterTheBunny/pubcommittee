//go:build gcp || emulator

package main

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

const testDSNRef = "projects/example-project/secrets/postgres-dsn/versions/latest"

func cloudEnv(overrides map[string]string) func(string) string {
	m := map[string]string{"GCP_PROJECT": "example-project", "POSTGRES_DSN_SECRET_REF": testDSNRef}
	maps.Copy(m, overrides)
	return func(k string) string { return m[k] }
}

func TestCloudConfigAccepts(t *testing.T) {
	t.Parallel()
	s, err := cloudConfig(cloudEnv(nil))
	if err != nil || s.postgresRef != testDSNRef {
		t.Fatalf("settings = %+v, %v", s, err)
	}
}

func TestCloudConfigRefuses(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]map[string]string{
		"no project":         {"GCP_PROJECT": ""},
		"no dsn ref":         {"POSTGRES_DSN_SECRET_REF": ""},
		"dsn given inline":   {"POSTGRES_DSN_SECRET_REF": "postgres://user:pw@host/db"}, //nolint:gosec // a fake DSN, refused by the test
		"ref without number": {"POSTGRES_DSN_SECRET_REF": "projects/p/secrets/s"},       //nolint:gosec // a fake name, refused by the test
		"local dsn":          {"POSTGRES_DSN": "postgres://user:pw@host/db"},            //nolint:gosec // a fake DSN, refused by the test
		"firestore emulator": {"FIRESTORE_EMULATOR_HOST": "localhost:1"},
		"storage emulator":   {"STORAGE_EMULATOR_HOST": "localhost:1"},
	} {
		_, err := cloudConfig(cloudEnv(o))
		if !errors.Is(err, data.ErrInvalid) || err.Error() == "" {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestCloudConfigMessageNamesTheVariable(t *testing.T) {
	t.Parallel()
	_, err := cloudConfig(cloudEnv(map[string]string{"POSTGRES_DSN_SECRET_REF": "nope"}))
	if err == nil || !strings.Contains(err.Error(), "POSTGRES_DSN_SECRET_REF") {
		t.Errorf("err = %v, want it to name POSTGRES_DSN_SECRET_REF", err)
	}
}
