// Package writeports wraps the private write ports (internal/data/write) with
// the same timing as internal/telemetry/wrap.go. It is its own package because
// internal/telemetry is linked into read-api, which must not import
// internal/data/write (test/ci/deps.sh).
package writeports

import (
	"context"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
)

// timer records one private port operation on return. It mirrors the
// unexported timer in package telemetry. Use:
//
//	defer w.t.start(ctx, "Accounts", "Get", &err)()
type timer struct {
	ins     *telemetry.Instruments
	adapter string
}

func (t timer) start(ctx context.Context, port, op string, err *error) func() {
	begin := time.Now()
	return func() { t.ins.RecordData(ctx, port, op, t.adapter, data.Outcome(*err), time.Since(begin)) }
}

// failed adds the operation to an error; errors.Is still sees the cause.
func failed(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", op, err)
}

// WrapPrivate wraps every private port of p so each operation records
// pubcommittee.data.operation.duration with the adapter name (the adapter
// package, for example "memwrite"). A nil port stays nil: an adapter that
// stores none leaves the port unset.
func WrapPrivate(ins *telemetry.Instruments, adapter string, p write.PrivatePorts) write.PrivatePorts {
	tm := timer{ins: ins, adapter: adapter}
	return write.PrivatePorts{
		Accounts:          wrapAccounts(tm, p.Accounts),
		Identities:        wrapIdentities(tm, p.Identities),
		Sessions:          wrapSessions(tm, p.Sessions),
		SignIns:           wrapSignIns(tm, p.SignIns),
		Roles:             wrapRoles(tm, p.Roles),
		Signals:           wrapSignals(tm, p.Signals),
		Reviewers:         wrapReviewers(tm, p.Reviewers),
		MySignals:         wrapMySignals(tm, p.MySignals),
		RequestReasons:    wrapRequestReasons(tm, p.RequestReasons),
		PushSubscriptions: wrapPushSubscriptions(tm, p.PushSubscriptions),
		NotifyStates:      wrapNotifyStates(tm, p.NotifyStates),
		Rekeyer:           wrapRekeyer(tm, p.Rekeyer),
		Keys:              wrapKeys(tm, p.Keys),
	}
}

func wrapAccounts(t timer, n write.Accounts) write.Accounts {
	if n == nil {
		return nil
	}
	return timedAccounts{t, n}
}

func wrapIdentities(t timer, n write.Identities) write.Identities {
	if n == nil {
		return nil
	}
	return timedIdentities{t, n}
}

func wrapSessions(t timer, n write.Sessions) write.Sessions {
	if n == nil {
		return nil
	}
	return timedSessions{t, n}
}

func wrapSignIns(t timer, n write.SignIns) write.SignIns {
	if n == nil {
		return nil
	}
	return timedSignIns{t, n}
}

func wrapRoles(t timer, n write.Roles) write.Roles {
	if n == nil {
		return nil
	}
	return timedRoles{t, n}
}

func wrapSignals(t timer, n write.Signals) write.Signals {
	if n == nil {
		return nil
	}
	return timedSignals{t, n}
}

func wrapMySignals(t timer, n write.MySignals) write.MySignals {
	if n == nil {
		return nil
	}
	return timedMySignals{t, n}
}

func wrapRequestReasons(t timer, n write.RequestReasons) write.RequestReasons {
	if n == nil {
		return nil
	}
	return timedRequestReasons{t, n}
}

func wrapPushSubscriptions(t timer, n write.PushSubscriptions) write.PushSubscriptions {
	if n == nil {
		return nil
	}
	return timedPushSubscriptions{t, n}
}

func wrapNotifyStates(t timer, n write.NotifyStates) write.NotifyStates {
	if n == nil {
		return nil
	}
	return timedNotifyStates{t, n}
}

func wrapKeys(t timer, n write.Keys) write.Keys {
	if n == nil {
		return nil
	}
	return timedKeys{t, n}
}

type timedAccounts struct {
	t timer
	n write.Accounts
}

func (w timedAccounts) Create(ctx context.Context, a write.Account) (err error) {
	defer w.t.start(ctx, "Accounts", "Create", &err)()
	return failed("accounts create", w.n.Create(ctx, a))
}

func (w timedAccounts) Get(ctx context.Context, id write.AccountID) (a write.Account, err error) {
	defer w.t.start(ctx, "Accounts", "Get", &err)()
	a, err = w.n.Get(ctx, id)
	return a, failed("accounts get", err)
}

