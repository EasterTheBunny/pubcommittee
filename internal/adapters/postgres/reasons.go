package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// RequestReasons is the request reason store on PostgreSQL. It implements
// write.RequestReasons. Reasons hold no account id.
type RequestReasons struct{ db *DB }

var _ write.RequestReasons = (*RequestReasons)(nil)

// NewRequestReasons returns the request reason store of db.
func NewRequestReasons(db *DB) *RequestReasons { return &RequestReasons{db: db} }

// putReasonSQL stores a reason, replacing the one already stored for the key.
const putReasonSQL = `INSERT INTO request_reasons
    (signal_key, signal_key_ver, jurisdiction, session, bill_type, bill_number, reason, created_day)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (signal_key) DO UPDATE SET signal_key_ver = EXCLUDED.signal_key_ver, jurisdiction = EXCLUDED.jurisdiction,
    session = EXCLUDED.session, bill_type = EXCLUDED.bill_type, bill_number = EXCLUDED.bill_number,
    reason = EXCLUDED.reason, created_day = EXCLUDED.created_day`

// Put stores or replaces the reason of a request; data.ErrInvalid for an
// empty key.
func (r *RequestReasons) Put(ctx context.Context, rr write.RequestReason) error {
	if rr.Key.IsZero() {
		return fmt.Errorf("put request reason: empty key: %w", mapErr(data.ErrInvalid))
	}
	hex, ver := keyedParts(rr.Key)
	_, err := r.db.pool.Exec(ctx, putReasonSQL, hex, ver, rr.Bill.Jurisdiction, rr.Bill.Session,
		rr.Bill.Type, rr.Bill.Number, rr.Reason, day(rr.CreatedDay))
	if err != nil {
		return fmt.Errorf("put request reason: %w", mapErr(err))
	}
	return nil
}

// Delete removes the reason of a request; a no-op if none.
func (r *RequestReasons) Delete(ctx context.Context, key write.SignalKey) error {
	if _, err := r.db.pool.Exec(ctx, `DELETE FROM request_reasons WHERE signal_key = $1`, key.Hex); err != nil {
		return fmt.Errorf("delete request reason: %w", mapErr(err))
	}
	return nil
}

// listReasonsSQL pages the reasons of one bill by key. The cursor clause is
// skipped on the first page (hasCursor false).
const listReasonsSQL = `SELECT signal_key, signal_key_ver, jurisdiction, session, bill_type, bill_number,
    reason, created_day FROM request_reasons
WHERE jurisdiction = $1 AND session = $2 AND bill_type = $3 AND bill_number = $4 AND (NOT $5 OR signal_key > $6)
ORDER BY signal_key LIMIT $7`

// ListForBill pages through the reasons of the bill, ordered by key.
func (r *RequestReasons) ListForBill(
	ctx context.Context, bill data.BillRef, p data.Page,
) (data.Paged[write.RequestReason], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[write.RequestReason]{}, fmt.Errorf("list request reasons of %s: %w", bill.String(), mapErr(err))
	}
	limit := pageLimit(p)
	rs, err := queryAll(ctx, r.db.pool, scanReason, listReasonsSQL,
		bill.Jurisdiction, bill.Session, bill.Type, bill.Number, hasCursor, after, limit+1)
	if err != nil {
		return data.Paged[write.RequestReason]{}, fmt.Errorf("list request reasons of %s: %w", bill.String(), mapErr(err))
	}
	return keysetPage(rs, limit, func(rr write.RequestReason) string { return rr.Key.Hex }), nil
}

// scanReason reads one row of listReasonsSQL.
func scanReason(r scanner) (write.RequestReason, error) {
	var (
		hex, jurisdiction, session, billType, reason string
		ver, number                                  int
		created                                      time.Time
	)
	if err := r.Scan(&hex, &ver, &jurisdiction, &session, &billType, &number, &reason, &created); err != nil {
		return write.RequestReason{}, fmt.Errorf("scan request reason: %w", err)
	}
	return write.RequestReason{
		Key:        keyedOf(hex, ver),
		Bill:       data.BillRef{Jurisdiction: jurisdiction, Session: session, Type: billType, Number: number},
		Reason:     reason,
		CreatedDay: day(created),
	}, nil
}
