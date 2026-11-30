package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// maxFlagLimit is the largest page of flags, as in the local adapter.
const maxFlagLimit = 100

// Flags is the private store of flags for moderators (M2-28). It implements
// write.Flags. Flags hold the reporter only as a keyed hash, so they stay out
// of the store read-api can read.
type Flags struct{ db *DB }

var _ write.Flags = (*Flags)(nil)

// NewFlags returns the flag store of db.
func NewFlags(db *DB) *Flags { return &Flags{db: db} }

// createFlagSQL stores a flag; the primary key and the one-per-reporter-and-
// target constraint both map to ErrConflict.
const createFlagSQL = `INSERT INTO flags (id, reporter_key, reporter_key_ver, target, rule, day, state)
VALUES ($1, $2, $3, $4, $5, $6, $7)`

// Create stores a flag; ErrInvalid if it fails Validate, ErrConflict if the id
// exists or the reporter already flagged the target.
func (f *Flags) Create(ctx context.Context, fl write.Flag) error {
	if err := fl.Validate(); err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	hex, ver := keyedParts(fl.ReporterKey)
	if _, err := f.db.pool.Exec(ctx, createFlagSQL,
		fl.ID, hex, ver, fl.Target, fl.Rule, day(fl.Day), string(fl.State)); err != nil {
		return fmt.Errorf("create flag: %w", mapErr(err))
	}
	return nil
}

// flagColumns are the columns scanFlag reads.
const flagColumns = `id, reporter_key, reporter_key_ver, target, rule, day, state`

// getFlagSQL reads one flag.
const getFlagSQL = `SELECT ` + flagColumns + ` FROM flags WHERE id = $1`

// Get returns a flag; ErrNotFound if none.
func (f *Flags) Get(ctx context.Context, id string) (write.Flag, error) {
	fl, err := scanFlag(f.db.pool.QueryRow(ctx, getFlagSQL, id))
	if err != nil {
		return write.Flag{}, fmt.Errorf("get flag %q: %w", id, mapErr(err))
	}
	return fl, nil
}

// scanFlag reads one flag row.
func scanFlag(s scanner) (write.Flag, error) {
	var (
		fl         write.Flag
		hex, state string
		ver        int
		d          time.Time
	)
	if err := s.Scan(&fl.ID, &hex, &ver, &fl.Target, &fl.Rule, &d, &state); err != nil {
		return write.Flag{}, fmt.Errorf("scan flag: %w", err)
	}
	fl.ReporterKey = keyedOf(hex, ver)
	fl.Day = day(d)
	fl.State = write.FlagState(state)
	return fl, nil
}

// setFlagStateSQL resolves a flag.
const setFlagStateSQL = `UPDATE flags SET state = $2 WHERE id = $1`

