package data

import (
	"context"
	"fmt"
	"time"
)

// ItemKind says what a signal or snapshot is about.
type ItemKind string

// Item kinds (design/03 Domain concepts; architecture § SQL).
const (
	// ItemSupport is a person's support of a suggested edit.
	ItemSupport ItemKind = "support"
	// ItemBillSignal is a support or oppose signal on a whole bill.
	ItemBillSignal ItemKind = "bill_signal"
	// ItemMarkupRequest is a request that a bill be marked up.
	ItemMarkupRequest ItemKind = "markup_request"
	// ItemRiderTag is a tag on a rider section of a bill. It exists only with an
	// Oppose that gives the reason unrelated-riders (M2-23); id "<bill>:<section>".
	ItemRiderTag ItemKind = "rider_tag"
	// ItemOpposeReason is one reason an Oppose of a bill carries (M2-23); id
	// "<bill>:<reason tag>". Its signals have the value support: the reason is on.
	ItemOpposeReason ItemKind = "oppose_reason"
)

// Reason tags of an Oppose (design/03 § Bill-level signal; operator, 2026-11-28).
const (
	ReasonTooComplex         = "too-complex"
	ReasonUnrelatedRiders    = "unrelated-riders"
	ReasonDisagreeWithPolicy = "disagree-with-policy"
)

// ReasonTags lists the reason tags of an Oppose, in the order pages show them.
func ReasonTags() []string {
	return []string{ReasonTooComplex, ReasonUnrelatedRiders, ReasonDisagreeWithPolicy}
}

// ReasonItem is the item of one reason tag on a bill's Oppose.
func ReasonItem(bill, reason string) ItemRef {
	return ItemRef{Kind: ItemOpposeReason, ID: bill + ":" + reason}
}

// ItemRef names the thing a signal or a count snapshot is about.
type ItemRef struct {
	Kind ItemKind `json:"kind"`
	ID   string   `json:"id"` // suggestion id, bill key, or rider section or reason key
}

// String returns "<kind>/<id>", the form hashed into a signal key.
func (r ItemRef) String() string { return string(r.Kind) + "/" + r.ID }

// Validate reports ErrInvalid for an unknown kind or an empty id.
func (r ItemRef) Validate() error {
	switch r.Kind {
	case ItemSupport, ItemBillSignal, ItemMarkupRequest, ItemRiderTag, ItemOpposeReason:
	default:
		return fmt.Errorf("item kind %q: %w", r.Kind, ErrInvalid)
	}
	if r.ID == "" {
		return fmt.Errorf("item %+v: empty id: %w", r, ErrInvalid)
	}
	return nil
}

// Keyed is the result of a keyed hash. Version names the key version that
// produced it, so a later re-keying job can tell old results from new
// (M2-00: M2 uses version 1). Hex is lower-case hexadecimal.
type Keyed struct {
	Version int    `json:"version"`
	Hex     string `json:"hex"`
}

// String returns "v<version>:<hex>".
func (k Keyed) String() string { return fmt.Sprintf("v%d:%s", k.Version, k.Hex) }

// IsZero reports whether k holds no result.
func (k Keyed) IsZero() bool { return k.Version == 0 && k.Hex == "" }

// ModerationState is the moderation state of a comment, thread, or suggestion.
type ModerationState string

// Moderation states. Content is removed only for rule-breaking (design/09).
// Withdrawn is the author's own act: the item keeps its address and shows no
// text, like a removed one, but no rule was broken.
const (
	ModerationVisible   ModerationState = "visible"
	ModerationRemoved   ModerationState = "removed"
	ModerationWithdrawn ModerationState = "withdrawn"
)

// Thread is a line-comment thread on an anchor. It never holds an account id.
type Thread struct {
	ID              string          `json:"id"`
	Anchor          Anchor          `json:"anchor"`
	AuthorPseudonym string          `json:"author_pseudonym"`
	AuthorKey       Keyed           `json:"author_key"` // HMAC(k_author, account_id); stripped from public output
	Day             time.Time       `json:"day"`        // UTC midnight
	State           ModerationState `json:"state"`
	Meta            Meta            `json:"meta"`
	// SuggestionID is set on the comment thread of a suggested edit (operator, 2026-11-28): the thread
	// shows on the suggestion's page and its own address, never among the line comments of the bill view.
	SuggestionID string `json:"suggestion_id,omitempty"`
}

