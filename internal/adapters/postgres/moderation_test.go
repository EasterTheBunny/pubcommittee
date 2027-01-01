package postgres_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestFlags runs the Flags conformance suite against PostgreSQL.
func TestFlags(t *testing.T) {
	t.Parallel()
	conformance.Flags(t, func(t *testing.T) write.Flags {
		t.Helper()
		return postgres.NewFlags(newDB(t))
	})
}

// TestModActions runs the ModActions conformance suite against PostgreSQL.
func TestModActions(t *testing.T) {
	t.Parallel()
	conformance.ModActions(t, func(t *testing.T) write.ModActions {
		t.Helper()
		return postgres.NewModActions(newDB(t))
	})
}
