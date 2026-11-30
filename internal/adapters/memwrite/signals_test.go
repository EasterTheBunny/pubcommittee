package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestSignals runs the Signals and RequestReasons conformance suite against
// the in-memory adapters.
func TestSignals(t *testing.T) {
	t.Parallel()
	conformance.Signals(t, func(t *testing.T) (write.Signals, write.RequestReasons) {
		t.Helper()
		return memwrite.NewSignals(), memwrite.NewRequestReasons()
	})
}