func (w timedAccounts) Update(
	ctx context.Context, id write.AccountID, u write.AccountUpdate,
) (a write.Account, err error) {
	defer w.t.start(ctx, "Accounts", "Update", &err)()
	a, err = w.n.Update(ctx, id, u)
	return a, failed("accounts update", err)
}

func (w timedAccounts) Delete(ctx context.Context, id write.AccountID) (err error) {
	defer w.t.start(ctx, "Accounts", "Delete", &err)()
	return failed("accounts delete", w.n.Delete(ctx, id))
}

func (w timedAccounts) List(ctx context.Context, p data.Page) (r data.Paged[write.AccountID], err error) {
	defer w.t.start(ctx, "Accounts", "List", &err)()
	r, err = w.n.List(ctx, p)
	return r, failed("accounts list", err)
}

type timedIdentities struct {
	t timer
	n write.Identities
}

func (w timedIdentities) Resolve(
	ctx context.Context, provider write.Provider, subject data.Keyed, fresh write.Account,
) (acct write.Account, created bool, err error) {
	defer w.t.start(ctx, "Identities", "Resolve", &err)()
	acct, created, err = w.n.Resolve(ctx, provider, subject, fresh)
	return acct, created, failed("identities resolve", err)
}

func (w timedIdentities) Link(ctx context.Context, id write.Identity) (err error) {
	defer w.t.start(ctx, "Identities", "Link", &err)()
	return failed("identities link", w.n.Link(ctx, id))
}

func (w timedIdentities) ListForAccount(ctx context.Context, acct write.AccountID) (r []write.Identity, err error) {
	defer w.t.start(ctx, "Identities", "ListForAccount", &err)()
	r, err = w.n.ListForAccount(ctx, acct)
	return r, failed("identities list", err)
}

type timedSessions struct {
	t timer
	n write.Sessions
}

func (w timedSessions) Create(ctx context.Context, s write.Session) (err error) {
	defer w.t.start(ctx, "Sessions", "Create", &err)()
	return failed("sessions create", w.n.Create(ctx, s))
}

func (w timedSessions) Get(ctx context.Context, id string, now time.Time) (s write.Session, err error) {
	defer w.t.start(ctx, "Sessions", "Get", &err)()
	s, err = w.n.Get(ctx, id, now)
	return s, failed("sessions get", err)
}

func (w timedSessions) Delete(ctx context.Context, id string) (err error) {
	defer w.t.start(ctx, "Sessions", "Delete", &err)()
	return failed("sessions delete", w.n.Delete(ctx, id))
}

func (w timedSessions) DeleteByHash(ctx context.Context, hash string) (err error) {
	defer w.t.start(ctx, "Sessions", "DeleteByHash", &err)()
	return failed("sessions delete by hash", w.n.DeleteByHash(ctx, hash))
}

func (w timedSessions) DeleteForAccount(ctx context.Context, acct write.AccountID) (n int, err error) {
	defer w.t.start(ctx, "Sessions", "DeleteForAccount", &err)()
	n, err = w.n.DeleteForAccount(ctx, acct)
	return n, failed("sessions delete for account", err)
}

func (w timedSessions) DeleteExpired(ctx context.Context, now time.Time) (n int, err error) {
	defer w.t.start(ctx, "Sessions", "DeleteExpired", &err)()
	n, err = w.n.DeleteExpired(ctx, now)
	return n, failed("sessions delete expired", err)
}

type timedSignIns struct {
	t timer
	n write.SignIns
}

func (w timedSignIns) Create(ctx context.Context, s write.SignIn) (err error) {
	defer w.t.start(ctx, "SignIns", "Create", &err)()
	return failed("sign-ins create", w.n.Create(ctx, s))
}

func (w timedSignIns) Take(ctx context.Context, key string, now time.Time) (s write.SignIn, err error) {
	defer w.t.start(ctx, "SignIns", "Take", &err)()
	s, err = w.n.Take(ctx, key, now)
	return s, failed("sign-ins take", err)
}

func (w timedSignIns) DeleteExpired(ctx context.Context, now time.Time) (n int, err error) {
	defer w.t.start(ctx, "SignIns", "DeleteExpired", &err)()
	n, err = w.n.DeleteExpired(ctx, now)
	return n, failed("sign-ins delete expired", err)
}

type timedRoles struct {
	t timer
	n write.Roles
}

func (w timedRoles) Grant(ctx context.Context, g write.RoleGrant) (err error) {
	defer w.t.start(ctx, "Roles", "Grant", &err)()
	return failed("roles grant", w.n.Grant(ctx, g))
}

