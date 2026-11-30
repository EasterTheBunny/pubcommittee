//go:build emulator

package main

import (
	"errors"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

func TestEmulatorTargetIsRefused(t *testing.T) {
	t.Parallel()
	if _, _, err := wire(t.Context(), nil, cloudEnv("pub", nil)); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}
