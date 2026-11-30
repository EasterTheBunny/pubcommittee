package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestRoles runs the Roles conformance suite against memwrite.
func TestRoles(t *testing.T) {
	t.Parallel()
	conformance.Roles(t, func(t *testing.T) (write.Roles, write.Accounts) {
		t.Helper()
		a := memwrite.NewAccounts()
		return memwrite.NewRoles(a), a
	})
}
