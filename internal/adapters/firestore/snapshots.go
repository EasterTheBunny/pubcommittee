package firestore

import (
	"context"
	"fmt"
	"time"

	fs "cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// colSnapshots holds published count snapshots, one document per item and
// batch, written once by job-batcher and served by read-api (M2-28). Fields
// next to body: item_key ("<kind>/<id>"), batch_key (the batch time in a fixed
// width layout, so keys sort as times), bill, and kind. No account id.
const colSnapshots = "snapshots"

// snapshotBatchLayout is the batch time in a document id; fixed width so ids
// sort as times.
const snapshotBatchLayout = "20060102T150405Z"

var _ data.Snapshots = (*Store)(nil)

// snapshotID is the document id of an item's snapshot in one batch.
func snapshotID(item data.ItemRef, batch time.Time) string {
	return docID(item.String() + "@" + batch.UTC().Format(snapshotBatchLayout))
}

// validateSnapshot reports ErrInvalid for a snapshot that cannot be stored.
func validateSnapshot(snap data.CountSnapshot) error {
	if err := snap.Item.Validate(); err != nil {
		return fmt.Errorf("snapshot item: %w", err)
	}
	switch {
	case snap.Batch.IsZero():
		return fmt.Errorf("snapshot %s: zero batch: %w", snap.Item, data.ErrInvalid)
	case snap.Published < 0 || (snap.Suppressed && (snap.Published != 0 || snap.BriefEligible)):
		return fmt.Errorf("snapshot %s: bad published count: %w", snap.Item, data.ErrInvalid)
	case snap.ShareBP != nil:
		return validateShare(snap)
	}
	return nil
}

// validateShare reports ErrInvalid for a share on a suppressed snapshot or a
// share outside 0..10000 basis points.
func validateShare(snap data.CountSnapshot) error {
	switch {
	case snap.Suppressed:
		return fmt.Errorf("snapshot %s: suppressed with share: %w", snap.Item, data.ErrInvalid)
	case *snap.ShareBP < 0 || *snap.ShareBP > 10000:
		return fmt.Errorf("snapshot %s share %d bp: %w", snap.Item, *snap.ShareBP, data.ErrInvalid)
	}
	return nil
}

// PutSnapshot stores a snapshot, write-once per item and batch: identical
// content is a no-op, different content ErrConflict.
func (s *Store) PutSnapshot(ctx context.Context, snap data.CountSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return fmt.Errorf("put snapshot: %w", err)
	}
	snap.Batch = snap.Batch.UTC()
	ref := s.doc(colSnapshots, snapshotID(snap.Item, snap.Batch))
	fields, err := encode(snap, map[string]any{
		"item_key":  snap.Item.String(),
		"batch_key": snap.Batch.Format(snapshotBatchLayout),
		"bill":      snap.Bill,
		"kind":      string(snap.Item.Kind),
	})
	if err != nil {
		return fmt.Errorf("put snapshot: %w", err)
	}
	err = s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		cur, err := tx.Get(ref)
		switch {
		case status.Code(err) == codes.NotFound:
			return tx.Create(ref, fields)
		case err != nil:
			return err //nolint:wrapcheck // mapped by the caller of RunTransaction
		}
		var stored data.CountSnapshot
		if err := decode(cur, &stored); err != nil {
			return err
		}
		if !same(stored, snap) {
			return fmt.Errorf("snapshot %s differs from the stored one: %w", ref.ID, data.ErrConflict)
		}
		return nil
	})
	if err != nil {
		return mapErr("put snapshot", err)
	}
	return nil
}

