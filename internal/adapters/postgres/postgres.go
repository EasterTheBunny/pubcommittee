// Package postgres implements the private SQL ports of internal/data/write
// (accounts, identities, sessions, roles, signals, request reasons, my
// signals, push subscriptions, notify state, snapshots, flags, and moderator actions) on PostgreSQL
// through pgx. Only write-api, job-batcher, and job-notify link it; read-api
// never does (test/ci/deps.sh). Schema changes are migrations in
// migrations/, applied by DB.Migrate (see AGENTS.md).
package postgres

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// PostgreSQL error codes the adapter maps (SQLSTATE).
const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
	codeCheckViolation      = "23514"
	codeNotNullViolation    = "23502"
	codeDeadlock            = "40P01"
	codeSerialization       = "40001"
	// codeConnectionClass is the class prefix of connection exceptions.
	codeConnectionClass = "08"
	// codeAdminShutdownClass is the class prefix of operator interventions.
	codeAdminShutdownClass = "57"
)

// defaultLimit is the page size when Page.Limit is zero.
const defaultLimit = 50

// Config configures DB.
type Config struct {
	// DSN is the connection string. Required. Credentials come from the
	// platform (a secret or workload identity), never a checked-in file.
	DSN string
	// Schema, when set, becomes the search_path, so tests get one schema each.
	Schema string
	// MaxConns caps the pool; zero means the pgx default.
	MaxConns int32
}

// DB is a pool of connections. Close it when done.
type DB struct {
	pool *pgxpool.Pool
}

// Open validates cfg and creates the pool. It makes no network call:
// connections open on first use.
func Open(ctx context.Context, cfg Config) (*DB, error) {
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, fmt.Errorf("postgres: empty DSN: %w", data.ErrInvalid)
	}
	pc, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse DSN: %w", data.ErrInvalid)
	}
	if cfg.MaxConns > 0 {
		pc.MaxConns = cfg.MaxConns
	}
	if cfg.Schema != "" {
		pc.ConnConfig.RuntimeParams["search_path"] = cfg.Schema
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("postgres: open pool: %w", mapErr(err))
	}
	return &DB{pool: pool}, nil
}

// Close releases the pool.
func (d *DB) Close() { d.pool.Close() }

// Ping checks that the database answers.
func (d *DB) Ping(ctx context.Context) error {
	if err := d.pool.Ping(ctx); err != nil {
		return fmt.Errorf("postgres: ping: %w", mapErr(err))
	}
	return nil
}

// querier is what both the pool and a transaction offer.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// inTx runs fn in a transaction, committing if fn returns nil.
func (d *DB) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return mapErr(err)
	}
	return nil
}

// lockKey takes a transaction-scoped advisory lock named by s, so a
// read-modify-write on one logical row is serial. Call it first in the transaction.
func lockKey(ctx context.Context, tx pgx.Tx, s string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, s); err != nil {
		return mapErr(err)
	}
	return nil
}

// typedErrs are the errors of package data that pass through mapErr unchanged.
func typedErrs() []error {
	return []error{data.ErrNotFound, data.ErrConflict, data.ErrUnavailable, data.ErrRateLimited, data.ErrInvalid}
}

// errUnmapped is an error of the database no typed error covers.
var errUnmapped = errors.New("postgres error")

// mapErr wraps a driver error in the typed errors of package data. Already
// typed errors and nil pass through. Callers add context with fmt.Errorf("op: %w", mapErr(err)).
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	for _, typed := range typedErrs() {
		if errors.Is(err, typed) {
			return err
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %w", data.ErrNotFound, err)
	}
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		return mapPgErr(pe)
	}
	// Anything else that reached here is a connection or context failure.
	return fmt.Errorf("%w: %w", data.ErrUnavailable, err)
}

// mapPgErr maps a server error by its SQLSTATE.
func mapPgErr(pe *pgconn.PgError) error {
	switch {
	case pe.Code == codeUniqueViolation:
		return fmt.Errorf("%w: %s", data.ErrConflict, pe.ConstraintName)
	case pe.Code == codeForeignKeyViolation:
		return fmt.Errorf("%w: %s", data.ErrNotFound, pe.ConstraintName)
	case pe.Code == codeCheckViolation || pe.Code == codeNotNullViolation:
		return fmt.Errorf("%w: %s", data.ErrInvalid, pe.ConstraintName)
	case pe.Code == codeDeadlock || pe.Code == codeSerialization:
		return fmt.Errorf("%w: %s", data.ErrConflict, pe.Message)
	case strings.HasPrefix(pe.Code, codeConnectionClass) || strings.HasPrefix(pe.Code, codeAdminShutdownClass):
		return fmt.Errorf("%w: %s", data.ErrUnavailable, pe.Message)
	}
	return fmt.Errorf("%w: %s: %s", errUnmapped, pe.Code, pe.Message)
}

// day returns t as the UTC calendar day, the form a date column takes.
func day(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// keyedParts splits a Keyed into the hex and version columns.
func keyedParts(k data.Keyed) (string, int) { return k.Hex, k.Version }

// keyedOf joins the hex and version columns into a Keyed.
func keyedOf(hex string, version int) data.Keyed { return data.Keyed{Version: version, Hex: hex} }

// pageLimit returns the page size p asks for.
func pageLimit(p data.Page) int {
	if p.Limit <= 0 {
		return defaultLimit
	}
	return p.Limit
}

// encodeCursor returns an opaque cursor naming the last row of a page by its
// sort key parts. Cursors are keyed by value, never by offset, so a row added
// meanwhile cannot shift a page.
func encodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "\x1f")))
}

// decodeCursor returns the single part of a cursor; the empty cursor yields nil
// and ok false. A malformed cursor is data.ErrInvalid.
func decodeCursor(c string) (parts []string, ok bool, err error) {
	if c == "" {
		return nil, false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, false, fmt.Errorf("cursor %q: %w", c, data.ErrInvalid)
	}
	parts = strings.Split(string(raw), "\x1f")
	if len(parts) != 1 {
		return nil, false, fmt.Errorf("cursor %q: %w", c, data.ErrInvalid)
	}
	return parts, true, nil
}

// itemRef builds an ItemRef from its two columns.
func itemRef(kind, id string) data.ItemRef { return data.ItemRef{Kind: data.ItemKind(kind), ID: id} }
