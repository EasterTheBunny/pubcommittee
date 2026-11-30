package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Signals is the signal ledger on PostgreSQL. It implements write.Signals.
type Signals struct{ db *DB }

var _ write.Signals = (*Signals)(nil)

// NewSignals returns the signal ledger of db.
func NewSignals(db *DB) *Signals { return &Signals{db: db} }

// createSignalSQL stores a signal, or revives a withdrawn one. An active row
// with the same key matches no WHERE, so RowsAffected is 0 and it is unchanged.
const createSignalSQL = `INSERT INTO signals
    (signal_key, signal_key_ver, item_kind, item_id, value, tier_at_signal, created_day, withdrawn)
VALUES ($1, $2, $3, $4, $5, $6, $7, false)
ON CONFLICT (signal_key) DO UPDATE SET value = EXCLUDED.value, tier_at_signal = EXCLUDED.tier_at_signal,
    created_day = EXCLUDED.created_day, signal_key_ver = EXCLUDED.signal_key_ver, item_kind = EXCLUDED.item_kind,
    item_id = EXCLUDED.item_id, withdrawn = false
WHERE signals.withdrawn`

// signalColumns lists the columns scanSignal reads, in its order.
const signalColumns = `signal_key, signal_key_ver, item_kind, item_id, value, tier_at_signal, created_day, withdrawn`