func (w timedRoles) Revoke(ctx context.Context, id string, end time.Time) (err error) {
	defer w.t.start(ctx, "Roles", "Revoke", &err)()
	return failed("roles revoke", w.n.Revoke(ctx, id, end))
}

func (w timedRoles) ListForAccount(ctx context.Context, acct write.AccountID) (r []write.RoleGrant, err error) {
	defer w.t.start(ctx, "Roles", "ListForAccount", &err)()
	r, err = w.n.ListForAccount(ctx, acct)
	return r, failed("roles list for account", err)
}

func (w timedRoles) ListActive(
	ctx context.Context, role write.Role, at time.Time, p data.Page,
) (r data.Paged[write.RoleGrant], err error) {
	defer w.t.start(ctx, "Roles", "ListActive", &err)()
	r, err = w.n.ListActive(ctx, role, at, p)
	return r, failed("roles list active", err)
}

type timedSignals struct {
	t timer
	n write.Signals
}

func (w timedSignals) Create(ctx context.Context, s write.Signal) (err error) {
	defer w.t.start(ctx, "Signals", "Create", &err)()
	return failed("signals create", w.n.Create(ctx, s))
}

func (w timedSignals) Replace(ctx context.Context, s write.Signal) (err error) {
	defer w.t.start(ctx, "Signals", "Replace", &err)()
	return failed("signals replace", w.n.Replace(ctx, s))
}

func (w timedSignals) Apply(ctx context.Context, c write.Change) (err error) {
	defer w.t.start(ctx, "Signals", "Apply", &err)()
	return failed("signals apply", w.n.Apply(ctx, c))
}

func (w timedSignals) ListItems(ctx context.Context, p data.Page) (r data.Paged[data.ItemRef], err error) {
	defer w.t.start(ctx, "Signals", "ListItems", &err)()
	r, err = w.n.ListItems(ctx, p)
	return r, failed("signals list items", err)
}

func (w timedSignals) Get(ctx context.Context, key write.SignalKey) (s write.Signal, err error) {
	defer w.t.start(ctx, "Signals", "Get", &err)()
	s, err = w.n.Get(ctx, key)
	return s, failed("signals get", err)
}

func (w timedSignals) Withdraw(ctx context.Context, key write.SignalKey) (err error) {
	defer w.t.start(ctx, "Signals", "Withdraw", &err)()
	return failed("signals withdraw", w.n.Withdraw(ctx, key))
}

func (w timedSignals) Aggregate(
	ctx context.Context, item data.ItemRef, until time.Time,
) (r write.Totals, err error) {
	defer w.t.start(ctx, "Signals", "Aggregate", &err)()
	r, err = w.n.Aggregate(ctx, item, until)
	return r, failed("signals aggregate", err)
}

func (w timedSignals) ListForItem(
	ctx context.Context, item data.ItemRef, p data.Page,
) (r data.Paged[write.Signal], err error) {
	defer w.t.start(ctx, "Signals", "ListForItem", &err)()
	r, err = w.n.ListForItem(ctx, item, p)
	return r, failed("signals list for item", err)
}

type timedMySignals struct {
	t timer
	n write.MySignals
}

func (w timedMySignals) Put(ctx context.Context, acct write.AccountID, e write.MySignalEntry) (err error) {
	defer w.t.start(ctx, "MySignals", "Put", &err)()
	return failed("my signals put", w.n.Put(ctx, acct, e))
}

func (w timedMySignals) Remove(ctx context.Context, acct write.AccountID, item data.ItemRef) (err error) {
	defer w.t.start(ctx, "MySignals", "Remove", &err)()
	return failed("my signals remove", w.n.Remove(ctx, acct, item))
}

func (w timedMySignals) List(ctx context.Context, acct write.AccountID) (r []write.MySignalEntry, err error) {
	defer w.t.start(ctx, "MySignals", "List", &err)()
	r, err = w.n.List(ctx, acct)
	return r, failed("my signals list", err)
}

func (w timedMySignals) DeleteAll(ctx context.Context, acct write.AccountID) (err error) {
	defer w.t.start(ctx, "MySignals", "DeleteAll", &err)()
	return failed("my signals delete all", w.n.DeleteAll(ctx, acct))
}

type timedRequestReasons struct {
	t timer
	n write.RequestReasons
}

func (w timedRequestReasons) Put(ctx context.Context, r write.RequestReason) (err error) {
	defer w.t.start(ctx, "RequestReasons", "Put", &err)()
	return failed("request reasons put", w.n.Put(ctx, r))
}

