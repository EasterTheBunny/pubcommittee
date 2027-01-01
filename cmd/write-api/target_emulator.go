//go:build emulator

package main

import (
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// checkTarget refuses the emulator target: sign-in needs the real providers
// and Secret Manager, which have no emulator here; use local for the
// stand-in provider.
func checkTarget() error {
	return fmt.Errorf("write-api has no emulator target, use the local target: %w", data.ErrInvalid)
}
