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
	actionsDefaultLimit = 50
	actionsDirName      = "moderation_actions"
	actionsLockName     = ".actions.lock"
)

// Actions is the filesystem implementation of write.ModActions. Each moderator
// action is one JSON file at moderation_actions/<id>.json, under the same data
// root as Store. Writes take the exclusive lock <root>/.actions.lock and
// replace the file atomically; reads take no lock.
type Actions struct {
	root string
}

var _ write.ModActions = (*Actions)(nil)

// NewActions validates cfg, creates the moderation actions directory when
// missing, and returns an Actions. It touches only the data root.
func NewActions(cfg Config) (*Actions, error) {
	root, err := fsutil.OpenRoot(cfg.Root)
	if err != nil {
		return nil, fmt.Errorf("fsflags: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(root, actionsDirName), dirMode); err != nil {
		return nil, fmt.Errorf("fsflags: %w", fsutil.MapErr("open moderation actions directory", err))
	}
	return &Actions{root: root}, nil
}

// Record stores a moderator action. data.ErrInvalid for an action that fails
// Validate or has an id that is not a plain file name; data.ErrConflict if the
// id exists.
func (a *Actions) Record(ctx context.Context, act write.ModAction) error {
	if err := ctxErr(ctx, "record moderator action"); err != nil {
		return err
	}
	if err := act.Validate(); err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	if err := checkID(act.ID); err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	unlock, err := a.lock()
	if err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	defer unlock()
	_, statErr := os.Stat(a.actionPath(act.ID))
	switch {
	case statErr == nil:
		return fmt.Errorf("moderator action %q: %w", act.ID, data.ErrConflict)
	case !errors.Is(statErr, os.ErrNotExist):
		return fmt.Errorf("record moderator action: %w", mapErr("check moderator action", statErr))
	}
	if err := a.write(act); err != nil {
		return fmt.Errorf("record moderator action: %w", err)
	}
	return nil
}

// Get returns a moderator action; data.ErrNotFound if none.
func (a *Actions) Get(ctx context.Context, id string) (write.ModAction, error) {
	if err := ctxErr(ctx, "get moderator action"); err != nil {
		return write.ModAction{}, err
	}
	if err := checkID(id); err != nil {
		return write.ModAction{}, fmt.Errorf("get moderator action: %w", err)
	}
	act, err := a.readAction(a.actionPath(id))
	if err != nil {
		return write.ModAction{}, fmt.Errorf("get moderator action: %w", err)
	}
	return act, nil
}

// MarkUndone sets the undo time of a moderator action. data.ErrNotFound if
// none; data.ErrConflict if it is already undone; data.ErrInvalid for an id
// that is not a plain file name.
func (a *Actions) MarkUndone(ctx context.Context, id string, at time.Time) error {
	if err := ctxErr(ctx, "mark moderator action undone"); err != nil {
		return err
	}
	if err := checkID(id); err != nil {
		return fmt.Errorf("mark moderator action undone: %w", err)
	}
	unlock, err := a.lock()
	if err != nil {
		return fmt.Errorf("mark moderator action undone: %w", err)
	}
	defer unlock()
	act, err := a.readAction(a.actionPath(id))
	if err != nil {
		return fmt.Errorf("mark moderator action undone: %w", err)
	}
	if !act.UndoneAt.IsZero() {
		return fmt.Errorf("moderator action %q: %w", id, data.ErrConflict)
	}
	act.UndoneAt = at
	if err := a.write(act); err != nil {
		return fmt.Errorf("mark moderator action undone: %w", err)
	}
	return nil
}

// ListByActor returns the actor's moderator actions, newest first (At, then id,
// both descending), at most limit of them. Limit zero or negative means 50.
// The result is an empty slice when the actor has none.
func (a *Actions) ListByActor(
	ctx context.Context, actor data.Keyed, limit int,
) ([]write.ModAction, error) {
	if err := ctxErr(ctx, "list moderator actions"); err != nil {
		return nil, err
	}
	all, err := a.all()
	if err != nil {
		return nil, fmt.Errorf("list moderator actions: %w", err)
	}
	if limit <= 0 {
		limit = actionsDefaultLimit
	}
	want := actor.String()
	out := []write.ModAction{}
	for _, act := range all {
		if act.ActorKey.String() == want {
			out = append(out, act)
		}
	}
	slices.SortFunc(out, compareActionsNewestFirst)
	return out[:min(limit, len(out))], nil
}

// compareActionsNewestFirst orders actions by At, then by id, both descending.
func compareActionsNewestFirst(x, y write.ModAction) int {
	return cmp.Or(y.At.Compare(x.At), cmp.Compare(y.ID, x.ID))
}

// actionPath returns the file of action id. The caller has checked id.
func (a *Actions) actionPath(id string) string {
	return filepath.Join(a.root, actionsDirName, id+ext)
}

// readAction decodes the action file at path; a missing file is data.ErrNotFound.
func (a *Actions) readAction(path string) (write.ModAction, error) {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return write.ModAction{}, mapErr("read moderator action", err)
	}
	var act write.ModAction
	if err := json.Unmarshal(b, &act); err != nil {
		return write.ModAction{}, fmt.Errorf("read moderator action %s: decode: %w: %w", path, data.ErrUnavailable, err)
	}
	return act, nil
}

// all reads every moderator action in the directory; a missing directory is
// empty. Temporary files and non-action entries are skipped.
func (a *Actions) all() ([]write.ModAction, error) {
	dir := filepath.Join(a.root, actionsDirName)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []write.ModAction{}, nil
	}
	if err != nil {
		return nil, mapErr("list moderator actions", err)
	}
	var out []write.ModAction
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ext) || strings.HasPrefix(n, fsutil.TempPrefix) {
			continue
		}
		act, err := a.readAction(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		out = append(out, act)
	}
	return out, nil
}

// write replaces the action file atomically. The caller holds the lock.
func (a *Actions) write(act write.ModAction) error {
	b, err := json.Marshal(act)
	if err != nil {
		return fmt.Errorf("moderator action %q: encode: %w: %w", act.ID, data.ErrInvalid, err)
	}
	if err := fsutil.Replace(a.actionPath(act.ID), b); err != nil {
		return fmt.Errorf("moderator action %q: %w", act.ID, err)
	}
	return nil
}

// lock takes the exclusive moderation actions lock; the returned func releases it.
func (a *Actions) lock() (func(), error) {
	unlock, err := fsutil.Lock(filepath.Join(a.root, actionsLockName))
	if err != nil {
		return nil, fmt.Errorf("lock moderator actions: %w", err)
	}
	return unlock, nil
}
