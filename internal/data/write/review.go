package write

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// ReviewItems writes threads, comments, and suggestions (public documents).
// Reads go through data.ReviewReader. The adapter never sees an account id:
// authorship is the pseudonym and AuthorKey. Moderators and stewards act
// through ReviewCuration.
type ReviewItems interface {
	ReviewAuthoring
	ReviewCuration
}

// ReviewAuthoring is what people's own writes need.
type ReviewAuthoring interface {
	// CreateThread stores a thread and its root comment together; ErrConflict
	// if either id exists, ErrInvalid for a bad anchor or empty body.
	CreateThread(ctx context.Context, t data.Thread, root data.Comment) error
	// AddComment appends a reply; ErrNotFound if the thread does not exist,
	// ErrConflict if the comment id exists.
	AddComment(ctx context.Context, c data.Comment) error
	// SetCommentState changes a comment's moderation state; ErrNotFound if none.
	SetCommentState(ctx context.Context, commentID string, s data.ModerationState) error
	// CreateSuggestion stores a suggestion as revision 1; ErrConflict if the
	// id exists, ErrInvalid for a bad anchor or empty id. An empty
	// replacement is a deletion.
	CreateSuggestion(ctx context.Context, s data.Suggestion) error
	// ReviseSuggestion saves a new revision, which becomes the suggestion's
	// text. rev.Revision must be the latest plus one, else ErrConflict;
	// ErrNotFound if the suggestion does not exist.
	ReviseSuggestion(ctx context.Context, rev data.SuggestionRevision) error
	// SetSuggestionStatus sets the steward status; combinedInto is required
	// (and must name an existing suggestion) for SuggestionCombined, and
	// must be empty otherwise; else ErrInvalid. ErrNotFound if none.
	SetSuggestionStatus(ctx context.Context, id string, s data.SuggestionStatus, combinedInto string) error
	// SetSuggestionState sets the moderation state (visible, removed, or
	// withdrawn); ErrNotFound if none, ErrInvalid for another state.
	SetSuggestionState(ctx context.Context, id string, s data.ModerationState) error
	// SetStale sets or clears the stale state; ErrNotFound if none.
	SetStale(ctx context.Context, id string, stale bool) error
}

// ReviewCuration is what moderator and steward actions change on review items.
type ReviewCuration interface {
	// SetThreadState sets a thread's moderation state (visible or removed);
	// ErrNotFound if none, ErrInvalid for another or an empty state.
	SetThreadState(ctx context.Context, threadID string, s data.ModerationState) error
	// SetStewardReview sets the steward review value. fix must be non-nil
	// exactly when r is wording-fix-pending (it replaces any pending fix) and
	// nil otherwise (it clears the pending fix); else ErrInvalid. ErrNotFound
	// if the suggestion does not exist.
	SetStewardReview(ctx context.Context, id string, r data.StewardReview, fix *data.WordingFix) error
	// SetAnchor moves a suggestion to another anchor and clears its stale
	// mark; the id, support, and revisions stay. ErrNotFound if none,
	// ErrInvalid for a bad anchor.
	SetAnchor(ctx context.Context, id string, a data.Anchor) error
	// NoteStewardAction appends a steward action to the suggestion's list, so the author is told of it (M2-24).
	// ErrNotFound if none, ErrInvalid for an empty kind.
	NoteStewardAction(ctx context.Context, id string, a data.StewardAction) error
}

// FlagState is the state of a flag.
type FlagState string

// Flag states.
const (
	FlagOpen      FlagState = "open"
	FlagUpheld    FlagState = "upheld"
	FlagDismissed FlagState = "dismissed"
)

// Flag is a report of rule-breaking content. The reporter is stored only as
// HMAC(k_author, account_id), so a flag shows who reported only with the key.
type Flag struct {
	ID          string     `json:"id"`
	ReporterKey data.Keyed `json:"reporter_key"`
	Target      string     `json:"target"` // "comment/<id>", "thread/<id>", or "suggestion/<id>"
	Rule        string     `json:"rule"`   // the rule claimed
	Day         time.Time  `json:"day"`
	State       FlagState  `json:"state"`
}

// Validate reports ErrInvalid for an empty field or unknown state.
func (f Flag) Validate() error {
	if f.ID == "" || f.ReporterKey.IsZero() || f.Target == "" || f.Rule == "" {
		return fmt.Errorf("flag %q: %w", f.ID, data.ErrInvalid)
	}
	switch f.State {
	case FlagOpen, FlagUpheld, FlagDismissed:
		return nil
	}
	return fmt.Errorf("flag %q state %q: %w", f.ID, f.State, data.ErrInvalid)
}

// Flags stores flags for moderators. Public moderation actions are recorded
// through data.Moderation.
type Flags interface {
	// Create stores a flag; ErrConflict if the id exists, or if the same
	// reporter already flagged the same target (one flag per reporter and target).
	Create(ctx context.Context, f Flag) error
	// Get returns a flag; ErrNotFound if none.
	Get(ctx context.Context, id string) (Flag, error)
	// SetState resolves a flag; ErrNotFound if none.
	SetState(ctx context.Context, id string, s FlagState) error
	// ListByState pages through flags in a state, oldest day first, then by id.
	ListByState(ctx context.Context, s FlagState, p data.Page) (data.Paged[Flag], error)
}

// SnapshotStore writes count snapshots (the batcher). Reads go through
// data.Snapshots.
type SnapshotStore interface {
	// PutSnapshot stores a snapshot; one per item and batch, write-once:
	// identical content is a no-op, different content ErrConflict.
	PutSnapshot(ctx context.Context, s data.CountSnapshot) error
}

// ModerationAction is a moderator's action on a target, as recorded in the
// public log with the actor shown as a stable public role id (M2-00).
type ModerationAction struct {
	ID        string    `json:"id"`
	ActorRole string    `json:"actor_role"` // public role id
	Target    string    `json:"target"`
	Rule      string    `json:"rule"`
	Reason    string    `json:"reason"`
	Day       time.Time `json:"day"`
	AppealOf  string    `json:"appeal_of,omitempty"`
	FlagID    string    `json:"flag_id,omitempty"`
}

// LogEntry returns the sanitized public log entry of the action: kind
// "moderation", the target as subject, and the actor's public role id.
func (a ModerationAction) LogEntry() data.LogEntry {
	return data.LogEntry{
		ID:        a.ID,
		At:        a.Day,
		Kind:      "moderation",
		Subject:   a.Target,
		Reason:    a.Reason,
		ActorRole: a.ActorRole,
		Meta:      data.Meta{Version: 1, AsOf: a.Day, Provenance: data.ProvenanceSource, ContentClass: data.ContentPlatform},
	}
}
