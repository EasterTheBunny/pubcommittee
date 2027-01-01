package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestSessions runs the Sessions conformance suite against memwrite.
func TestSessions(t *testing.T) {
	t.Parallel()
	conformance.Sessions(t, func(t *testing.T) write.Sessions {
		t.Helper()
		return memwrite.NewSessions()
	})
}
