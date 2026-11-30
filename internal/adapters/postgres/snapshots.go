package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Snapshots stores published count snapshots: written by the batcher through
// write.SnapshotStore, read through data.Snapshots.
type Snapshots struct {
	db *DB
}

var (
	_ data.Snapshots      = (*Snapshots)(nil)
	_ write.SnapshotStore = (*Snapshots)(nil)
)

// NewSnapshots returns the snapshot reader and writer on db.
func NewSnapshots(db *DB) *Snapshots { return &Snapshots{db: db} }

// latestBatch is later than any batch, the start of a listing.
func latestBatch() time.Time { return time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC) }

// snapshotColumns are the columns of a snapshot row, in scan order.
const snapshotColumns = `item_kind, item_id, batch, published_count, suppressed, bill_id, brief_eligible,
	threshold, share_bp`

// maxShareBP is a share of all reviewers, in basis points.
const maxShareBP = 10000

// scanSnapshot reads one snapshot row.
func scanSnapshot(row pgx.Row) (data.CountSnapshot, error) {
	var (
		kind, id string
		s        data.CountSnapshot
	)
	err := row.Scan(&kind, &id, &s.Batch, &s.Published, &s.Suppressed, &s.Bill, &s.BriefEligible, &s.Threshold, &s.ShareBP)
	if err != nil {
		return data.CountSnapshot{}, fmt.Errorf("scan snapshot: %w", err)
	}
	s.Item = itemRef(kind, id)
	s.Batch = s.Batch.UTC()
	return s, nil
}

// validateSnapshot reports ErrInvalid for a snapshot that cannot be stored.
func validateSnapshot(s data.CountSnapshot) error {
	if err := s.Item.Validate(); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	if s.Batch.IsZero() {
		return fmt.Errorf("snapshot of %s: zero batch: %w", s.Item, data.ErrInvalid)
	}
	if s.Published < 0 || (s.Suppressed && (s.Published != 0 || s.BriefEligible)) || s.Threshold < 0 ||
		badShare(s) {
		return fmt.Errorf("snapshot of %s: bad published count: %w", s.Item, data.ErrInvalid)
	}
	return nil
}

// badShare reports a share on a suppressed snapshot or outside 0..10000 bp.
func badShare(s data.CountSnapshot) bool {
	return s.ShareBP != nil && (s.Suppressed || *s.ShareBP < 0 || *s.ShareBP > maxShareBP)
}

// PutSnapshot stores a snapshot, write-once per item and batch: identical
// content is a no-op, different content ErrConflict.
func (s *Snapshots) PutSnapshot(ctx context.Context, snap data.CountSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	batch := snap.Batch.UTC()
	tag, err := s.db.pool.Exec(ctx, `INSERT INTO snapshots (`+snapshotColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (item_kind, item_id, batch) DO NOTHING`,
		string(snap.Item.Kind), snap.Item.ID, batch, snap.Published, snap.Suppressed,
		snap.Bill, snap.BriefEligible, snap.Threshold, snap.ShareBP)
	if err != nil {
		return fmt.Errorf("put snapshot: %w", mapErr(err))
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	stored, err := scanSnapshot(s.db.pool.QueryRow(ctx, `SELECT `+snapshotColumns+`
		FROM snapshots WHERE item_kind = $1 AND item_id = $2 AND batch = $3`,
		string(snap.Item.Kind), snap.Item.ID, batch))
	if err != nil {
		return fmt.Errorf("put snapshot: %w", mapErr(err))
	}
	if !sameStored(stored, snap) {
		return fmt.Errorf("snapshot of %s at %s differs from the stored one: %w",
			snap.Item, batch.Format(time.RFC3339), data.ErrConflict)
	}
	return nil
}

// sameStored reports whether a stored snapshot has the content of snap.
func sameStored(stored, snap data.CountSnapshot) bool {
	return stored.Published == snap.Published && stored.Suppressed == snap.Suppressed &&
		stored.Bill == snap.Bill && stored.BriefEligible == snap.BriefEligible &&
		stored.Threshold == snap.Threshold && data.SameShare(stored, snap)
}

// LatestSnapshot returns the newest snapshot of an item; ErrNotFound if none.
func (s *Snapshots) LatestSnapshot(ctx context.Context, item data.ItemRef) (data.CountSnapshot, error) {
	snap, err := scanSnapshot(s.db.pool.QueryRow(ctx, `SELECT `+snapshotColumns+`
		FROM snapshots WHERE item_kind = $1 AND item_id = $2 ORDER BY batch DESC LIMIT 1`,
		string(item.Kind), item.ID))
	if err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot of %s: %w", item, mapErr(err))
	}
	return snap, nil
}

// ListSnapshots pages through an item's snapshots, newest batch first. The
// cursor names the last batch returned, not an offset, so a newer batch
// written between pages cannot shift them.
func (s *Snapshots) ListSnapshots(
	ctx context.Context, item data.ItemRef, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	parts, ok, err := decodeCursor(p.Cursor)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, err
	}
	before := latestBatch()
	if ok {
		if before, err = time.Parse(time.RFC3339Nano, parts[0]); err != nil {
			return data.Paged[data.CountSnapshot]{}, fmt.Errorf("cursor %q: %w", p.Cursor, data.ErrInvalid)
		}
	}
	limit := pageLimit(p)
	rows, err := s.db.pool.Query(ctx, `SELECT `+snapshotColumns+`
		FROM snapshots WHERE item_kind = $1 AND item_id = $2 AND batch < $3
		ORDER BY batch DESC LIMIT $4`, string(item.Kind), item.ID, before, limit+1)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots of %s: %w", item, mapErr(err))
	}
	defer rows.Close()
	var out data.Paged[data.CountSnapshot]
	for rows.Next() {
		snap, err := scanSnapshot(rows)
		if err != nil {
			return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots of %s: %w", item, mapErr(err))
		}
		out.Items = append(out.Items, snap)
	}
	if err := rows.Err(); err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots of %s: %w", item, mapErr(err))
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = encodeCursor(out.Items[limit-1].Batch.Format(time.RFC3339Nano))
	}
	return out, nil
}

// ListBillSnapshots pages through the snapshots of one bill's items in the
// bill's newest batch, ordered by item kind then id (byte order, so "kind/id"
// sorts as it does in memory). kind "" keeps every kind. The cursor names the
// last "kind/id" returned.
func (s *Snapshots) ListBillSnapshots(
	ctx context.Context, bill string, kind data.ItemKind, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	parts, ok, err := decodeCursor(p.Cursor)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, err
	}
	after := ""
	if ok {
		after = parts[0]
	}
	limit := pageLimit(p)
	rows, err := s.db.pool.Query(ctx, `SELECT `+snapshotColumns+`
		FROM snapshots
		WHERE bill_id = $1 AND batch = (SELECT max(batch) FROM snapshots WHERE bill_id = $1)
		  AND ($2 = '' OR item_kind = $2)
		  AND (item_kind || '/' || item_id) COLLATE "C" > $3 COLLATE "C"
		ORDER BY (item_kind || '/' || item_id) COLLATE "C" LIMIT $4`,
		bill, string(kind), after, limit+1)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots of %s: %w", bill, mapErr(err))
	}
	defer rows.Close()
	var out data.Paged[data.CountSnapshot]
	for rows.Next() {
		snap, err := scanSnapshot(rows)
		if err != nil {
			return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots of %s: %w", bill, mapErr(err))
		}
		out.Items = append(out.Items, snap)
	}
	if err := rows.Err(); err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots of %s: %w", bill, mapErr(err))
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = encodeCursor(out.Items[limit-1].Item.String())
	}
	return out, nil
}
