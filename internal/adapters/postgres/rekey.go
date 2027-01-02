package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Rekeyer moves rows between key versions on PostgreSQL. It implements
// write.Rekeyer.
type Rekeyer struct {
	db   *DB
	keys write.Keys
}

var _ write.Rekeyer = (*Rekeyer)(nil)

// NewRekeyer returns a Rekeyer on db that seals with keys.
func NewRekeyer(db *DB, keys write.Keys) *Rekeyer { return &Rekeyer{db: db, keys: keys} }

// Each statement takes the old keys, the new keys at the same positions, and,
// for an update, the new version. A row already under the new key wins, so the
// row under the old key is dropped before the update.
const (
	dropMovedSignalsSQL = `DELETE FROM signals o USING unnest($1::text[], $2::text[]) AS m(f, t)
WHERE o.signal_key = m.f AND EXISTS (SELECT 1 FROM signals n WHERE n.signal_key = m.t)`
	moveSignalsSQL = `UPDATE signals o SET signal_key = m.t, signal_key_ver = $3
FROM unnest($1::text[], $2::text[]) AS m(f, t) WHERE o.signal_key = m.f`
	dropMovedReasonsSQL = `DELETE FROM request_reasons o USING unnest($1::text[], $2::text[]) AS m(f, t)
WHERE o.signal_key = m.f AND EXISTS (SELECT 1 FROM request_reasons n WHERE n.signal_key = m.t)`
	moveReasonsSQL = `UPDATE request_reasons o SET signal_key = m.t, signal_key_ver = $3
FROM unnest($1::text[], $2::text[]) AS m(f, t) WHERE o.signal_key = m.f`
	mergeReviewersSQL = `UPDATE reviewers n SET first_day = LEAST(n.first_day, o.first_day)
FROM unnest($1::text[], $2::text[]) AS m(f, t) JOIN reviewers o ON o.reviewer_key = m.f WHERE n.reviewer_key = m.t`
	dropMovedReviewersSQL = `DELETE FROM reviewers o USING unnest($1::text[], $2::text[]) AS m(f, t)
WHERE o.reviewer_key = m.f AND EXISTS (SELECT 1 FROM reviewers n WHERE n.reviewer_key = m.t)`
	moveReviewersSQL = `UPDATE reviewers o SET reviewer_key = m.t, reviewer_key_ver = $3
FROM unnest($1::text[], $2::text[]) AS m(f, t) WHERE o.reviewer_key = m.f`
)

// moveGroup is the moves from one version, as the arrays the statements take.
type moveGroup struct {
	from, to []string
	version  int
}

// groupMoves checks the moves and groups them by the version they leave, the
// newest first, so of two older rows of one person the newer one is kept. Each
// group is ordered by new key: with every row of a run changed in one
// transaction, neither its order nor its transaction id says whose rows belong
// together.
func groupMoves(moves []write.KeyMove) ([]moveGroup, error) {
	sorted := slices.Clone(moves)
	for _, m := range sorted {
		if err := m.Validate(); err != nil {
			return nil, mapErr(err)
		}
	}
	slices.SortFunc(sorted, func(a, b write.KeyMove) int {
		return cmp.Or(
			cmp.Compare(b.From.Version, a.From.Version),
			cmp.Compare(a.To.Version, b.To.Version),
			cmp.Compare(a.To.Hex, b.To.Hex),
		)
	})
	var out []moveGroup
	for i, m := range sorted {
		if i == 0 || m.From.Version != sorted[i-1].From.Version || m.To.Version != sorted[i-1].To.Version {
			out = append(out, moveGroup{version: m.To.Version})
		}
		g := &out[len(out)-1]
		g.from, g.to = append(g.from, m.From.Hex), append(g.to, m.To.Hex)
	}
	return out, nil
}

