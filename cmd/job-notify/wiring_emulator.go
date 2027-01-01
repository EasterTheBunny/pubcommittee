//go:build emulator

package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/notify"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// errNoEmulatorTarget: secrets and keys come from Secret Manager and KMS, which have no emulator.
var errNoEmulatorTarget = errors.New("job-notify has no emulator target, use the local target")

// wire refuses the emulator target: the DSN, the VAPID key, and the keys come
// from Secret Manager and KMS, which have no emulator here.
func wire(context.Context, *telemetry.Telemetry, func(string) string) (notify.Deps, func(), error) {
	return notify.Deps{}, nil, fmt.Errorf("%w: %w", errNoEmulatorTarget, data.ErrInvalid)
}
