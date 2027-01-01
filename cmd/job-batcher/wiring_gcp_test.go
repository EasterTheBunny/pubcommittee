//go:build gcp

package main

import (
	"errors"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// TestWireRefusesBeforeAnyCall: a missing or malformed setting stops start-up
// before Secret Manager, KMS, Postgres, or Firestore is reached (the context
// is never used, so a call would fail the test with a different error).
func TestWireRefusesBeforeAnyCall(t *testing.T) {
	t.Parallel()
	_, _, err := wire(t.Context(), nil, func(string) string { return "" })
	if !errors.Is(err, data.ErrInvalid) {
		t.Errorf("empty environment: err = %v, want ErrInvalid", err)
	}
}