// move drops the rows whose new key is taken, then gives the rest their new key.
func (g moveGroup) move(ctx context.Context, tx pgx.Tx, dropSQL, moveSQL string) (int, error) {
	if _, err := tx.Exec(ctx, dropSQL, g.from, g.to); err != nil {
		return 0, mapErr(err)
	}
	tag, err := tx.Exec(ctx, moveSQL, g.from, g.to, g.version)
	if err != nil {
		return 0, mapErr(err)
	}
	return int(tag.RowsAffected()), nil
}

// inGroups runs fn for each group of moves in one transaction and adds up what it moved.
func (r *Rekeyer) inGroups(
	ctx context.Context, moves []write.KeyMove, fn func(tx pgx.Tx, g moveGroup) (int, error),
) (int, error) {
	groups, err := groupMoves(moves)
	if err != nil || len(groups) == 0 {
		return 0, err
	}
	moved := 0
	err = r.db.inTx(ctx, func(tx pgx.Tx) error {
		for _, g := range groups {
			n, err := fn(tx, g)
			if err != nil {
				return err
			}
			moved += n
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return moved, nil
}

// MoveSignals moves signals and the request reasons under the same keys in one
// transaction, and returns how many signals moved.
func (r *Rekeyer) MoveSignals(ctx context.Context, moves []write.KeyMove) (int, error) {
	n, err := r.inGroups(ctx, moves, func(tx pgx.Tx, g moveGroup) (int, error) {
		n, err := g.move(ctx, tx, dropMovedSignalsSQL, moveSignalsSQL)
		if err != nil {
			return 0, err
		}
		_, err = g.move(ctx, tx, dropMovedReasonsSQL, moveReasonsSQL)
		return n, err
	})
	if err != nil {
		return 0, fmt.Errorf("move signals: %w", err)
	}
	return n, nil
}

// MoveReviewers moves reviewers in one transaction and returns how many moved.
func (r *Rekeyer) MoveReviewers(ctx context.Context, moves []write.KeyMove) (int, error) {
	n, err := r.inGroups(ctx, moves, func(tx pgx.Tx, g moveGroup) (int, error) {
		if _, err := tx.Exec(ctx, mergeReviewersSQL, g.from, g.to); err != nil {
			return 0, mapErr(err)
		}
		return g.move(ctx, tx, dropMovedReviewersSQL, moveReviewersSQL)
	})
	if err != nil {
		return 0, fmt.Errorf("move reviewers: %w", err)
	}
	return n, nil
}

// moveIdentitySQL moves a link unless one is already stored under the new key.
const moveIdentitySQL = `UPDATE identities SET subject_hmac = $3, subject_key_ver = $4
WHERE provider = $1 AND subject_hmac = $2
AND NOT EXISTS (SELECT 1 FROM identities WHERE provider = $1 AND subject_hmac = $3)`

// MoveIdentity moves the identity link. It takes the lock Resolve takes on the
// new key, so a sign-in at the same time does not create a second account.
func (r *Rekeyer) MoveIdentity(ctx context.Context, p write.Provider, m write.KeyMove) error {
	if err := m.Validate(); err != nil {
		return fmt.Errorf("move identity: %w", mapErr(err))
	}
	err := r.db.inTx(ctx, func(tx pgx.Tx) error {
		if err := acctLockIdentity(ctx, tx, p, m.To); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, moveIdentitySQL, string(p), m.From.Hex, m.To.Hex, m.To.Version); err != nil {
			return mapErr(err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("move identity: %w", err)
	}
	return nil
}

// scanText reads a row of one text column.
func scanText(s scanner) (string, error) {
	var v string
	if err := s.Scan(&v); err != nil {
		return "", fmt.Errorf("scan: %w", err)
	}
	return v, nil
}

// ResealMySignals encrypts again every own list not sealed with version. Each
// list is its own transaction, under the lock every change of the list takes.
func (r *Rekeyer) ResealMySignals(ctx context.Context, version int) (int, error) {
	ids, err := queryAll(ctx, r.db.pool, scanText,
		`SELECT account_id FROM my_signals WHERE key_ver <> $1 ORDER BY account_id`, version)
	if err != nil {
		return 0, fmt.Errorf("reseal my signals: %w", mapErr(err))
	}
	done := 0
	for _, id := range ids {
		ok, err := r.resealList(ctx, write.AccountID(id), version)
		if err != nil {
			return done, fmt.Errorf("reseal my signals: %w", err)
		}
		if ok {
			done++
		}
	}
	return done, nil
}

// resealList seals one list again; false when it is gone or was sealed again meanwhile.
func (r *Rekeyer) resealList(ctx context.Context, acct write.AccountID, version int) (bool, error) {
	var stale bool
	err := r.db.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockKey(ctx, tx, "my_signals/"+string(acct)); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM my_signals WHERE account_id = $1 AND key_ver <> $2)`,
			string(acct), version).Scan(&stale)
		if err != nil {
			return mapErr(err)
		}
		if !stale {
			return nil
		}
		entries, err := loadList(ctx, tx, r.keys, acct)
		if err != nil {
			return err
		}
		return storeList(ctx, tx, r.keys, acct, entries)
	})
	return stale, err
}

// sealedPush is the encrypted part of one push subscription row.
type sealedPush struct {
	id             string
	endpoint, keys write.Sealed
}

func scanSealedPush(s scanner) (sealedPush, error) {
	var p sealedPush
	if err := s.Scan(&p.id, &p.endpoint.Data, &p.endpoint.Version, &p.keys.Data, &p.keys.Version); err != nil {
		return sealedPush{}, fmt.Errorf("scan push subscription: %w", err)
	}
	return p, nil
}

// resealPushSQL replaces the ciphertexts of a row that has not changed since it was read.
const resealPushSQL = `UPDATE push_subscriptions SET endpoint_encrypted = $3, endpoint_key_ver = $4,
    keys_encrypted = $5, keys_key_ver = $6
WHERE id = $1 AND endpoint_encrypted = $2`

// ResealPush encrypts again every push subscription not sealed with version. A
// subscription replaced at the same time is already sealed with the new one.
func (r *Rekeyer) ResealPush(ctx context.Context, version int) (int, error) {
	rows, err := queryAll(ctx, r.db.pool, scanSealedPush,
		`SELECT id, endpoint_encrypted, endpoint_key_ver, keys_encrypted, keys_key_ver FROM push_subscriptions
WHERE endpoint_key_ver <> $1 OR keys_key_ver <> $1 ORDER BY id`, version)
	if err != nil {
		return 0, fmt.Errorf("reseal push subscriptions: %w", mapErr(err))
	}
	done := 0
	for _, p := range rows {
		endpoint, err := r.reseal(ctx, p.endpoint)
		if err != nil {
			return done, err
		}
		keys, err := r.reseal(ctx, p.keys)
		if err != nil {
			return done, err
		}
		tag, err := r.db.pool.Exec(ctx, resealPushSQL,
			p.id, p.endpoint.Data, endpoint.Data, endpoint.Version, keys.Data, keys.Version)
		if err != nil {
			return done, fmt.Errorf("reseal push subscriptions: %w", mapErr(err))
		}
		done += int(tag.RowsAffected())
	}
	return done, nil
}

// reseal opens one push ciphertext and seals it again.
func (r *Rekeyer) reseal(ctx context.Context, s write.Sealed) (write.Sealed, error) {
	plain, err := r.keys.Decrypt(ctx, write.KeyPush, s)
	if err != nil {
		return write.Sealed{}, fmt.Errorf("reseal push subscriptions: open: %w", mapErr(err))
	}
	out, err := r.keys.Encrypt(ctx, write.KeyPush, plain)
	if err != nil {
		return write.Sealed{}, fmt.Errorf("reseal push subscriptions: seal: %w", mapErr(err))
	}
	return out, nil
}

// staleItemsSQL is listItemsSQL for active signals that are not at a version.
const staleItemsSQL = `SELECT item_kind, item_id FROM signals
WHERE signal_key_ver <> $4 AND NOT withdrawn
AND (NOT $1 OR (item_kind || '/' || item_id) COLLATE "C" > $2 COLLATE "C")
GROUP BY item_kind, item_id
ORDER BY (item_kind || '/' || item_id) COLLATE "C" LIMIT $3`

// StaleItems pages through the distinct items with an active signal not at version.
func (r *Rekeyer) StaleItems(ctx context.Context, version int, p data.Page) (data.Paged[data.ItemRef], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[data.ItemRef]{}, fmt.Errorf("list stale items: %w", mapErr(err))
	}
	limit := pageLimit(p)
	items, err := queryAll(ctx, r.db.pool, func(s scanner) (data.ItemRef, error) {
		var kind, id string
		if err := s.Scan(&kind, &id); err != nil {
			return data.ItemRef{}, fmt.Errorf("scan item: %w", err)
		}
		return itemRef(kind, id), nil
	}, staleItemsSQL, hasCursor, after, limit+1, version)
	if err != nil {
		return data.Paged[data.ItemRef]{}, fmt.Errorf("list stale items: %w", mapErr(err))
	}
	return keysetPage(items, limit, data.ItemRef.String), nil
}

// staleBillsSQL is listReviewerBillsSQL for reviewers that are not at a version.
const staleBillsSQL = `SELECT bill_id FROM reviewers
WHERE reviewer_key_ver <> $4 AND (NOT $1 OR bill_id COLLATE "C" > $2 COLLATE "C")
GROUP BY bill_id
ORDER BY bill_id COLLATE "C" LIMIT $3`

// StaleBills pages through the distinct bill ids with a reviewer not at version.
func (r *Rekeyer) StaleBills(ctx context.Context, version int, p data.Page) (data.Paged[string], error) {
	after, hasCursor, err := afterCursor(p.Cursor)
	if err != nil {
		return data.Paged[string]{}, fmt.Errorf("list stale bills: %w", mapErr(err))
	}
	limit := pageLimit(p)
	bills, err := queryAll(ctx, r.db.pool, scanText, staleBillsSQL, hasCursor, after, limit+1, version)
	if err != nil {
		return data.Paged[string]{}, fmt.Errorf("list stale bills: %w", mapErr(err))
	}
	return keysetPage(bills, limit, func(bill string) string { return bill }), nil
}

// leftSQL counts the rows not at the versions given, in the order of write.KeysLeft.
const leftSQL = `SELECT
    (SELECT count(*) FROM signals WHERE signal_key_ver <> $1 AND NOT withdrawn),
    (SELECT count(*) FROM signals WHERE signal_key_ver <> $1 AND withdrawn),
    (SELECT count(*) FROM request_reasons WHERE signal_key_ver <> $1),
    (SELECT count(*) FROM reviewers WHERE reviewer_key_ver <> $1),
    (SELECT count(*) FROM my_signals WHERE key_ver <> $2),
    (SELECT count(*) FROM push_subscriptions WHERE endpoint_key_ver <> $3 OR keys_key_ver <> $3),
    (SELECT count(*) FROM identities WHERE subject_key_ver <> $1)`

// Left counts the rows not at the given versions.
func (r *Rekeyer) Left(ctx context.Context, v write.StoredVersions) (write.KeysLeft, error) {
	var l write.KeysLeft
	err := r.db.pool.QueryRow(ctx, leftSQL, v.HMAC, v.MySignals, v.Push).Scan(
		&l.Signals, &l.WithdrawnSignals, &l.RequestReasons, &l.Reviewers, &l.MySignals, &l.PushSubscriptions, &l.Identities)
	if err != nil {
		return write.KeysLeft{}, fmt.Errorf("count rows left: %w", mapErr(err))
	}
	return l, nil
}
