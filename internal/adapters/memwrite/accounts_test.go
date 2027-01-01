package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestAccounts runs the Accounts and Identities suite against the memory store.
func TestAccounts(t *testing.T) {
	t.Parallel()
	conformance.Accounts(t, func(t *testing.T) (write.Accounts, write.Identities) {
		t.Helper()
		a := memwrite.NewAccounts()
		return a, a
	})
}
