package memory

import (
	"context"
	"fmt"
	"slices"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// Compile-time port check for the count snapshot reader.
var _ data.Snapshots = (*Store)(nil)

// snapshotState holds count snapshots keyed by ItemRef.String(), each list
// sorted newest Batch first. Its zero value is usable; byItem is made on the
// first write.
type snapshotState struct {
	byItem map[string][]data.CountSnapshot
}

// LatestSnapshot returns the newest snapshot of item; ErrNotFound if none.
func (s *Store) LatestSnapshot(ctx context.Context, item data.ItemRef) (data.CountSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot: %w", err)
	}
	if err := item.Validate(); err != nil {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot: %w", err)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.snapshots.byItem[item.String()]
	if len(list) == 0 {
		return data.CountSnapshot{}, fmt.Errorf("latest snapshot %s: %w", item, data.ErrNotFound)
	}
	return list[0], nil
}

// ListSnapshots pages through an item's snapshots, newest batch first. An
// item with no snapshots gives an empty page and no error.
func (s *Store) ListSnapshots(
	ctx context.Context, item data.ItemRef, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	if err := ctx.Err(); err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots: %w", err)
	}
	if err := item.Validate(); err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots: %w", err)
	}
	limit, err := docLimit(p)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots: %w", err)
	}
	start, err := decodeCursor(p.Cursor)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots: %w", err)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.snapshots.byItem[item.String()]
	if start > len(list) {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list snapshots cursor %q: %w", p.Cursor, data.ErrInvalid)
	}
	end := min(start+limit, len(list))
	page := data.Paged[data.CountSnapshot]{Items: make([]data.CountSnapshot, 0, end-start)}
	page.Items = append(page.Items, list[start:end]...)
	if end < len(list) {
		page.Next = encodeCursor(end)
	}
	return page, nil
}

// PutSnapshot stores a snapshot; one per item and batch, write-once: identical
// content is a no-op, different content is ErrConflict. ErrInvalid for an
// invalid item, a zero batch, a negative count, or a suppressed snapshot with a
// count. The batch is stored in UTC.
func (s *Store) PutSnapshot(ctx context.Context, snap data.CountSnapshot) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("put snapshot: %w", err)
	}
	if err := validateSnapshot(snap); err != nil {
		return fmt.Errorf("put snapshot: %w", err)
	}
	snap.Batch = snap.Batch.UTC()
	key := snap.Item.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshots.byItem == nil {
		s.snapshots.byItem = map[string][]data.CountSnapshot{}
	}
	list := s.snapshots.byItem[key]
	// The first index whose batch is not after snap.Batch; list is newest first.
	at := slices.IndexFunc(list, func(c data.CountSnapshot) bool { return !c.Batch.After(snap.Batch) })
	if at < 0 {
		at = len(list)
	}
	if at < len(list) && list[at].Batch.Equal(snap.Batch) {
		if sameSnapshot(list[at], snap) {
			return nil
		}
		return fmt.Errorf("put snapshot %s batch %s: %w", key, snap.Batch, data.ErrConflict)
	}
	s.snapshots.byItem[key] = slices.Insert(list, at, snap)
	return nil
}

// validateSnapshot reports ErrInvalid for a snapshot that cannot be stored.
func validateSnapshot(snap data.CountSnapshot) error {
	if err := snap.Item.Validate(); err != nil {
		return fmt.Errorf("snapshot item: %w", err)
	}
	switch {
	case snap.Batch.IsZero():
		return fmt.Errorf("snapshot %s: zero batch: %w", snap.Item, data.ErrInvalid)
	case snap.Published < 0:
		return fmt.Errorf("snapshot %s published %d: %w", snap.Item, snap.Published, data.ErrInvalid)
	case snap.Suppressed && snap.Published != 0:
		return fmt.Errorf("snapshot %s: suppressed with count %d: %w", snap.Item, snap.Published, data.ErrInvalid)
	case snap.Suppressed && snap.BriefEligible:
		return fmt.Errorf("snapshot %s: suppressed and brief-eligible: %w", snap.Item, data.ErrInvalid)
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

// sameSnapshot reports whether two snapshots of one item and batch carry the
// same content.
func sameSnapshot(a, b data.CountSnapshot) bool {
	return a.Item == b.Item && a.Batch.Equal(b.Batch) && a.Published == b.Published &&
		a.Suppressed == b.Suppressed && a.Bill == b.Bill && a.BriefEligible == b.BriefEligible &&
		a.Threshold == b.Threshold && data.SameShare(a, b)
}

// ListBillSnapshots pages through the snapshots of one bill's items in the
// bill's newest batch, ordered by item kind then id. kind "" keeps every kind.
func (s *Store) ListBillSnapshots(
	ctx context.Context, bill string, kind data.ItemKind, p data.Page,
) (data.Paged[data.CountSnapshot], error) {
	if err := ctx.Err(); err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots: %w", err)
	}
	limit, err := docLimit(p)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots: %w", err)
	}
	start, err := decodeCursor(p.Cursor)
	if err != nil {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots: %w", err)
	}
	s.mu.RLock()
	var every []data.CountSnapshot
	for _, list := range s.snapshots.byItem {
		every = append(every, list...)
	}
	s.mu.RUnlock()
	all := data.BillSnapshots(every, bill, kind)
	if start > len(all) {
		return data.Paged[data.CountSnapshot]{}, fmt.Errorf("list bill snapshots cursor %q: %w", p.Cursor, data.ErrInvalid)
	}
	end := min(start+limit, len(all))
	page := data.Paged[data.CountSnapshot]{Items: make([]data.CountSnapshot, 0, end-start)}
	page.Items = append(page.Items, all[start:end]...)
	if end < len(all) {
		page.Next = encodeCursor(end)
	}
	return page, nil
}
