package write

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// Reviewer records that one person took a review action on one bill (design 03
// § Count display). It holds no account id: the only link to a person is Key,
// which needs the reviewer key to recompute. A withdrawal never removes it:
// the person still took part.
type Reviewer struct {
	Key ReviewerKey `json:"key"`
	// Bill is the bill id (the review.BillID form).
	Bill string `json:"bill"`
	// FirstDay is the day of the person's first action on the bill, UTC midnight.
	FirstDay time.Time `json:"first_day"`
}

// Validate reports ErrInvalid for a zero key or an empty bill id.
func (r Reviewer) Validate() error {
	if r.Key.IsZero() {
		return fmt.Errorf("reviewer: empty key: %w", data.ErrInvalid)
	}
	if r.Bill == "" {
		return fmt.Errorf("reviewer: empty bill id: %w", data.ErrInvalid)
	}
	return nil
}

// Reviewers is the private record of who took part in a bill (private SQL).
// No method takes an account id and nothing links a row to a signal row.
type Reviewers interface {
	// Record stores the reviewer. A second record with the same key is a
	// no-op: the first day stays. ErrInvalid for an invalid reviewer.
	Record(ctx context.Context, r Reviewer) error
	// Count returns the distinct reviewers of the bill whose first action was
	// on or before the day until. Never exposed to the read path.
	Count(ctx context.Context, bill string, until time.Time) (int, error)
	// ListBills pages through the distinct bill ids with at least one
	// reviewer, ordered by id, for the batcher.
	ListBills(ctx context.Context, p data.Page) (data.Paged[string], error)
	// ListForBill pages through every reviewer of a bill ordered by key, for
	// audit export.
	ListForBill(ctx context.Context, bill string, p data.Page) (data.Paged[Reviewer], error)
}
