//go:build memory

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fakenotify"
	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/notify"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

const memorySecretBytes = 32

// wire builds the job on empty stores in process memory and a notifier that
// records messages and sends none. Nothing persists, so a run only shows
// what a notification run would do.
func wire(_ context.Context, _ *telemetry.Telemetry, _ func(string) string) (notify.Deps, func(), error) {
	secret := make([]byte, memorySecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return notify.Deps{}, nil, fmt.Errorf("key secret: %w", err)
	}
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(hex.EncodeToString(secret))})
	if err != nil {
		return notify.Deps{}, nil, fmt.Errorf("keys: %w", err)
	}
	store := memory.New()
	deps := notify.Deps{
		Ports:     write.BatchPorts{PrivatePorts: memwrite.NewPrivatePorts(keys), Feed: store},
		Reviews:   store,
		FeedStore: store,
		Notifier:  fakenotify.New(),
	}
	return deps, func() {}, nil
}

// errLocalOnly is returned by --init-vapid outside the local target.
var errLocalOnly = errors.New("--init-vapid is for the local target only")

// initVAPID is for the local target only.
func initVAPID(string, io.Writer) error { return errLocalOnly }
