//go:build memory

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/adapters/webpush"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

const memorySecretBytes = 32

// wire builds write-api from process memory with a random key secret and the
// stand-in provider. Nothing persists, and every restart signs everyone out.
func wire(_ context.Context, tel *telemetry.Telemetry, getenv func(string) string) (wired, error) {
	cfg, err := baseConfig(getenv, defaultInvites)
	if err != nil {
		return wired{}, err
	}
	secret := make([]byte, memorySecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return wired{}, fmt.Errorf("key secret: %w", err)
	}
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(hex.EncodeToString(secret))})
	if err != nil {
		return wired{}, fmt.Errorf("keys: %w", err)
	}
	var mount func(*http.ServeMux)
	cfg.Providers, mount, err = standin(cfg.PublicURL)
	if err != nil {
		return wired{}, err
	}
	ports := writeports.WrapPrivate(tel.Instruments, "memwrite", memwrite.NewPrivatePorts(keys))
	// Review items live in this process only (read-api's memory target is another process).
	store := memory.New()
	items, _, _ := writeports.WrapReviewPorts(tel.Instruments, "memory", store, nil, nil)
	review := &writeapi.ReviewPorts{Items: items, Reader: store, Text: store, Docs: store}
	// Flags and the public log live in this process too.
	mod := &writeapi.ModerationPorts{Flags: memwrite.NewFlags(), Log: store, Actions: memwrite.NewModActions()}
	// The feed lives in this process too; the VAPID key is a throwaway one.
	_, vapid, err := webpush.GenerateKey()
	if err != nil {
		return wired{}, fmt.Errorf("vapid key: %w", err)
	}
	notify := &writeapi.NotifyPorts{Feed: store, PublicKey: vapid}
	deps := writeapi.Deps{Ports: ports, Review: review, Moderation: mod, Notify: notify, Config: cfg}
	return wired{Deps: deps, Mount: mount, Close: func() {}}, nil
}