// SetState resolves a flag; ErrInvalid for an unknown state, ErrNotFound if none.
func (f *Flags) SetState(ctx context.Context, id string, s write.FlagState) error {
	if !knownFlagState(s) {
		return fmt.Errorf("flag %q state %q: %w", id, s, data.ErrInvalid)
	}
	tag, err := f.db.pool.Exec(ctx, setFlagStateSQL, id, string(s))
	if err != nil {
		return fmt.Errorf("set flag state: %w", mapErr(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("flag %q: %w", id, data.ErrNotFound)
	}
	return nil
}

// knownFlagState reports whether s is a flag state.
func knownFlagState(s write.FlagState) bool {
	switch s {
	case write.FlagOpen, write.FlagUpheld, write.FlagDismissed:
		return true
	}
	return false
}

// listFlagsSQL pages the flags in a state by (day, id). The cursor names the
// last id of the previous page; its day is read from the row. The cursor
// clause is skipped on the first page (hasCursor false).
const listFlagsSQL = `SELECT ` + flagColumns + ` FROM flags
WHERE state = $1
  AND (NOT $2 OR (day, id COLLATE "C") > (SELECT day, id COLLATE "C" FROM flags WHERE id = $3))
ORDER BY day, id COLLATE "C" LIMIT $4`

// ListByState pages through flags in a state, oldest day first, then by id.
// A malformed cursor is ErrInvalid. The largest page is 100.
func (f *Flags) ListByState(ctx context.Context, s write.FlagState, p data.Page) (data.Paged[write.Flag], error) {
	if !knownFlagState(s) {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags state %q: %w", s, data.ErrInvalid)
	}
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags: %w", mapErr(err))
	}
	limit := min(pageLimit(p), maxFlagLimit)
	flags, err := queryAll(ctx, f.db.pool, scanFlag, listFlagsSQL, string(s), hasCursor, after, limit+1)
	if err != nil {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags: %w", mapErr(err))
	}
	return keysetPage(flags, limit, func(fl write.Flag) string { return fl.ID }), nil
}

// ModActions is the private store of a moderator's own action history
// (M2-28). It implements write.ModActions.
type ModActions struct{ db *DB }

var _ write.ModActions = (*ModActions)(nil)

// NewModActions returns the moderator action store of db.
func NewModActions(db *DB) *ModActions { return &ModActions{db: db} }

// recordModActionSQL stores an action.
const recordModActionSQL = `INSERT INTO mod_actions (id, actor_key, actor_key_ver, kind, target, rule, at, undone_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

// Record stores an action; ErrInvalid if it fails Validate, ErrConflict if the id exists.
func (m *ModActions) Record(ctx context.Context, a write.ModAction) error {
	if err := a.Validate(); err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	hex, ver := keyedParts(a.ActorKey)
	var undone *time.Time
	if !a.UndoneAt.IsZero() {
		u := a.UndoneAt.UTC()
		undone = &u
	}
	if _, err := m.db.pool.Exec(ctx, recordModActionSQL,
		a.ID, hex, ver, string(a.Kind), a.Target, a.Rule, a.At.UTC(), undone); err != nil {
		return fmt.Errorf("record moderator action: %w", mapErr(err))
	}
	return nil
}

// modActionColumns are the columns scanModAction reads.
const modActionColumns = `id, actor_key, actor_key_ver, kind, target, rule, at, undone_at`

// getModActionSQL reads one action.
const getModActionSQL = `SELECT ` + modActionColumns + ` FROM mod_actions WHERE id = $1`

// Get returns an action; ErrNotFound if none.
func (m *ModActions) Get(ctx context.Context, id string) (write.ModAction, error) {
	a, err := scanModAction(m.db.pool.QueryRow(ctx, getModActionSQL, id))
	if err != nil {
		return write.ModAction{}, fmt.Errorf("get moderator action %q: %w", id, mapErr(err))
	}
	return a, nil
}

// scanModAction reads one action row.
func scanModAction(s scanner) (write.ModAction, error) {
	var (
		a    write.ModAction
		hex  string
		kind string
		ver  int
		undo *time.Time
	)
	if err := s.Scan(&a.ID, &hex, &ver, &kind, &a.Target, &a.Rule, &a.At, &undo); err != nil {
		return write.ModAction{}, fmt.Errorf("scan moderator action: %w", err)
	}
	a.ActorKey = keyedOf(hex, ver)
	a.Kind = write.ModActionKind(kind)
	a.At = a.At.UTC()
	if undo != nil {
		a.UndoneAt = undo.UTC()
	}
	return a, nil
}

// markUndoneSQL sets the undo time once: a row already undone does not match.
const markUndoneSQL = `UPDATE mod_actions SET undone_at = $2 WHERE id = $1 AND undone_at IS NULL`

// existsModActionSQL tells a missing action from an undone one.
const existsModActionSQL = `SELECT EXISTS (SELECT 1 FROM mod_actions WHERE id = $1)`

// MarkUndone sets UndoneAt; ErrNotFound if none, ErrConflict if already undone.
func (m *ModActions) MarkUndone(ctx context.Context, id string, at time.Time) error {
	tag, err := m.db.pool.Exec(ctx, markUndoneSQL, id, at.UTC())
	if err != nil {
		return fmt.Errorf("mark moderator action undone: %w", mapErr(err))
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := m.db.pool.QueryRow(ctx, existsModActionSQL, id).Scan(&exists); err != nil {
		return fmt.Errorf("mark moderator action undone: %w", mapErr(err))
	}
	if !exists {
		return fmt.Errorf("moderator action %q: %w", id, data.ErrNotFound)
	}
	return fmt.Errorf("moderator action %q: %w", id, data.ErrConflict)
}

// listModActionsSQL returns the actor's actions, newest first.
const listModActionsSQL = `SELECT ` + modActionColumns + ` FROM mod_actions
WHERE actor_key = $1 AND actor_key_ver = $2
ORDER BY at DESC, id COLLATE "C" DESC LIMIT $3`

// ListByActor returns the actor's actions, newest first, at most limit of them
// (50 when limit is zero or less). The result is empty, not nil, for none.
func (m *ModActions) ListByActor(ctx context.Context, actor data.Keyed, limit int) ([]write.ModAction, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	hex, ver := keyedParts(actor)
	out, err := queryAll(ctx, m.db.pool, scanModAction, listModActionsSQL, hex, ver, limit)
	if err != nil {
		return nil, fmt.Errorf("list moderator actions: %w", mapErr(err))
	}
	if out == nil {
		out = []write.ModAction{}
	}
	return out, nil
}
