package memwrite_test

import (
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestRekeyer runs the Rekeyer conformance suite against the in-memory stores.
func TestRekeyer(t *testing.T) {
	t.Parallel()
	conformance.Rekeyer(t, func(t *testing.T, keys write.Keys) write.PrivatePorts {
		t.Helper()
		return memwrite.NewPrivatePorts(keys)
	}, func(version int) write.Keys {
		keys, err := localkeys.New(localkeys.Config{
			Secret: []byte(strings.Repeat("k", mySignalsSecretLen)), Version: version,
		})
		if err != nil {
			t.Error(err)
		}
		return keys
	})
}
