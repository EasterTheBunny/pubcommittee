package postgres

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Compile-time check that the MySignals adapter implements its port.
var _ write.MySignals = (*MySignals)(nil)

// MySignals is the Postgres write.MySignals. The whole list of one account is
// one row of my_signals, sealed with write.KeyMySignals, so the table holds no
// readable list.
type MySignals struct {
	db   *DB
	keys write.Keys
}

// NewMySignals returns a MySignals on db that seals lists with keys.
func NewMySignals(db *DB, keys write.Keys) *MySignals {
	return &MySignals{db: db, keys: keys}
}

// validateMySignal reports ErrInvalid for an empty account, an invalid item,
// or a value that is neither support nor oppose.
func validateMySignal(acct write.AccountID, e write.MySignalEntry) error {
	if acct == "" {
		return fmt.Errorf("my signals: empty account id: %w", data.ErrInvalid)
	}
	if err := e.Item.Validate(); err != nil {
		return fmt.Errorf("my signals: %w", err)
	}
	if e.Value != write.SignalSupport && e.Value != write.SignalOppose {
		return fmt.Errorf("my signals: value %q: %w", e.Value, data.ErrInvalid)
	}
	return nil
}

// compareEntries orders entries by item, as Item.String() does.
func compareEntries(a, b write.MySignalEntry) int {
	return cmp.Compare(a.Item.String(), b.Item.String())
}

// withEntry returns entries with the entry for e.Item replaced by e, or e added.
func withEntry(entries []write.MySignalEntry, e write.MySignalEntry) []write.MySignalEntry {
	for i := range entries {
		if entries[i].Item == e.Item {
			entries[i] = e
			return entries
		}
	}
	return append(entries, e)
}

// loadList returns the account's entries, decrypted. An account with no row
// has an empty list and no error. data.ErrInvalid when the row cannot be opened.
func loadList(ctx context.Context, q querier, keys write.Keys, acct write.AccountID) ([]write.MySignalEntry, error) {
	var blob []byte
	var ver int
	err := q.QueryRow(ctx,
		`SELECT items_encrypted, key_ver FROM my_signals WHERE account_id = $1`, string(acct),
	).Scan(&blob, &ver)
	if errors.Is(err, pgx.ErrNoRows) {
		return []write.MySignalEntry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("my signals: read: %w", mapErr(err))
	}
	plain, err := keys.Decrypt(ctx, write.KeyMySignals, write.Sealed{Version: ver, Data: blob})
	if err != nil {
		return nil, fmt.Errorf("my signals: open: %w", mapErr(err))
	}
	var entries []write.MySignalEntry
	if uerr := json.Unmarshal(plain, &entries); uerr != nil {
		return nil, fmt.Errorf("my signals: decode: %w", data.ErrInvalid)
	}
	if entries == nil {
		entries = []write.MySignalEntry{}
	}
	return entries, nil
}

// storeList seals entries, sorted by item, as the account's row. The upsert
// replaces any earlier row of the account.
func storeList(
	ctx context.Context, tx pgx.Tx, keys write.Keys, acct write.AccountID, entries []write.MySignalEntry,
) error {
	if entries == nil {
		entries = []write.MySignalEntry{}
	}
	slices.SortFunc(entries, compareEntries)
	plain, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("my signals: marshal: %w", err)
	}
	sealed, err := keys.Encrypt(ctx, write.KeyMySignals, plain)
	if err != nil {
		return fmt.Errorf("my signals: seal: %w", mapErr(err))
	}
	_, err = tx.Exec(ctx, `INSERT INTO my_signals (account_id, items_encrypted, key_ver) VALUES ($1, $2, $3)
ON CONFLICT (account_id) DO UPDATE SET items_encrypted = EXCLUDED.items_encrypted, key_ver = EXCLUDED.key_ver`,
		string(acct), sealed.Data, sealed.Version)
	if err != nil {
		return fmt.Errorf("my signals: write: %w", mapErr(err))
	}
	return nil
}

// mutate is one read-modify-write of the account's list in one transaction,
// serialized per account by an advisory lock. change returns the new list, or
// an error that aborts the transaction.
func (m *MySignals) mutate(
	ctx context.Context, acct write.AccountID,
	change func([]write.MySignalEntry) ([]write.MySignalEntry, error),
) error {
	return m.db.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockKey(ctx, tx, "my_signals/"+string(acct)); err != nil {
			return err
		}
		entries, err := loadList(ctx, tx, m.keys, acct)
		if err != nil {
			return err
		}
		next, err := change(entries)
		if err != nil {
			return err
		}
		return storeList(ctx, tx, m.keys, acct, next)
	})
}

// Put adds or replaces the entry for the item in the person's list.
// ErrInvalid for an empty account, an invalid item, or an unknown value.
func (m *MySignals) Put(ctx context.Context, acct write.AccountID, e write.MySignalEntry) error {
	if err := validateMySignal(acct, e); err != nil {
		return fmt.Errorf("put my signal: %w", mapErr(err))
	}
	err := m.mutate(ctx, acct, func(entries []write.MySignalEntry) ([]write.MySignalEntry, error) {
		return withEntry(entries, e), nil
	})
	if err != nil {
		return fmt.Errorf("put my signal: %w", mapErr(err))
	}
	return nil
}

// Remove deletes the entry for the item; data.ErrNotFound if the person has none.
func (m *MySignals) Remove(ctx context.Context, acct write.AccountID, item data.ItemRef) error {
	err := m.mutate(ctx, acct, func(entries []write.MySignalEntry) ([]write.MySignalEntry, error) {
		kept := slices.DeleteFunc(entries, func(e write.MySignalEntry) bool { return e.Item == item })
		if len(kept) == len(entries) {
			return nil, fmt.Errorf("remove %s: %w", item.String(), data.ErrNotFound)
		}
		return kept, nil
	})
	if err != nil {
		return fmt.Errorf("remove my signal: %w", mapErr(err))
	}
	return nil
}

// List returns the person's entries ordered by item; empty if none.
// data.ErrInvalid when the stored list cannot be decrypted.
func (m *MySignals) List(ctx context.Context, acct write.AccountID) ([]write.MySignalEntry, error) {
	entries, err := loadList(ctx, m.db.pool, m.keys, acct)
	if err != nil {
		return nil, fmt.Errorf("list my signals: %w", mapErr(err))
	}
	slices.SortFunc(entries, compareEntries)
	return entries, nil
}

// DeleteAll removes the person's list; a no-op if none.
func (m *MySignals) DeleteAll(ctx context.Context, acct write.AccountID) error {
	err := m.db.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockKey(ctx, tx, "my_signals/"+string(acct)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM my_signals WHERE account_id = $1`, string(acct)); err != nil {
			return fmt.Errorf("my signals: delete: %w", mapErr(err))
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("delete my signals: %w", mapErr(err))
	}
	return nil
}
