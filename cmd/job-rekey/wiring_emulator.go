//go:build emulator

package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// errNoEmulatorTarget: the DSN and the keys come from Secret Manager and KMS, which have no emulator.
var errNoEmulatorTarget = errors.New("job-rekey has no emulator target, use the local target")

// wire refuses the emulator target: the DSN and the keys come from Secret
// Manager and KMS, which have no emulator here.
func wire(
	context.Context, *telemetry.Telemetry, func(string) string, int,
) (write.PrivatePorts, func(), error) {
	return write.PrivatePorts{}, nil, fmt.Errorf("%w: %w", errNoEmulatorTarget, data.ErrInvalid)
}
