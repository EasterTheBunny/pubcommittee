package localkeys_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// secretLen is the length of the test secrets.
const secretLen = 32

// newKeys returns localkeys with a secret that depends on seed.
func newKeys(t *testing.T, seed int) write.Keys {
	t.Helper()
	k, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat("abcdefgh"[seed:seed+1], secretLen))})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeys(t *testing.T) {
	t.Parallel()
	conformance.Keys(t, newKeys)
}

func TestShortSecret(t *testing.T) {
	t.Parallel()
	if _, err := localkeys.New(localkeys.Config{Secret: []byte("short")}); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}
