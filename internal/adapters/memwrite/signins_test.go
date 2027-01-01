package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestSignIns runs the SignIns conformance suite against memwrite.
func TestSignIns(t *testing.T) {
	t.Parallel()
	conformance.SignIns(t, func(t *testing.T) write.SignIns {
		t.Helper()
		return memwrite.NewSignIns()
	})
}
