package writeapi

import (
	"context"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// noteMarkupReviewer records a markup request as a review action only when
// configured (an open question: design 03 § Count display).
func (s *Server) noteMarkupReviewer(ctx context.Context, acct write.AccountID, bill data.BillRef) error {
	if !s.cfg.MarkupRequestsCount {
		return nil
	}
	return s.noteReviewer(ctx, acct, bill)
}

// noteReviewer records that the account took a review action on the bill
// (M2-08b): a line comment or reply, a suggested edit or revision, a bill
// signal, a support, a rider tag, and a markup request when configured. The
// record holds only reviewer_key = HMAC(k_reviewer, account_id ‖ bill_id) and
// the day; a withdrawal never removes it, and no response shows the total. A
// service wired without the port records nothing.
func (s *Server) noteReviewer(ctx context.Context, acct write.AccountID, bill data.BillRef) error {
	if s.ports.Reviewers == nil {
		return nil
	}
	id := review.BillID(bill)
	key, err := write.NewReviewerKey(ctx, s.ports.Keys, acct, id)
	if err != nil {
		return fmt.Errorf("reviewer key: %w", err)
	}
	r := write.Reviewer{Key: key, Bill: id, FirstDay: s.now().UTC().Truncate(day)}
	if err := s.ports.Reviewers.Record(ctx, r); err != nil {
		return fmt.Errorf("record reviewer: %w", err)
	}
	return nil
}
