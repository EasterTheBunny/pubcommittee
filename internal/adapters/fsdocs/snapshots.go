package fsdocs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// colSnapshots holds published count snapshots: one document per item and
// batch, written once by job-batcher and served by read-api (M2-08).
const colSnapshots = "snapshots"

// snapshotBatchLayout is the batch time in a document id; fixed width so ids
// sort as times.
const snapshotBatchLayout = "20060102T150405Z"

// data.Snapshots is read-api's port; PutSnapshot below satisfies
// write.SnapshotStore, asserted in snapshots_test.go (read-api must not link
// package write).
var _ data.Snapshots = (*Store)(nil)

// snapshotID is the document id of an item's snapshot in one batch.
func snapshotID(item data.ItemRef, batch time.Time) string {
	return item.String() + "@" + batch.UTC().Format(snapshotBatchLayout)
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
	if err := ctxErr(ctx, "put snapshot"); err != nil {
		return err
	}
	if err := validateSnapshot(snap); err != nil {
		return fmt.Errorf("put snapshot: %w", err)
	}
	snap.Batch = snap.Batch.UTC()
	id := snapshotID(snap.Item, snap.Batch)
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("put snapshot %q: %w", id, err)
	}
	defer unlock()
	var stored data.CountSnapshot
	switch err := s.read(colSnapshots, id, &stored); {
	case err == nil:
		if same(stored, snap) {
			return nil
		}
		return fmt.Errorf("put snapshot %q differs from the stored one: %w", id, data.ErrConflict)
	case !errors.Is(err, data.ErrNotFound):
		return fmt.Errorf("put snapshot %q: %w", id, err)
	}
	if err := s.write(colSnapshots, id, snap); err != nil {
		return fmt.Errorf("put snapshot %q: %w", id, err)
	}
	return nil
}

// LatestSnapshot returns the newest snapshot of an item; ErrNotFound if none.
func (s *Store) LatestSnapshot(ctx context.Context, item data.ItemRef) (data.CountSnapshot, error) {
	if err := ctxErr(ctx, "latest snapshot"); err != nil {
		return data.CountSnapshot{}, err
	}
	if err := item.Validate(); err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot: %w", err)
	}
	all, err := s.itemSnapshots(item)
	if err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot %s: %w", item, err)
	}
	if len(all) == 0 {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot %s: %w", item, data.ErrNotFound)
	}
	return all[0], nil
}

// itemSnapshots returns an item's snapshots, newest batch first.
func (s *Store) itemSnapshots(item data.ItemRef) ([]data.CountSnapshot, error) {
	docs, err := readDocs[data.CountSnapshot](s, colSnapshots)
	if err != nil {
		return nil, err
	}
	var out []data.CountSnapshot
	for _, d := range docs {
		if d.Item == item {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b data.CountSnapshot) int { return b.Batch.Compare(a.Batch) })
	return out, nil
}

// ListSnapshots pages through an item's snapshots, newest batch first. The
// cursor names the last batch returned.
func (s *Store) ListSnapshots(
	ctx context.Context, item data.ItemRef, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	if err := ctxErr(ctx, "list snapshots"); err != nil {
		return data.Paged[data.CountSnapshot]{}, err
	}
	if err := item.Validate(); err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots: %w", err)
	}
	all, err := s.itemSnapshots(item)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots of %s: %w", item, err)
	}
	var before string
	if p.Cursor != "" {
		if err := decodeCursor(p.Cursor, &before); err != nil {
			return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots: %w", err)
		}
	}
	start := 0
	if before != "" {
		start = slices.IndexFunc(all, func(c data.CountSnapshot) bool {
			return c.Batch.UTC().Format(snapshotBatchLayout) < before
		})
		if start < 0 {
			start = len(all)
		}
	}
	return reviewCut(all, start, p, func(c data.CountSnapshot) string {
		return c.Batch.UTC().Format(snapshotBatchLayout)
	})
}

// ListBillSnapshots pages through the snapshots of one bill's items in the
// bill's newest batch, ordered by item kind then id. kind "" keeps every kind.
func (s *Store) ListBillSnapshots(
	ctx context.Context, bill string, kind data.ItemKind, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	if err := ctxErr(ctx, "list bill snapshots"); err != nil {
		return data.Paged[data.CountSnapshot]{}, err
	}
	docs, err := readDocs[data.CountSnapshot](s, colSnapshots)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots of %s: %w", bill, err)
	}
	all := data.BillSnapshots(docs, bill, kind)
	after, err := reviewAfter(p)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots: %w", err)
	}
	start := 0
	if after != "" {
		start = slices.IndexFunc(all, func(c data.CountSnapshot) bool { return c.Item.String() > after })
		if start < 0 {
			start = len(all)
		}
	}
	return reviewCut(all, start, p, func(c data.CountSnapshot) string { return c.Item.String() })
}
