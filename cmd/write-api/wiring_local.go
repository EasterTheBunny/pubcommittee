//go:build local

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsdocs"
	"github.com/easterthebunny/pubcommittee/internal/adapters/fsflags"
	"github.com/easterthebunny/pubcommittee/internal/adapters/fsobject"
	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// Environment variables of the local target. The values in compose.yaml are
// local-only placeholders, never used outside it.
const (
	envDSN       = "POSTGRES_DSN"
	envLocalKeys = "LOCAL_KEYS_SECRET"
	envDataDir   = "DATA_DIR"
	// envVAPIDPublic names the file holding the development VAPID public
	// key (job-notify --init-vapid writes it). Without it the inbox and push
	// routes are not registered. The private key is never read here.
	envVAPIDPublic = "VAPID_PUBLIC_KEY_FILE"
)

// localMaxConns is the size of the local Postgres connection pool.
const localMaxConns = 8

// wire builds write-api on the local Postgres (migrated at start), the local
// keys, and the stand-in provider.
func wire(ctx context.Context, tel *telemetry.Telemetry, getenv func(string) string) (wired, error) {
	cfg, err := baseConfig(getenv, defaultInvites)
	if err != nil {
		return wired{}, err
	}
	dsn, secret, dir, err := localEnv(getenv)
	if err != nil {
		return wired{}, err
	}
	review, moderation, err := reviewPorts(tel, dir)
	if err != nil {
		return wired{}, err
	}
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(secret)})
	if err != nil {
		return wired{}, fmt.Errorf("keys: %w", err)
	}
	db, err := openDB(ctx, dsn)
	if err != nil {
		return wired{}, err
	}
	var mount func(*http.ServeMux)
	cfg.Providers, mount, err = standin(cfg.PublicURL)
	if err != nil {
		db.Close()
		return wired{}, err
	}
	ports := writeports.WrapPrivate(tel.Instruments, "postgres", postgres.NewPrivatePorts(db, keys))
	notify, err := notifyPorts(dir, getenv(envVAPIDPublic))
	if err != nil && !errors.Is(err, errNoVAPID) {
		db.Close()
		return wired{}, err
	}
	deps := writeapi.Deps{Ports: ports, Review: review, Moderation: moderation, Notify: notify, Config: cfg}
	return wired{Deps: deps, Mount: mount, Close: db.Close}, nil
}

// localEnv reads the required variables of the local target.
func localEnv(getenv func(string) string) (dsn, secret, dir string, err error) {
	dsn, secret, dir = getenv(envDSN), getenv(envLocalKeys), getenv(envDataDir)
	if dsn == "" || secret == "" || dir == "" {
		return "", "", "", fmt.Errorf("%s, %s, and %s are required: %w", envDSN, envLocalKeys, envDataDir, data.ErrInvalid)
	}
	return dsn, secret, dir, nil
}

// openDB opens the local Postgres and migrates it.
func openDB(ctx context.Context, dsn string) (*postgres.DB, error) {
	db, err := postgres.Open(ctx, postgres.Config{DSN: dsn, MaxConns: localMaxConns})
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

// errNoVAPID means no public key file is configured: the inbox and push routes stay off.
var errNoVAPID = errors.New("no VAPID public key file configured")

// notifyPorts reads the change feed from the shared data directory and the
// VAPID public key from its file; an unset file is errNoVAPID.
func notifyPorts(dir, publicKeyFile string) (*writeapi.NotifyPorts, error) {
	if publicKeyFile == "" {
		return nil, errNoVAPID
	}
	pub, err := fs.ReadFile(os.DirFS(filepath.Dir(publicKeyFile)), filepath.Base(publicKeyFile))
	if err != nil {
		return nil, fmt.Errorf("vapid public key: run job-notify --init-vapid first: %w", data.ErrNotFound)
	}
	objects, err := fsobject.New(fsobject.Config{Root: dir})
	if err != nil {
		return nil, fmt.Errorf("objects: %w", err)
	}
	return &writeapi.NotifyPorts{Feed: objects, PublicKey: strings.TrimSpace(string(pub))}, nil
}

// reviewPorts builds the review-item ports on the shared data directory: the
// same directory read-api reads, so what write-api stores read-api serves.
func reviewPorts(tel *telemetry.Telemetry, dir string) (*writeapi.ReviewPorts, *writeapi.ModerationPorts, error) {
	objects, err := fsobject.New(fsobject.Config{Root: dir})
	if err != nil {
		return nil, nil, fmt.Errorf("objects: %w", err)
	}
	docs, err := fsdocs.New(fsdocs.Config{Root: dir})
	if err != nil {
		return nil, nil, fmt.Errorf("docs: %w", err)
	}
	flagStore, err := fsflags.New(fsflags.Config{Root: dir})
	if err != nil {
		return nil, nil, fmt.Errorf("flags: %w", err)
	}
	actions, err := fsflags.NewActions(fsflags.Config{Root: dir})
	if err != nil {
		return nil, nil, fmt.Errorf("moderator actions: %w", err)
	}
	items, flags, _ := writeports.WrapReviewPorts(tel.Instruments, "fsdocs", docs, flagStore, nil)
	return &writeapi.ReviewPorts{Items: items, Reader: docs, Text: objects, Docs: docs},
		&writeapi.ModerationPorts{Flags: flags, Log: docs, Actions: actions}, nil
}
