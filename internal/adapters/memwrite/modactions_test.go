package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestModActions runs the ModActions conformance suite against memwrite.
func TestModActions(t *testing.T) {
	t.Parallel()
	conformance.ModActions(t, func(t *testing.T) write.ModActions {
		t.Helper()
		return memwrite.NewModActions()
	})
}