func (w timedRequestReasons) Delete(ctx context.Context, key write.SignalKey) (err error) {
	defer w.t.start(ctx, "RequestReasons", "Delete", &err)()
	return failed("request reasons delete", w.n.Delete(ctx, key))
}

func (w timedRequestReasons) ListForBill(
	ctx context.Context, bill data.BillRef, p data.Page,
) (r data.Paged[write.RequestReason], err error) {
	defer w.t.start(ctx, "RequestReasons", "ListForBill", &err)()
	r, err = w.n.ListForBill(ctx, bill, p)
	return r, failed("request reasons list for bill", err)
}

type timedPushSubscriptions struct {
	t timer
	n write.PushSubscriptions
}

func (w timedPushSubscriptions) Put(ctx context.Context, s write.PushSubscription) (err error) {
	defer w.t.start(ctx, "PushSubscriptions", "Put", &err)()
	return failed("push put", w.n.Put(ctx, s))
}

func (w timedPushSubscriptions) Delete(ctx context.Context, id string) (err error) {
	defer w.t.start(ctx, "PushSubscriptions", "Delete", &err)()
	return failed("push delete", w.n.Delete(ctx, id))
}

func (w timedPushSubscriptions) DeleteForAccount(
	ctx context.Context, acct write.AccountID,
) (n int, err error) {
	defer w.t.start(ctx, "PushSubscriptions", "DeleteForAccount", &err)()
	n, err = w.n.DeleteForAccount(ctx, acct)
	return n, failed("push delete for account", err)
}

func (w timedPushSubscriptions) ListForAccount(
	ctx context.Context, acct write.AccountID,
) (r []write.PushSubscription, err error) {
	defer w.t.start(ctx, "PushSubscriptions", "ListForAccount", &err)()
	r, err = w.n.ListForAccount(ctx, acct)
	return r, failed("push list for account", err)
}

func (w timedPushSubscriptions) MarkOK(ctx context.Context, id string, day time.Time) (err error) {
	defer w.t.start(ctx, "PushSubscriptions", "MarkOK", &err)()
	return failed("push mark ok", w.n.MarkOK(ctx, id, day))
}

func (w timedPushSubscriptions) ListAccounts(
	ctx context.Context, p data.Page,
) (r data.Paged[write.AccountID], err error) {
	defer w.t.start(ctx, "PushSubscriptions", "ListAccounts", &err)()
	r, err = w.n.ListAccounts(ctx, p)
	return r, failed("push list accounts", err)
}

type timedNotifyStates struct {
	t timer
	n write.NotifyStates
}

func (w timedNotifyStates) Get(ctx context.Context, acct write.AccountID) (s write.NotifyState, err error) {
	defer w.t.start(ctx, "NotifyStates", "Get", &err)()
	s, err = w.n.Get(ctx, acct)
	return s, failed("notify state get", err)
}

func (w timedNotifyStates) Put(ctx context.Context, s write.NotifyState) (err error) {
	defer w.t.start(ctx, "NotifyStates", "Put", &err)()
	return failed("notify state put", w.n.Put(ctx, s))
}

func (w timedNotifyStates) Delete(ctx context.Context, acct write.AccountID) (err error) {
	defer w.t.start(ctx, "NotifyStates", "Delete", &err)()
	return failed("notify state delete", w.n.Delete(ctx, acct))
}

// timedKeys records the key operations by name only. Key material and
// messages go to the wrapped call and nowhere else.
type timedKeys struct {
	t timer
	n write.Keys
}

func (w timedKeys) HMAC(
	ctx context.Context, name write.KeyName, version int, msg []byte,
) (k data.Keyed, err error) {
	defer w.t.start(ctx, "Keys", "HMAC", &err)()
	k, err = w.n.HMAC(ctx, name, version, msg)
	return k, failed("keys hmac", err)
}

func (w timedKeys) Encrypt(ctx context.Context, name write.KeyName, plaintext []byte) (s write.Sealed, err error) {
	defer w.t.start(ctx, "Keys", "Encrypt", &err)()
	s, err = w.n.Encrypt(ctx, name, plaintext)
	return s, failed("keys encrypt", err)
}

func (w timedKeys) Decrypt(ctx context.Context, name write.KeyName, s write.Sealed) (out []byte, err error) {
	defer w.t.start(ctx, "Keys", "Decrypt", &err)()
	out, err = w.n.Decrypt(ctx, name, s)
	return out, failed("keys decrypt", err)
}
