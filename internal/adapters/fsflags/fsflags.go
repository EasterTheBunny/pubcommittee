// Package fsflags implements write.Flags on a local data root, so moderation
// flags survive a restart of write-api's local stack. Each flag is one JSON
// file at moderation_flags/<id>.json. It is for local runs and tests only and
// must never be imported by a gcp build.
//
// Writes take one exclusive lock file (<root>/.flags.lock) and replace the
// flag file atomically. Reads list the directory and decode each flag; they
// take no lock, because a replaced file is always whole.
package fsflags

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fsutil"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	defaultLimit = 50
	maxLimit     = 100
	dirName      = "moderation_flags"
	lockName     = ".flags.lock"
	ext          = ".json"
	dirMode      = 0o750
	// cursorSep separates the day from the id in a cursor. RFC 3339 text has
	// no "|", so the first "|" always ends the day.
	cursorSep = "|"
)

// Config configures a Store.
type Config struct {
	// Root is the data root; it is created when missing.
	Root string
}

// Store is the filesystem implementation of write.Flags.
type Store struct {
	root string
}

var _ write.Flags = (*Store)(nil)

// New validates cfg, creates the flags directory when missing, and returns a
// Store. It touches only the data root.
func New(cfg Config) (*Store, error) {
	root, err := fsutil.OpenRoot(cfg.Root)
	if err != nil {
		return nil, fmt.Errorf("fsflags: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(root, dirName), dirMode); err != nil {
		return nil, fmt.Errorf("fsflags: %w", fsutil.MapErr("open flags directory", err))
	}
	return &Store{root: root}, nil
}

// Create stores a flag. data.ErrInvalid for a flag that fails Validate or has
// an id that is not a plain file name; data.ErrConflict if the id exists, or
// if the same reporter already flagged the same target.
func (s *Store) Create(ctx context.Context, f write.Flag) error {
	if err := ctxErr(ctx, "create flag"); err != nil {
		return err
	}
	if err := f.Validate(); err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	if err := checkID(f.ID); err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	defer unlock()
	if err := s.checkUnique(f); err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	if err := s.write(f); err != nil {
		return fmt.Errorf("create flag: %w", err)
	}
	return nil
}

// Get returns a flag; data.ErrNotFound if none.
func (s *Store) Get(ctx context.Context, id string) (write.Flag, error) {
	if err := ctxErr(ctx, "get flag"); err != nil {
		return write.Flag{}, err
	}
	if err := checkID(id); err != nil {
		return write.Flag{}, fmt.Errorf("get flag: %w", err)
	}
	f, err := s.readFlag(s.flagPath(id))
	if err != nil {
		return write.Flag{}, fmt.Errorf("get flag: %w", err)
	}
	return f, nil
}

// SetState resolves a flag. data.ErrInvalid for a state other than open,
// upheld, or dismissed, or for an id that is not a plain file name;
// data.ErrNotFound if none.
func (s *Store) SetState(ctx context.Context, id string, st write.FlagState) error {
	if err := ctxErr(ctx, "set flag state"); err != nil {
		return err
	}
	if err := checkID(id); err != nil {
		return fmt.Errorf("set flag state: %w", err)
	}
	if !knownFlagState(st) {
		return fmt.Errorf("flag %q state %q: %w", id, st, data.ErrInvalid)
	}
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("set flag state: %w", err)
	}
	defer unlock()
	f, err := s.readFlag(s.flagPath(id))
	if err != nil {
		return fmt.Errorf("set flag state: %w", err)
	}
	f.State = st
	if err := s.write(f); err != nil {
		return fmt.Errorf("set flag state: %w", err)
	}
	return nil
}

// ListByState pages through the flags in state, oldest day first, then by id.
// The cursor is "<RFC 3339 day>|<id>" of the last item of the previous page;
// data.ErrInvalid for any other non-empty cursor. Limit zero or negative
// means 50, and the largest limit is 100.
func (s *Store) ListByState(
	ctx context.Context, st write.FlagState, p data.Page,
) (data.Paged[write.Flag], error) {
	if err := ctxErr(ctx, "list flags"); err != nil {
		return data.Paged[write.Flag]{}, err
	}
	if !knownFlagState(st) {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags state %q: %w", st, data.ErrInvalid)
	}
	after, hasAfter, err := parseCursor(p.Cursor)
	if err != nil {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags: %w", err)
	}
	all, err := s.all()
	if err != nil {
		return data.Paged[write.Flag]{}, fmt.Errorf("list flags: %w", err)
	}
	return page(all, st, after, hasAfter, p.Limit), nil
}

// page returns the flags in state that sort after the cursor (when hasAfter
// is set), in (Day, id) order, at most limit of them. Next is the cursor of
// the last item when more remain.
func page(all []write.Flag, st write.FlagState, after cursor, hasAfter bool, limit int) data.Paged[write.Flag] {
	var match []write.Flag
	for _, f := range all {
		if f.State != st {
			continue
		}
		if hasAfter && compareFlagsByDay(f, after.flag()) <= 0 {
			continue
		}
		match = append(match, f)
	}
	slices.SortFunc(match, compareFlagsByDay)
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	n := min(limit, len(match))
	out := data.Paged[write.Flag]{Items: match[:n]}
	if n < len(match) {
		out.Next = encodeCursor(match[n-1])
	}
	return out
}

