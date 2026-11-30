//go:build emulator

package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/batcher"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// errNoEmulatorTarget: the Postgres DSN comes from Secret Manager, which has no emulator.
var errNoEmulatorTarget = errors.New("job-batcher has no emulator target, use the local target")

// wire refuses the emulator target: the DSN comes from Secret Manager, which
// has no emulator here. The tests build the batcher on the Firestore emulator
// and a test Postgres through build.
func wire(context.Context, *telemetry.Telemetry, func(string) string) (batcher.Deps, func(), error) {
	return batcher.Deps{}, nil, fmt.Errorf("%w: %w", errNoEmulatorTarget, data.ErrInvalid)
}