// Create stores a signal. A stored active signal with the same key is
// data.ErrConflict and is not changed; a withdrawn one becomes active again
// with the new value, tier, and day.
func (s *Signals) Create(ctx context.Context, sig write.Signal) error {
	if err := sig.Validate(); err != nil {
		return fmt.Errorf("create signal: %w", mapErr(err))
	}
	hex, ver := keyedParts(sig.Key)
	tag, err := s.db.pool.Exec(ctx, createSignalSQL, hex, ver, string(sig.Item.Kind), sig.Item.ID,
		string(sig.Value), int(sig.TierAtSignal), day(sig.CreatedDay))
	if err != nil {
		return fmt.Errorf("create signal: %w", mapErr(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("create signal %s: %w", sig.Key.Hex, mapErr(data.ErrConflict))
	}
	return nil
}

// replaceSignalSQL sets the signal of a key whatever is stored: one statement,
// so no reader sees the person without a signal between the old and the new.
const replaceSignalSQL = `INSERT INTO signals
    (signal_key, signal_key_ver, item_kind, item_id, value, tier_at_signal, created_day, withdrawn)
VALUES ($1, $2, $3, $4, $5, $6, $7, false)
ON CONFLICT (signal_key) DO UPDATE SET value = EXCLUDED.value, tier_at_signal = EXCLUDED.tier_at_signal,
    created_day = EXCLUDED.created_day, signal_key_ver = EXCLUDED.signal_key_ver, item_kind = EXCLUDED.item_kind,
    item_id = EXCLUDED.item_id, withdrawn = false`

// Replace sets the signal of the key to sig, active, in one statement.
func (s *Signals) Replace(ctx context.Context, sig write.Signal) error {
	if err := sig.Validate(); err != nil {
		return fmt.Errorf("replace signal: %w", mapErr(err))
	}
	hex, ver := keyedParts(sig.Key)
	if _, err := s.db.pool.Exec(ctx, replaceSignalSQL, hex, ver, string(sig.Item.Kind), sig.Item.ID,
		string(sig.Value), int(sig.TierAtSignal), day(sig.CreatedDay)); err != nil {
		return fmt.Errorf("replace signal: %w", mapErr(err))
	}
	return nil
}

// Apply makes the changes of c in one transaction.
func (s *Signals) Apply(ctx context.Context, c write.Change) error {
	for _, sig := range c.Set {
		if err := sig.Validate(); err != nil {
			return fmt.Errorf("apply signals: %w", mapErr(err))
		}
	}
	err := s.db.inTx(ctx, func(tx pgx.Tx) error {
		for _, sig := range c.Set {
			hex, ver := keyedParts(sig.Key)
			if _, err := tx.Exec(ctx, replaceSignalSQL, hex, ver, string(sig.Item.Kind), sig.Item.ID,
				string(sig.Value), int(sig.TierAtSignal), day(sig.CreatedDay)); err != nil {
				return mapErr(err)
			}
		}
		for _, key := range c.Withdraw {
			if _, err := tx.Exec(ctx, `UPDATE signals SET withdrawn = true WHERE signal_key = $1`, key.Hex); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("apply signals: %w", err)
	}
	return nil
}

// listItemsSQL pages the distinct items with a signal by "kind/id" in byte
// order. The cursor clause is skipped on the first page (hasCursor false).
const listItemsSQL = `SELECT item_kind, item_id FROM signals
WHERE NOT $1 OR (item_kind || '/' || item_id) COLLATE "C" > $2 COLLATE "C"
GROUP BY item_kind, item_id
ORDER BY (item_kind || '/' || item_id) COLLATE "C" LIMIT $3`

// ListItems pages through the distinct items with at least one signal,
// withdrawn included, ordered by kind then id.
func (s *Signals) ListItems(ctx context.Context, p data.Page) (data.Paged[data.ItemRef], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[data.ItemRef]{}, fmt.Errorf("list signal items: %w", mapErr(err))
	}
	limit := pageLimit(p)
	items, err := queryAll(ctx, s.db.pool, func(r scanner) (data.ItemRef, error) {
		var kind, id string
		if err := r.Scan(&kind, &id); err != nil {
			return data.ItemRef{}, fmt.Errorf("scan item: %w", err)
		}
		return itemRef(kind, id), nil
	}, listItemsSQL, hasCursor, after, limit+1)
	if err != nil {
		return data.Paged[data.ItemRef]{}, fmt.Errorf("list signal items: %w", mapErr(err))
	}
	return keysetPage(items, limit, data.ItemRef.String), nil
}

// Get returns the signal with the key, withdrawn or not; data.ErrNotFound if none.
func (s *Signals) Get(ctx context.Context, key write.SignalKey) (write.Signal, error) {
	row := s.db.pool.QueryRow(ctx, `SELECT `+signalColumns+` FROM signals WHERE signal_key = $1`, key.Hex)
	sig, err := scanSignal(row)
	if err != nil {
		return write.Signal{}, fmt.Errorf("get signal: %w", mapErr(err))
	}
	return sig, nil
}

// Withdraw marks the signal withdrawn. Withdrawing a withdrawn signal is a
// no-op; data.ErrNotFound if none.
func (s *Signals) Withdraw(ctx context.Context, key write.SignalKey) error {
	tag, err := s.db.pool.Exec(ctx, `UPDATE signals SET withdrawn = true WHERE signal_key = $1`, key.Hex)
	if err != nil {
		return fmt.Errorf("withdraw signal: %w", mapErr(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("withdraw signal %s: %w", key.Hex, mapErr(data.ErrNotFound))
	}
	return nil
}

// aggregateSQL counts active signals of one item created on or before a day.
const aggregateSQL = `SELECT count(*) FILTER (WHERE value = 'support'), count(*) FILTER (WHERE value = 'oppose')
FROM signals WHERE item_kind = $1 AND item_id = $2 AND NOT withdrawn AND created_day <= $3`

// Aggregate returns the totals of active signals of the item created on or
// before the day until.
func (s *Signals) Aggregate(ctx context.Context, item data.ItemRef, until time.Time) (write.Totals, error) {
	var t write.Totals
	err := s.db.pool.QueryRow(ctx, aggregateSQL, string(item.Kind), item.ID, day(until)).Scan(&t.Support, &t.Oppose)
	if err != nil {
		return write.Totals{}, fmt.Errorf("aggregate signals of %s: %w", item.String(), mapErr(err))
	}
	return t, nil
}

// listSignalsSQL pages the signals of one item by key. The cursor clause is
// skipped on the first page (hasCursor false).
const listSignalsSQL = `SELECT ` + signalColumns + ` FROM signals
WHERE item_kind = $1 AND item_id = $2 AND (NOT $3 OR signal_key > $4)
ORDER BY signal_key LIMIT $5`

// ListForItem pages through every signal of the item, withdrawn included,
// ordered by key.
func (s *Signals) ListForItem(ctx context.Context, item data.ItemRef, p data.Page) (data.Paged[write.Signal], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[write.Signal]{}, fmt.Errorf("list signals of %s: %w", item.String(), mapErr(err))
	}
	limit := pageLimit(p)
	sigs, err := queryAll(ctx, s.db.pool, scanSignal, listSignalsSQL,
		string(item.Kind), item.ID, hasCursor, after, limit+1)
	if err != nil {
		return data.Paged[write.Signal]{}, fmt.Errorf("list signals of %s: %w", item.String(), mapErr(err))
	}
	return keysetPage(sigs, limit, func(sig write.Signal) string { return sig.Key.Hex }), nil
}

// scanner is what a pgx row and a pgx rows value both offer.
type scanner interface {
	Scan(dest ...any) error
}

// scanSignal reads one row of signalColumns.
func scanSignal(r scanner) (write.Signal, error) {
	var (
		hex, kind, id, value string
		ver, tier            int
		created              time.Time
		withdrawn            bool
	)
	if err := r.Scan(&hex, &ver, &kind, &id, &value, &tier, &created, &withdrawn); err != nil {
		return write.Signal{}, fmt.Errorf("scan signal: %w", err)
	}
	return write.Signal{
		Key:          keyedOf(hex, ver),
		Item:         itemRef(kind, id),
		Value:        write.SignalValue(value),
		TierAtSignal: write.Tier(tier),
		CreatedDay:   day(created),
		Withdrawn:    withdrawn,
	}, nil
}

// queryAll runs a query and scans every row with scan. Driver errors are
// returned mapped; the caller adds context.
func queryAll[T any](
	ctx context.Context, q querier, scan func(scanner) (T, error), sql string, args ...any,
) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, mapErr(err)
		}
		out = append(out, v)
	}
	return out, mapErr(rows.Err())
}

// afterCursor returns the key the page starts after. hasCursor is false for
// the first page.
func afterCursor(c string) (after string, hasCursor bool, err error) {
	parts, ok, err := decodeCursor(c)
	if err != nil || !ok {
		return "", false, err
	}
	return parts[0], true, nil
}

// keysetPage trims a fetch of limit+1 rows to one page. Next names the last
// row of the page, and is empty when no row remains.
func keysetPage[T any](items []T, limit int, keyOf func(T) string) data.Paged[T] {
	if len(items) <= limit {
		return data.Paged[T]{Items: items}
	}
	items = items[:limit]
	return data.Paged[T]{Items: items, Next: encodeCursor(keyOf(items[limit-1]))}
}
