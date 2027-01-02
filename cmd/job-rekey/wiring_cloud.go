//go:build gcp || emulator

package main

import (
	"fmt"
	"regexp"

	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// Environment variables of the cloud targets. The DSN is a reference (a Secret
// Manager version name); its value is read at start, held in memory, and never
// logged. This file must never import a local-only adapter (depguard,
// test/ci/deps.sh).
const (
	envPostgresDSNRef = "POSTGRES_DSN_SECRET_REF"
	envKMSKeyRing     = "KMS_KEY_RING"
	envLocalDSN       = "POSTGRES_DSN" // local-only switches, refused on a cloud target
	envLocalKeys      = "LOCAL_KEYS_SECRET"
	cloudMaxConns     = 2
)

// kmsRingPattern is a key ring resource name; KMS_KEY_RING is configuration, not a secret.
var kmsRingPattern = regexp.MustCompile(
	`^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/locations/[a-z0-9-]+/keyRings/[A-Za-z0-9_-]{1,63}$`)

// cloudSettings are the validated, secret-free settings of a cloud target.
type cloudSettings struct {
	postgresRef, kmsRing string
}

// cloudConfig reads and validates the settings without any network call. It
// refuses local-only switches, a malformed key ring, and a DSN reference that
// is not a Secret Manager version name.
func cloudConfig(getenv func(string) string) (cloudSettings, error) {
	s := cloudSettings{postgresRef: getenv(envPostgresDSNRef), kmsRing: getenv(envKMSKeyRing)}
	for _, k := range []string{envLocalDSN, envLocalKeys} {
		if getenv(k) != "" {
			return s, fmt.Errorf("%s is refused on a cloud target: %w", k, data.ErrInvalid)
		}
	}
	if !kmsRingPattern.MatchString(s.kmsRing) {
		return s, fmt.Errorf("%s must be projects/<project>/locations/<location>/keyRings/<ring>: %w",
			envKMSKeyRing, data.ErrInvalid)
	}
	if err := gcpsecret.CheckRef(s.postgresRef); err != nil {
		return s, fmt.Errorf("%s: %w", envPostgresDSNRef, err)
	}
	return s, nil
}
