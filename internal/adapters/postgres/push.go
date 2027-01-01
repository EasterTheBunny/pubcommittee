package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Compile-time checks that the Postgres adapters implement their ports.
var (
	_ write.PushSubscriptions = (*PushSubscriptions)(nil)
	_ write.NotifyStates      = (*NotifyStates)(nil)
)

// pushKeys is the part of a subscription sealed as keys_encrypted.
type pushKeys struct {
	P256DH string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// PushSubscriptions is the Postgres write.PushSubscriptions. The endpoint and
// the keys are sealed with write.KeyPush; the id, account, and days are clear.
type PushSubscriptions struct {
	db   *DB
	keys write.Keys
}

// NewPushSubscriptions returns a store on db that seals with keys.
func NewPushSubscriptions(db *DB, keys write.Keys) *PushSubscriptions {
	return &PushSubscriptions{db: db, keys: keys}
}

// validatePush reports ErrInvalid for an empty id, account, or endpoint.
func validatePush(s write.PushSubscription) error {
	switch {
	case s.ID == "":
		return fmt.Errorf("push subscription: empty id: %w", data.ErrInvalid)
	case s.AccountID == "":
		return fmt.Errorf("push subscription: empty account id: %w", data.ErrInvalid)
	case s.Endpoint == "":
		return fmt.Errorf("push subscription: empty endpoint: %w", data.ErrInvalid)
	}
	return nil
}

// Put stores or replaces a subscription by id; ErrInvalid for an empty id,
// account, or endpoint.
func (p *PushSubscriptions) Put(ctx context.Context, s write.PushSubscription) error {
	if err := validatePush(s); err != nil {
		return fmt.Errorf("put push subscription: %w", mapErr(err))
	}
	endpoint, err := p.keys.Encrypt(ctx, write.KeyPush, []byte(s.Endpoint))
	if err != nil {
		return fmt.Errorf("put push subscription: seal endpoint: %w", mapErr(err))
	}
	plain, err := json.Marshal(pushKeys{P256DH: s.P256DH, Auth: s.Auth})
	if err != nil {
		return fmt.Errorf("put push subscription: marshal keys: %w", err)
	}
	keysSealed, err := p.keys.Encrypt(ctx, write.KeyPush, plain)
	if err != nil {
		return fmt.Errorf("put push subscription: seal keys: %w", mapErr(err))
	}
	_, err = p.db.pool.Exec(ctx, `INSERT INTO push_subscriptions
(id, account_id, endpoint_encrypted, endpoint_key_ver, keys_encrypted, keys_key_ver, created_day, last_ok_day)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (id) DO UPDATE SET account_id = EXCLUDED.account_id,
endpoint_encrypted = EXCLUDED.endpoint_encrypted, endpoint_key_ver = EXCLUDED.endpoint_key_ver,
keys_encrypted = EXCLUDED.keys_encrypted, keys_key_ver = EXCLUDED.keys_key_ver,
created_day = EXCLUDED.created_day, last_ok_day = EXCLUDED.last_ok_day`,
		s.ID, string(s.AccountID), endpoint.Data, endpoint.Version,
		keysSealed.Data, keysSealed.Version, day(s.CreatedDay), day(s.LastOKDay))
	if err != nil {
		return fmt.Errorf("put push subscription: %w", mapErr(err))
	}
	return nil
}

// Delete removes one subscription; ErrNotFound if none.
func (p *PushSubscriptions) Delete(ctx context.Context, id string) error {
	tag, err := p.db.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete push subscription: %w", mapErr(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("delete push subscription %q: %w", id, data.ErrNotFound)
	}
	return nil
}

