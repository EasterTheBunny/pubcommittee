package postgres_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestSignIns runs the SignIns conformance suite against postgres.
func TestSignIns(t *testing.T) {
	t.Parallel()
	conformance.SignIns(t, func(t *testing.T) write.SignIns {
		t.Helper()
		return postgres.NewSignIns(newDB(t))
	})
}