// Comment is one comment in a thread; the first is the root comment.
type Comment struct {
	ID              string          `json:"id"`
	ThreadID        string          `json:"thread_id"`
	AuthorPseudonym string          `json:"author_pseudonym"`
	AuthorKey       Keyed           `json:"author_key"`
	Body            string          `json:"body"`
	Day             time.Time       `json:"day"`
	State           ModerationState `json:"state"`
	Meta            Meta            `json:"meta"`
}

// SuggestionStatus is a suggested edit's steward status.
type SuggestionStatus string

// Suggestion statuses.
const (
	SuggestionOpen     SuggestionStatus = "open"
	SuggestionAccepted SuggestionStatus = "accepted"
	SuggestionCombined SuggestionStatus = "combined"
	SuggestionDeclined SuggestionStatus = "declined"
)

// StewardReview is where a suggestion stands in single-person steward review
// (design/05 § Steward activities). The empty value reads as not-reviewed.
type StewardReview string

// Steward review values, as the contract names them.
const (
	StewardNotReviewed       StewardReview = "not-reviewed"
	StewardWellFormed        StewardReview = "well-formed"
	StewardWordingFixPending StewardReview = "wording-fix-pending"
)

// Valid reports whether r is a known value; the empty value is not.
func (r StewardReview) Valid() bool {
	switch r {
	case StewardNotReviewed, StewardWellFormed, StewardWordingFixPending:
		return true
	}
	return false
}

// WordingFix is a steward's proposed wording for a suggestion, held until the
// author accepts or rejects it. A nil field leaves that field as it is.
// Accepting saves it as a new revision (design/03 § Revision: the one change
// that may reword a supported suggestion). BaseRevision is the revision the
// steward saw; a fix whose base is not the latest revision is out of date.
type WordingFix struct {
	Title        *string   `json:"title,omitempty"`
	Replacement  *string   `json:"replacement,omitempty"`
	Reason       *string   `json:"reason,omitempty"`
	BaseRevision int       `json:"base_revision"`
	Day          time.Time `json:"day"`
}

// Suggestion is a suggested edit: replacement text for one contiguous range
// in one section (M2-00).
type Suggestion struct {
	ID              string           `json:"id"`
	Anchor          Anchor           `json:"anchor"`
	Title           string           `json:"title"`
	Replacement     string           `json:"replacement"`
	Reason          string           `json:"reason"`
	AuthorPseudonym string           `json:"author_pseudonym"`
	AuthorKey       Keyed            `json:"author_key"`
	Day             time.Time        `json:"day"`
	Status          SuggestionStatus `json:"status"`
	CombinedInto    string           `json:"combined_into,omitempty"` // suggestion id when Status is combined
	Stale           bool             `json:"stale"`
	Revision        int              `json:"revision"` // number of the latest revision, from 1
	State           ModerationState  `json:"state"`    // visible, removed, or withdrawn; empty reads as visible
	// StewardReview is the steward review value; empty reads as not-reviewed.
	StewardReview StewardReview `json:"steward_review,omitempty"`
	// PendingFix is the wording fix awaiting the author; set exactly when
	// StewardReview is wording-fix-pending.
	PendingFix *WordingFix `json:"pending_fix,omitempty"`
	// Edited is set when a revision was saved after the suggestion had support or comments from others, so its
	// page, card, and section list say it was edited (M2-24). Revisions before that leave it unset.
	Edited bool `json:"edited,omitempty"`
	// StewardActions lists each steward action on the suggestion, oldest first: the kind and the day only, so
	// the author is told of each one (M2-24). Never the wording of a fix.
	StewardActions []StewardAction `json:"steward_actions,omitempty"`
	Meta           Meta            `json:"meta"`
}

// Steward action kinds, as StewardAction.Kind holds them.
const (
	StewardActWellFormed = "well-formed"
	StewardActWordingFix = "wording-fix"
	StewardActReAnchored = "re-anchored"
	StewardActFlagStale  = "flag-changed"
)

// StewardAction is one steward action on a suggestion: what kind, on which UTC day.
type StewardAction struct {
	Kind string    `json:"kind"`
	Day  time.Time `json:"day"`
}

// SuggestionRevision is one saved state of a suggestion's editable text.
type SuggestionRevision struct {
	SuggestionID string    `json:"suggestion_id"`
	Revision     int       `json:"revision"` // from 1
	Title        string    `json:"title"`
	Replacement  string    `json:"replacement"`
	Reason       string    `json:"reason"`
	Day          time.Time `json:"day"`
	// Supported records that the suggestion had active support when this
	// revision was saved, so its supporters are to be notified (M2-09
	// delivers; the revision is the event). It is not served.
	Supported bool `json:"supported,omitempty"`
}

