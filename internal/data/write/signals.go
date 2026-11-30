package write

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// SignalValue is the value of a signal.
type SignalValue string

// Signal values. Support-only items (suggestions, markup requests, rider
// tags, Oppose reasons) use SignalSupport.
const (
	SignalSupport SignalValue = "support"
	SignalOppose  SignalValue = "oppose"
)

// Signal is one person's signal on one item. It holds no account id: the
// only link to a person is Key, which needs the signal key to recompute.
type Signal struct {
	Key          SignalKey    `json:"key"`
	Item         data.ItemRef `json:"item"`
	Value        SignalValue  `json:"value"`
	TierAtSignal Tier         `json:"tier_at_signal"`
	CreatedDay   time.Time    `json:"created_day"` // UTC midnight
	Withdrawn    bool         `json:"withdrawn"`
}

// Validate reports ErrInvalid for a zero key, bad item, or unknown value.
func (s Signal) Validate() error {
	if s.Key.IsZero() {
		return fmt.Errorf("signal: empty key: %w", data.ErrInvalid)
	}
	if err := s.Item.Validate(); err != nil {
		return fmt.Errorf("signal: %w", err)
	}
	if s.Value != SignalSupport && s.Value != SignalOppose {
		return fmt.Errorf("signal value %q: %w", s.Value, data.ErrInvalid)
	}
	return nil
}

// Change is a set of signal changes made together by Signals.Apply.
type Change struct {
	// Set holds signals to store, each as Replace does.
	Set []Signal
	// Withdraw holds keys to withdraw; a key with no signal is skipped, not an error.
	Withdraw []SignalKey
}

// Totals are exact counts of active signals of one item.
type Totals struct {
	Support int `json:"support"`
	Oppose  int `json:"oppose"`
}

// Signals is the signal ledger (private SQL). No method takes an account id.
type Signals interface {
	// Create stores a signal. A second signal with the same key (the same
	// person on the same item) is ErrConflict, unless the stored one is
	// withdrawn: then it becomes active again with the new value, tier,
	// and day.
	Create(ctx context.Context, s Signal) error
	// Get returns the signal with the key, withdrawn or not; ErrNotFound if none.
	Get(ctx context.Context, key SignalKey) (Signal, error)
	// Replace sets the signal of the key to s, active, in one atomic step:
	// whether none, an active one with another value, or a withdrawn one is
	// stored, no reader sees the person without a signal in between. It is
	// how a person's bill signal is switched between support and oppose.
	// Unlike Create it never answers ErrConflict.
	Replace(ctx context.Context, s Signal) error
	// Apply makes every change of c in one atomic step: no reader sees some of
	// them and not the others. It is how an Oppose and its reason tags and
	// rider picks are written, switched, or cleared together (M2-23).
	Apply(ctx context.Context, c Change) error
	// Withdraw marks the signal withdrawn; withdrawing a withdrawn signal is
	// a no-op; ErrNotFound if none.
	Withdraw(ctx context.Context, key SignalKey) error
	// Aggregate returns exact totals of active signals of an item created
	// on or before the day until. Never exposed to the read path.
	Aggregate(ctx context.Context, item data.ItemRef, until time.Time) (Totals, error)
	// ListItems pages through the distinct items that have at least one
	// signal, withdrawn included, ordered by kind then id, for the batcher.
	ListItems(ctx context.Context, p data.Page) (data.Paged[data.ItemRef], error)
	// ListForItem pages through every signal of an item, withdrawn included,
	// ordered by key, for audit export.
	ListForItem(ctx context.Context, item data.ItemRef, p data.Page) (data.Paged[Signal], error)
}

// MySignalEntry is one item a person has signalled and the value.
type MySignalEntry struct {
	Item  data.ItemRef `json:"item"`
	Value SignalValue  `json:"value"`
}

// MySignals lets a person list their own signals. The adapter encrypts the
// list with KeyMySignals, so a copy of the database holds no readable list.
type MySignals interface {
	// Put adds or replaces the entry for the item in the person's list.
	Put(ctx context.Context, acct AccountID, e MySignalEntry) error
	// Remove deletes the entry; ErrNotFound if the person has none for the item.
	Remove(ctx context.Context, acct AccountID, item data.ItemRef) error
	// List returns the person's entries ordered by item; empty if none.
	// ErrInvalid when the stored list cannot be decrypted.
	List(ctx context.Context, acct AccountID) ([]MySignalEntry, error)
	// DeleteAll removes the person's list; a no-op if none.
	DeleteAll(ctx context.Context, acct AccountID) error
}

// RequestReason is the optional reason given with a markup request. It has no
// account id and is never published.
type RequestReason struct {
	Key        SignalKey    `json:"key"` // the signal key of the markup request
	Bill       data.BillRef `json:"bill"`
	Reason     string       `json:"reason"`
	CreatedDay time.Time    `json:"created_day"`
}

// RequestReasons stores request reasons, shown to stewards without names.
type RequestReasons interface {
	// Put stores or replaces the reason of a request.
	Put(ctx context.Context, r RequestReason) error
	// Delete removes the reason of a request; a no-op if none.
	Delete(ctx context.Context, key SignalKey) error
	// ListForBill pages through the reasons of a bill, ordered by key.
	ListForBill(ctx context.Context, bill data.BillRef, p data.Page) (data.Paged[RequestReason], error)
}

// PushSubscription is one opted-in device. The adapter encrypts Endpoint and
// the keys with KeyPush. It holds no item ids.
type PushSubscription struct {
	ID         string    `json:"id"`
	AccountID  AccountID `json:"account_id"`
	Endpoint   string    `json:"endpoint"`
	P256DH     string    `json:"p256dh"`
	Auth       string    `json:"auth"`
	CreatedDay time.Time `json:"created_day"`
	LastOKDay  time.Time `json:"last_ok_day"`
}

// PushSubscriptions stores device subscriptions.
type PushSubscriptions interface {
	// Put stores or replaces a subscription by id; ErrInvalid for an empty
	// id, account, or endpoint.
	Put(ctx context.Context, s PushSubscription) error
	// Delete removes one subscription; ErrNotFound if none.
	Delete(ctx context.Context, id string) error
	// DeleteForAccount removes every subscription of an account and returns how many.
	DeleteForAccount(ctx context.Context, acct AccountID) (int, error)
	// ListForAccount returns the account's subscriptions, decrypted, by id.
	ListForAccount(ctx context.Context, acct AccountID) ([]PushSubscription, error)
	// MarkOK records the day a push last succeeded; ErrNotFound if none.
	MarkOK(ctx context.Context, id string, day time.Time) error
	// ListAccounts pages through accounts that have at least one
	// subscription, ordered by id, for job-notify.
	ListAccounts(ctx context.Context, p data.Page) (data.Paged[AccountID], error)
}

// NotifyState is where a person's inbox and device notifications are up to.
type NotifyState struct {
	AccountID       AccountID `json:"account_id"`
	LastEventCursor string    `json:"last_event_cursor"`
	LastReadCursor  string    `json:"last_read_cursor"`
}

// NotifyStates stores notify state.
type NotifyStates interface {
	// Get returns the state; an account with none has empty cursors and no error.
	Get(ctx context.Context, acct AccountID) (NotifyState, error)
	// Put replaces the state.
	Put(ctx context.Context, s NotifyState) error
	// Delete removes the state; a no-op if none.
	Delete(ctx context.Context, acct AccountID) error
}
