//go:build local

package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// TestLocalNeedsItsSettings: a missing DSN or key secret stops the job before it connects.
func TestLocalNeedsItsSettings(t *testing.T) {
	t.Parallel()
	err := run(nil, func(string) string { return "" }, &bytes.Buffer{})
	if !errors.Is(err, data.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}