// cursor is a decoded position in the (Day, id) order.
type cursor struct {
	day time.Time
	id  string
}

// flag returns a flag with only the fields the comparison reads.
func (c cursor) flag() write.Flag {
	return write.Flag{Day: c.day, ID: c.id}
}

// parseCursor decodes a cursor. An empty cursor is the first page: it returns
// ok false and no error.
func parseCursor(s string) (c cursor, ok bool, err error) {
	if s == "" {
		return cursor{}, false, nil
	}
	day, id, found := strings.Cut(s, cursorSep)
	if !found || id == "" {
		return cursor{}, false, fmt.Errorf("cursor %q: %w", s, data.ErrInvalid)
	}
	t, err := time.Parse(time.RFC3339Nano, day)
	if err != nil {
		return cursor{}, false, fmt.Errorf("cursor %q: %w", s, data.ErrInvalid)
	}
	return cursor{day: t, id: id}, true, nil
}

// encodeCursor returns the cursor that resumes after f.
func encodeCursor(f write.Flag) string {
	return f.Day.Format(time.RFC3339Nano) + cursorSep + f.ID
}

// knownFlagState reports whether st is one of the flag states.
func knownFlagState(st write.FlagState) bool {
	switch st {
	case write.FlagOpen, write.FlagUpheld, write.FlagDismissed:
		return true
	default:
		return false
	}
}

// compareFlagsByDay orders flags by Day, then by id.
func compareFlagsByDay(a, b write.Flag) int {
	return cmp.Or(a.Day.Compare(b.Day), cmp.Compare(a.ID, b.ID))
}

// checkID returns data.ErrInvalid unless id is a plain file name: a valid
// relative path with one segment and no separator.
func checkID(id string) error {
	if err := fsutil.CleanRel(id); err != nil {
		return fmt.Errorf("flag id %q: %w", id, data.ErrInvalid)
	}
	if strings.Contains(id, "/") {
		return fmt.Errorf("flag id %q: %w", id, data.ErrInvalid)
	}
	return nil
}

// flagPath returns the file of flag id. The caller has checked id.
func (s *Store) flagPath(id string) string {
	return filepath.Join(s.root, dirName, id+ext)
}

// readFlag decodes the flag file at path; a missing file is data.ErrNotFound.
func (s *Store) readFlag(path string) (write.Flag, error) {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return write.Flag{}, mapErr("read flag", err)
	}
	var f write.Flag
	if err := json.Unmarshal(b, &f); err != nil {
		return write.Flag{}, fmt.Errorf("read flag %s: decode: %w: %w", path, data.ErrUnavailable, err)
	}
	return f, nil
}

// all reads every flag in the directory; a missing directory is empty.
// Temporary files and non-flag entries are skipped.
func (s *Store) all() ([]write.Flag, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, dirName))
	if errors.Is(err, os.ErrNotExist) {
		return []write.Flag{}, nil
	}
	if err != nil {
		return nil, mapErr("list flags", err)
	}
	var out []write.Flag
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ext) || strings.HasPrefix(n, fsutil.TempPrefix) {
			continue
		}
		f, err := s.readFlag(filepath.Join(s.root, dirName, n))
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// checkUnique returns data.ErrConflict if f.ID exists, or if another flag has
// the same reporter and target. The caller holds the lock.
func (s *Store) checkUnique(f write.Flag) error {
	all, err := s.all()
	if err != nil {
		return err
	}
	reporter := f.ReporterKey.String()
	for _, other := range all {
		if other.ID == f.ID {
			return fmt.Errorf("flag %q: %w", f.ID, data.ErrConflict)
		}
		if other.ReporterKey.String() == reporter && other.Target == f.Target {
			return fmt.Errorf("flag %q target %q: %w", f.ID, f.Target, data.ErrConflict)
		}
	}
	return nil
}

// write replaces the flag file atomically. The caller holds the lock.
func (s *Store) write(f write.Flag) error {
	b, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("flag %q: encode: %w: %w", f.ID, data.ErrInvalid, err)
	}
	if err := fsutil.Replace(s.flagPath(f.ID), b); err != nil {
		return fmt.Errorf("flag %q: %w", f.ID, err)
	}
	return nil
}

// lock takes the exclusive flags lock; the returned func releases it.
func (s *Store) lock() (func(), error) {
	unlock, err := fsutil.Lock(filepath.Join(s.root, lockName))
	if err != nil {
		return nil, fmt.Errorf("lock flags: %w", err)
	}
	return unlock, nil
}

// mapErr wraps fsutil.MapErr so the typed data error stays visible to callers.
func mapErr(op string, err error) error {
	return fmt.Errorf("%w", fsutil.MapErr(op, err))
}

// ctxErr returns the context error, wrapped with op, if ctx is done.
func ctxErr(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}
