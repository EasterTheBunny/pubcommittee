package memwrite_test

import (
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// mySignalsSecretLen is the length of the local secrets used for MySignals tests.
const mySignalsSecretLen = 32

// newMySignalsKeys returns local keys whose secret is fill repeated.
func newMySignalsKeys(t *testing.T, fill string) write.Keys {
	t.Helper()
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat(fill, mySignalsSecretLen))})
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// TestMySignals runs the MySignals conformance suite against the in-memory adapter.
func TestMySignals(t *testing.T) {
	t.Parallel()
	conformance.MySignals(t, func(t *testing.T) write.MySignals {
		t.Helper()
		return memwrite.NewMySignals(newMySignalsKeys(t, "k"))
	})
}

// TestSignalPrivacy runs the signal-privacy suite. Keys and OtherKeys hold
// different secrets; the signal store and MySignals are fresh and use Keys.
func TestSignalPrivacy(t *testing.T) {
	t.Parallel()
	conformance.SignalPrivacy(t, func(t *testing.T) conformance.PrivacyEnv {
		t.Helper()
		keys := newMySignalsKeys(t, "k")
		return conformance.PrivacyEnv{
			Keys:      keys,
			OtherKeys: newMySignalsKeys(t, "o"),
			Signals:   memwrite.NewSignals(),
			MySignals: memwrite.NewMySignals(keys),
		}
	})
}
