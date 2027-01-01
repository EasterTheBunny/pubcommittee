package memwrite

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Compile-time check that the memory adapter implements its port.
var _ write.MySignals = (*MySignals)(nil)

// MySignals is the in-memory write.MySignals. Each account's list is one
// write.Sealed, sealed with write.KeyMySignals; no entry is kept in plain text.
type MySignals struct {
	keys   write.Keys
	mu     sync.Mutex
	byAcct map[write.AccountID]write.Sealed
}

// NewMySignals returns an empty store that seals lists with keys.
func NewMySignals(keys write.Keys) *MySignals {
	return &MySignals{keys: keys, byAcct: make(map[write.AccountID]write.Sealed)}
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

// load returns the account's entries, decrypted. An account with no list has
// none and no error. Callers hold m.mu.
func (m *MySignals) load(ctx context.Context, acct write.AccountID) ([]write.MySignalEntry, error) {
	s, ok := m.byAcct[acct]
	if !ok {
		return []write.MySignalEntry{}, nil
	}
	plain, err := m.keys.Decrypt(ctx, write.KeyMySignals, s)
	if err != nil {
		return nil, fmt.Errorf("my signals: open: %w: %w", data.ErrInvalid, err)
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

// store seals entries as the account's list, sorted by item. Callers hold m.mu.
func (m *MySignals) store(ctx context.Context, acct write.AccountID, entries []write.MySignalEntry) error {
	if entries == nil {
		entries = []write.MySignalEntry{}
	}
	slices.SortFunc(entries, compareEntries)
	plain, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("my signals: marshal: %w", err)
	}
	sealed, err := m.keys.Encrypt(ctx, write.KeyMySignals, plain)
	if err != nil {
		return fmt.Errorf("my signals: seal: %w", err)
	}
	m.byAcct[acct] = sealed
	return nil
}

// Put adds or replaces the entry for the item in the person's list.
// ErrInvalid for an empty account, an invalid item, or an unknown value.
func (m *MySignals) Put(ctx context.Context, acct write.AccountID, e write.MySignalEntry) error {
	if err := validateMySignal(acct, e); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := m.load(ctx, acct)
	if err != nil {
		return err
	}
	return m.store(ctx, acct, withEntry(entries, e))
}

// Remove deletes the entry for the item; data.ErrNotFound if the person has none.
func (m *MySignals) Remove(ctx context.Context, acct write.AccountID, item data.ItemRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := m.load(ctx, acct)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(entries, func(e write.MySignalEntry) bool { return e.Item == item })
	if len(kept) == len(entries) {
		return fmt.Errorf("my signals: remove %s: %w", item.String(), data.ErrNotFound)
	}
	return m.store(ctx, acct, kept)
}

// List returns the person's entries ordered by item; empty if none.
// data.ErrInvalid when the stored list cannot be decrypted.
func (m *MySignals) List(ctx context.Context, acct write.AccountID) ([]write.MySignalEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := m.load(ctx, acct)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, compareEntries)
	return entries, nil
}

// DeleteAll removes the person's list; a no-op if none.
func (m *MySignals) DeleteAll(_ context.Context, acct write.AccountID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.byAcct, acct)
	return nil
}