// ReviewReader reads threads, comments, and suggestions. It is in the public
// read group: read-api serves these documents.
type ReviewReader interface {
	// GetThread returns one thread; ErrNotFound if none.
	GetThread(ctx context.Context, id string) (Thread, error)
	// GetComment returns one comment by id; ErrNotFound if none.
	GetComment(ctx context.Context, id string) (Comment, error)
	// ListThreads pages through the threads of one version, by id.
	ListThreads(ctx context.Context, v VersionRef, p Page) (Paged[Thread], error)
	// ListComments pages through the comments of one thread, oldest first;
	// ErrNotFound if the thread does not exist.
	ListComments(ctx context.Context, threadID string, p Page) (Paged[Comment], error)
	// GetSuggestion returns one suggestion at its latest revision.
	GetSuggestion(ctx context.Context, id string) (Suggestion, error)
	// ListSuggestions pages through the suggestions of one version, by id.
	ListSuggestions(ctx context.Context, v VersionRef, p Page) (Paged[Suggestion], error)
	// ListRevisions returns every revision of a suggestion, oldest first.
	ListRevisions(ctx context.Context, suggestionID string) ([]SuggestionRevision, error)
}

// CountSnapshot is one published count for an item in one batch. It is the
// record of what was published, for audit and consistent suppression.
type CountSnapshot struct {
	Item  ItemRef   `json:"item"`
	Batch time.Time `json:"batch"` // start of the batch interval, UTC
	// Published is the count shown; zero when Suppressed.
	Published int `json:"published"`
	// Suppressed means the exact count was below the small-count threshold
	// and was not published.
	Suppressed bool `json:"suppressed"`
	// Bill is the id of the bill the item belongs to (a suggestion id does not
	// say), so a bill's counts can be listed; empty on a snapshot that
	// predates the field.
	Bill string `json:"bill,omitempty"`
	// BriefEligible is set when the exact count reached the minimum support
	// count for the brief (design/03 rule 6) in this batch. It is never set on
	// a suppressed snapshot.
	BriefEligible bool `json:"brief_eligible,omitempty"`
	// Threshold is the small-count threshold N in force for the batch, so
	// "fewer than N" is read from what was published, not from configuration;
	// zero on a snapshot that predates the field.
	Threshold int `json:"threshold,omitempty"`
	// ShareBP is the count as a share of the bill's reviewers in basis points
	// (10000 is all of them), computed from the published count and the
	// published reviewer total of the same batch (M2-08b). Nil when either is
	// suppressed, the total is zero, or the count is the reviewer total itself.
	ShareBP *int `json:"share_bp,omitempty"`
}

// ReviewersSuffix is added to a bill id to name the item that carries the bill's
// distinct-reviewer count, as ":oppose" names its oppose count (M2-08b).
const ReviewersSuffix = ":reviewers"

// ReviewersItem is the count item of a bill's distinct reviewers.
func ReviewersItem(bill string) ItemRef {
	return ItemRef{Kind: ItemBillSignal, ID: bill + ReviewersSuffix}
}

// SameShare reports whether two snapshots carry the same share.
func SameShare(a, b CountSnapshot) bool {
	if a.ShareBP == nil || b.ShareBP == nil {
		return a.ShareBP == nil && b.ShareBP == nil
	}
	return *a.ShareBP == *b.ShareBP
}

// bpScale is a whole in basis points.
const (
	bpScale = 10000
	halves  = 2
)

// ShareBPOf returns count as a share of total in basis points, rounded half
// up, and false when total is not positive or the count exceeds it (a share
// above all reviewers would be false, so none is given).
func ShareBPOf(count, total int) (int, bool) {
	if total <= 0 || count < 0 || count > total {
		return 0, false
	}
	return (count*bpScale + total/halves) / total, true
}

// Snapshots reads published count snapshots (public read group).
type Snapshots interface {
	// LatestSnapshot returns the newest snapshot of an item; ErrNotFound if none.
	LatestSnapshot(ctx context.Context, item ItemRef) (CountSnapshot, error)
	// ListSnapshots pages through an item's snapshots, newest batch first.
	ListSnapshots(ctx context.Context, item ItemRef, p Page) (Paged[CountSnapshot], error)
	// ListBillSnapshots pages through the snapshots of one bill's items in the
	// bill's newest batch, ordered by item kind then id. A kind other than ""
	// keeps only items of that kind. A bill with no snapshots gives an empty
	// page and no error.
	ListBillSnapshots(ctx context.Context, bill string, kind ItemKind, p Page) (Paged[CountSnapshot], error)
}
