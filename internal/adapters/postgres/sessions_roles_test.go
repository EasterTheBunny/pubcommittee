package postgres_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestSessions runs the Sessions conformance suite against postgres.
func TestSessions(t *testing.T) {
	t.Parallel()
	conformance.Sessions(t, func(t *testing.T) write.Sessions {
		t.Helper()
		return postgres.NewSessions(newDB(t))
	})
}

// TestRoles runs the Roles conformance suite against postgres. Roles and
// Accounts share one database, so the foreign key from grants to accounts holds.
func TestRoles(t *testing.T) {
	t.Parallel()
	conformance.Roles(t, func(t *testing.T) (write.Roles, write.Accounts) {
		t.Helper()
		db := newDB(t)
		return postgres.NewRoles(db), postgres.NewAccounts(db)
	})
}
