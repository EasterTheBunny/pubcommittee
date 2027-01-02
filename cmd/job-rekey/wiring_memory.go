//go:build memory

package main

import (
	"context"
	"crypto/rand"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

const memorySecretBytes = 32

// wire builds the job on empty stores in process memory. Nothing persists, so
// a run only shows the report.
func wire(
	_ context.Context, _ *telemetry.Telemetry, _ func(string) string, version int,
) (write.PrivatePorts, func(), error) {
	secret := make([]byte, memorySecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return write.PrivatePorts{}, nil, fmt.Errorf("key secret: %w", err)
	}
	keys, err := localkeys.New(localkeys.Config{Secret: secret, Version: version})
	if err != nil {
		return write.PrivatePorts{}, nil, fmt.Errorf("keys: %w", err)
	}
	return memwrite.NewPrivatePorts(keys), func() {}, nil
}