// decodeSnapshots decodes the snapshots of snaps.
func decodeSnapshots(snaps []*fs.DocumentSnapshot) ([]data.CountSnapshot, error) {
	out := make([]data.CountSnapshot, 0, len(snaps))
	for _, snap := range snaps {
		var c data.CountSnapshot
		if err := decode(snap, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// LatestSnapshot returns the newest snapshot of an item; ErrNotFound if none.
func (s *Store) LatestSnapshot(ctx context.Context, item data.ItemRef) (data.CountSnapshot, error) {
	if err := item.Validate(); err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot: %w", err)
	}
	snaps, err := s.client.Collection(colSnapshots).Where("item_key", "==", item.String()).
		OrderBy("batch_key", fs.Desc).Limit(1).Documents(ctx).GetAll()
	if err != nil {
		return data.CountSnapshot{}, mapErr("latest snapshot", err)
	}
	if len(snaps) == 0 {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot %s: %w", item, data.ErrNotFound)
	}
	out, err := decodeSnapshots(snaps)
	if err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot %s: %w", item, err)
	}
	return out[0], nil
}

// ListSnapshots pages through an item's snapshots, newest batch first. The
// cursor names the last batch returned.
func (s *Store) ListSnapshots(
	ctx context.Context, item data.ItemRef, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	empty := data.Paged[data.CountSnapshot]{}
	if err := item.Validate(); err != nil {
		return empty, fmt.Errorf("list snapshots: %w", err)
	}
	limit, err := limitOf(p)
	if err != nil {
		return empty, fmt.Errorf("list snapshots: %w", err)
	}
	q := s.client.Collection(colSnapshots).Where("item_key", "==", item.String()).OrderBy("batch_key", fs.Desc)
	if p.Cursor != "" {
		var before string
		if err := decodeCursor(p.Cursor, &before); err != nil {
			return empty, fmt.Errorf("list snapshots: %w", err)
		}
		q = q.StartAfter(before)
	}
	return s.snapshotPage(ctx, q, limit, "batch_key", "list snapshots of "+item.String())
}

// snapshotPage runs q for one page of limit snapshots; the cursor of a
// further page is the value of the field cursorField of the last snapshot returned.
func (s *Store) snapshotPage(
	ctx context.Context, q fs.Query, limit int, cursorField, op string,
) (data.Paged[data.CountSnapshot], error) {
	snaps, err := q.Limit(limit + 1).Documents(ctx).GetAll()
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, mapErr(op, err)
	}
	out, err := pageOf[data.CountSnapshot](snaps, limit, cursorField)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}

// ListBillSnapshots pages through the snapshots of one bill's items in the
// bill's newest batch, ordered by item kind then id. kind "" keeps every kind.
func (s *Store) ListBillSnapshots(
	ctx context.Context, bill string, kind data.ItemKind, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	empty := data.Paged[data.CountSnapshot]{}
	limit, err := limitOf(p)
	if err != nil {
		return empty, fmt.Errorf("list bill snapshots: %w", err)
	}
	if bill == "" {
		return data.Paged[data.CountSnapshot]{Items: []data.CountSnapshot{}}, nil
	}
	newest, err := s.client.Collection(colSnapshots).Where("bill", "==", bill).
		OrderBy("batch_key", fs.Desc).Limit(1).Documents(ctx).GetAll()
	if err != nil {
		return empty, mapErr("list bill snapshots", err)
	}
	if len(newest) == 0 {
		return data.Paged[data.CountSnapshot]{Items: []data.CountSnapshot{}}, nil
	}
	batch, err := newest[0].DataAt("batch_key")
	if err != nil {
		return empty, fmt.Errorf("list bill snapshots: %w: %w", data.ErrUnavailable, err)
	}
	q := s.client.Collection(colSnapshots).Where("bill", "==", bill).Where("batch_key", "==", batch)
	if kind != "" {
		q = q.Where("kind", "==", string(kind))
	}
	q = q.OrderBy("item_key", fs.Asc)
	if p.Cursor != "" {
		var after string
		if err := decodeCursor(p.Cursor, &after); err != nil {
			return empty, fmt.Errorf("list bill snapshots: %w", err)
		}
		q = q.StartAfter(after)
	}
	return s.snapshotPage(ctx, q, limit, "item_key", "list bill snapshots of "+bill)
}
