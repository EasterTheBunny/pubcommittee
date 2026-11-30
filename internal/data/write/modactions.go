package write

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// ModActionKind is what a moderator did (M2-24).
type ModActionKind string

// Moderator action kinds.
const (
	ModRemoval    ModActionKind = "removal"
	ModSuspension ModActionKind = "suspension"
	ModDismissal  ModActionKind = "dismissal"
	// ModStewardNote is not a moderator action: it keeps who wrote a steward note (under the log entry's id), so
	// a steward cannot flag their own note (M2-25). It is never listed as a moderator's own action.
	ModStewardNote ModActionKind = "steward-note"
)

// ModAction is one moderator action kept privately, so the moderator can see their own history and undo an
// action inside its window. The actor is stored only as HMAC(k_author, account id); the public log carries
// the day and the public role id, never the exact time or an account. At is the exact time, which the undo
// windows (24 hours, 7 days, 6 months) need.
type ModAction struct {
	ID       string        `json:"id"`
	ActorKey data.Keyed    `json:"actor_key"`
	Kind     ModActionKind `json:"kind"`
	Target   string        `json:"target"` // "comment/<id>", "thread/<id>", or "suggestion/<id>"
	Rule     string        `json:"rule"`
	At       time.Time     `json:"at"`
	// UndoneAt is the time the action was undone; zero while it stands.
	UndoneAt time.Time `json:"undone_at,omitzero"`
}

// Validate reports ErrInvalid for an empty field or an unknown kind.
func (a ModAction) Validate() error {
	if a.ID == "" || a.ActorKey.IsZero() || a.Target == "" || a.Rule == "" || a.At.IsZero() {
		return fmt.Errorf("moderator action %q: %w", a.ID, data.ErrInvalid)
	}
	switch a.Kind {
	case ModRemoval, ModSuspension, ModDismissal, ModStewardNote:
		return nil
	}
	return fmt.Errorf("moderator action %q kind %q: %w", a.ID, a.Kind, data.ErrInvalid)
}

// ModActions stores a moderator's own action history.
type ModActions interface {
	// Record stores an action; ErrInvalid if it fails Validate, ErrConflict if the id exists.
	Record(ctx context.Context, a ModAction) error
	// Get returns an action; ErrNotFound if none.
	Get(ctx context.Context, id string) (ModAction, error)
	// MarkUndone sets UndoneAt; ErrNotFound if none, ErrConflict if it is already undone.
	MarkUndone(ctx context.Context, id string, at time.Time) error
	// ListByActor returns the actor's actions, newest first (At, then id, descending), at most limit of them
	// (50 when limit is zero or less).
	ListByActor(ctx context.Context, actor data.Keyed, limit int) ([]ModAction, error)
}