// DeleteForAccount removes every subscription of an account and returns how many.
func (p *PushSubscriptions) DeleteForAccount(ctx context.Context, acct write.AccountID) (int, error) {
	tag, err := p.db.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE account_id = $1`, string(acct))
	if err != nil {
		return 0, fmt.Errorf("delete push subscriptions of account: %w", mapErr(err))
	}
	return int(tag.RowsAffected()), nil
}

// openPushKeys decrypts the endpoint and the keys of one row into a subscription.
func (p *PushSubscriptions) openPushKeys(
	ctx context.Context, id string, acct write.AccountID,
	endpoint, keysBlob []byte, endpointVer, keysVer int,
) (write.PushSubscription, error) {
	ep, err := p.keys.Decrypt(ctx, write.KeyPush, write.Sealed{Version: endpointVer, Data: endpoint})
	if err != nil {
		return write.PushSubscription{}, fmt.Errorf("push subscription %q: open endpoint: %w", id, mapErr(err))
	}
	kp, err := p.keys.Decrypt(ctx, write.KeyPush, write.Sealed{Version: keysVer, Data: keysBlob})
	if err != nil {
		return write.PushSubscription{}, fmt.Errorf("push subscription %q: open keys: %w", id, mapErr(err))
	}
	var pk pushKeys
	if uerr := json.Unmarshal(kp, &pk); uerr != nil {
		return write.PushSubscription{}, fmt.Errorf("push subscription %q: decode keys: %w", id, data.ErrInvalid)
	}
	return write.PushSubscription{
		ID:        id,
		AccountID: acct,
		Endpoint:  string(ep),
		P256DH:    pk.P256DH,
		Auth:      pk.Auth,
	}, nil
}

// ListForAccount returns the account's subscriptions, decrypted, by id.
func (p *PushSubscriptions) ListForAccount(
	ctx context.Context, acct write.AccountID,
) ([]write.PushSubscription, error) {
	rows, err := p.db.pool.Query(ctx, `SELECT id, endpoint_encrypted, endpoint_key_ver,
keys_encrypted, keys_key_ver, created_day, last_ok_day
FROM push_subscriptions WHERE account_id = $1 ORDER BY id`, string(acct))
	if err != nil {
		return nil, fmt.Errorf("list push subscriptions: %w", mapErr(err))
	}
	defer rows.Close()
	out := []write.PushSubscription{}
	for rows.Next() {
		var (
			id                 string
			endpoint, keysBlob []byte
			epVer, keyVer      int
			createdDay, lastOK time.Time
		)
		if err := rows.Scan(&id, &endpoint, &epVer, &keysBlob, &keyVer, &createdDay, &lastOK); err != nil {
			return nil, fmt.Errorf("list push subscriptions: scan: %w", mapErr(err))
		}
		s, err := p.openPushKeys(ctx, id, acct, endpoint, keysBlob, epVer, keyVer)
		if err != nil {
			return nil, fmt.Errorf("list push subscriptions: %w", err)
		}
		s.CreatedDay, s.LastOKDay = createdDay, lastOK
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list push subscriptions: %w", mapErr(err))
	}
	return out, nil
}

// MarkOK records the day a push last succeeded; ErrNotFound if none.
func (p *PushSubscriptions) MarkOK(ctx context.Context, id string, at time.Time) error {
	tag, err := p.db.pool.Exec(ctx, `UPDATE push_subscriptions SET last_ok_day = $2 WHERE id = $1`, id, day(at))
	if err != nil {
		return fmt.Errorf("mark push subscription ok: %w", mapErr(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("mark push subscription %q ok: %w", id, data.ErrNotFound)
	}
	return nil
}

// ListAccounts pages through accounts that have at least one subscription,
// ordered by id, for job-notify. The cursor is the last account of a page.
func (p *PushSubscriptions) ListAccounts(ctx context.Context, pg data.Page) (data.Paged[write.AccountID], error) {
	parts, _, err := decodeCursor(pg.Cursor)
	if err != nil {
		return data.Paged[write.AccountID]{}, fmt.Errorf("list push accounts: %w", mapErr(err))
	}
	after := ""
	if parts != nil {
		after = parts[0]
	}
	limit := pageLimit(pg)
	rows, err := p.db.pool.Query(ctx,
		`SELECT DISTINCT account_id FROM push_subscriptions WHERE account_id > $1 ORDER BY account_id LIMIT $2`,
		after, limit+1)
	if err != nil {
		return data.Paged[write.AccountID]{}, fmt.Errorf("list push accounts: %w", mapErr(err))
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return data.Paged[write.AccountID]{}, fmt.Errorf("list push accounts: %w", mapErr(err))
	}
	out := data.Paged[write.AccountID]{}
	if len(ids) > limit {
		ids = ids[:limit]
		out.Next = encodeCursor(ids[limit-1])
	}
	for _, id := range ids {
		out.Items = append(out.Items, write.AccountID(id))
	}
	return out, nil
}

// NotifyStates is the Postgres write.NotifyStates.
type NotifyStates struct {
	db *DB
}

// NewNotifyStates returns a notify state store on db.
func NewNotifyStates(db *DB) *NotifyStates {
	return &NotifyStates{db: db}
}

// Get returns the state; an account with none has empty cursors and no error.
func (n *NotifyStates) Get(ctx context.Context, acct write.AccountID) (write.NotifyState, error) {
	s := write.NotifyState{AccountID: acct}
	err := n.db.pool.QueryRow(ctx,
		`SELECT last_event_cursor, last_read_cursor FROM notify_state WHERE account_id = $1`, string(acct),
	).Scan(&s.LastEventCursor, &s.LastReadCursor)
	if errors.Is(err, pgx.ErrNoRows) {
		return write.NotifyState{AccountID: acct}, nil
	}
	if err != nil {
		return write.NotifyState{}, fmt.Errorf("get notify state: %w", mapErr(err))
	}
	return s, nil
}

// Put replaces the state; ErrInvalid for an empty account id.
func (n *NotifyStates) Put(ctx context.Context, s write.NotifyState) error {
	if s.AccountID == "" {
		return fmt.Errorf("put notify state: empty account id: %w", data.ErrInvalid)
	}
	_, err := n.db.pool.Exec(ctx, `INSERT INTO notify_state (account_id, last_event_cursor, last_read_cursor)
VALUES ($1, $2, $3)
ON CONFLICT (account_id) DO UPDATE SET last_event_cursor = EXCLUDED.last_event_cursor,
last_read_cursor = EXCLUDED.last_read_cursor`,
		string(s.AccountID), s.LastEventCursor, s.LastReadCursor)
	if err != nil {
		return fmt.Errorf("put notify state: %w", mapErr(err))
	}
	return nil
}

// Delete removes the state; a no-op if none.
func (n *NotifyStates) Delete(ctx context.Context, acct write.AccountID) error {
	if _, err := n.db.pool.Exec(ctx, `DELETE FROM notify_state WHERE account_id = $1`, string(acct)); err != nil {
		return fmt.Errorf("delete notify state: %w", mapErr(err))
	}
	return nil
}
