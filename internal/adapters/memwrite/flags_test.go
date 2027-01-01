package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestFlags runs the Flags conformance suite against memwrite.
func TestFlags(t *testing.T) {
	t.Parallel()
	conformance.Flags(t, func(t *testing.T) write.Flags {
		t.Helper()
		return memwrite.NewFlags()
	})
}
