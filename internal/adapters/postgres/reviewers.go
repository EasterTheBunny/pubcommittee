package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Reviewers is the private record of who took part in a bill. It implements
// write.Reviewers.
type Reviewers struct{ db *DB }

var _ write.Reviewers = (*Reviewers)(nil)

// NewReviewers returns the reviewer record of db.
func NewReviewers(db *DB) *Reviewers { return &Reviewers{db: db} }

// recordReviewerSQL stores a reviewer. A row with the same key matches the
// conflict and nothing changes, so the first day stays.
const recordReviewerSQL = `INSERT INTO reviewers
    (reviewer_key, reviewer_key_ver, bill_id, first_day)
VALUES ($1, $2, $3, $4)
ON CONFLICT (reviewer_key) DO NOTHING`

// Record stores the reviewer. A second record with the same key is a no-op:
// the first day stays.
func (r *Reviewers) Record(ctx context.Context, rv write.Reviewer) error {
	if err := rv.Validate(); err != nil {
		return fmt.Errorf("record reviewer: %w", mapErr(err))
	}
	hex, ver := keyedParts(rv.Key)
	if _, err := r.db.pool.Exec(ctx, recordReviewerSQL, hex, ver, rv.Bill, day(rv.FirstDay)); err != nil {
		return fmt.Errorf("record reviewer: %w", mapErr(err))
	}
	return nil
}

// countReviewersSQL counts the reviewers of a bill whose first action was on
// or before the day given.
const countReviewersSQL = `SELECT count(*) FROM reviewers WHERE bill_id = $1 AND first_day <= $2`

// Count returns the distinct reviewers of the bill whose first action was on
// or before the day until.
func (r *Reviewers) Count(ctx context.Context, bill string, until time.Time) (int, error) {
	var n int
	if err := r.db.pool.QueryRow(ctx, countReviewersSQL, bill, day(until)).Scan(&n); err != nil {
		return 0, fmt.Errorf("count reviewers of %s: %w", bill, mapErr(err))
	}
	return n, nil
}

// listReviewerBillsSQL pages the distinct bill ids with a reviewer in byte
// order. The cursor clause is skipped on the first page (hasCursor false).
const listReviewerBillsSQL = `SELECT bill_id FROM reviewers
WHERE NOT $1 OR bill_id COLLATE "C" > $2 COLLATE "C"
GROUP BY bill_id
ORDER BY bill_id COLLATE "C" LIMIT $3`

// ListBills pages through the distinct bill ids with at least one reviewer,
// ordered by id, for the batcher.
func (r *Reviewers) ListBills(ctx context.Context, p data.Page) (data.Paged[string], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[string]{}, fmt.Errorf("list reviewer bills: %w", mapErr(err))
	}
	limit := pageLimit(p)
	bills, err := queryAll(ctx, r.db.pool, func(s scanner) (string, error) {
		var bill string
		if err := s.Scan(&bill); err != nil {
			return "", fmt.Errorf("scan reviewer bill: %w", err)
		}
		return bill, nil
	}, listReviewerBillsSQL, hasCursor, after, limit+1)
	if err != nil {
		return data.Paged[string]{}, fmt.Errorf("list reviewer bills: %w", mapErr(err))
	}
	return keysetPage(bills, limit, func(bill string) string { return bill }), nil
}

// listReviewersSQL pages the reviewers of one bill by key. The cursor clause
// is skipped on the first page (hasCursor false).
const listReviewersSQL = `SELECT reviewer_key, reviewer_key_ver, bill_id, first_day FROM reviewers
WHERE bill_id = $1 AND (NOT $2 OR reviewer_key > $3)
ORDER BY reviewer_key LIMIT $4`

// ListForBill pages through every reviewer of a bill ordered by key, for audit
// export.
func (r *Reviewers) ListForBill(ctx context.Context, bill string, p data.Page) (data.Paged[write.Reviewer], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[write.Reviewer]{}, fmt.Errorf("list reviewers of %s: %w", bill, mapErr(err))
	}
	limit := pageLimit(p)
	revs, err := queryAll(ctx, r.db.pool, scanReviewer, listReviewersSQL, bill, hasCursor, after, limit+1)
	if err != nil {
		return data.Paged[write.Reviewer]{}, fmt.Errorf("list reviewers of %s: %w", bill, mapErr(err))
	}
	return keysetPage(revs, limit, func(rv write.Reviewer) string { return rv.Key.Hex }), nil
}

// scanReviewer reads one row of listReviewersSQL.
func scanReviewer(s scanner) (write.Reviewer, error) {
	var (
		hex, bill string
		ver       int
		first     time.Time
	)
	if err := s.Scan(&hex, &ver, &bill, &first); err != nil {
		return write.Reviewer{}, fmt.Errorf("scan reviewer: %w", err)
	}
	return write.Reviewer{
		Key:      keyedOf(hex, ver),
		Bill:     bill,
		FirstDay: day(first),
	}, nil
}
