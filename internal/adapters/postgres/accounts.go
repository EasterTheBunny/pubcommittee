package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// acctColumns is the column list of an account row, in scan order.
const acctColumns = `id, created_on, tier, display_name, us_at_signup, status`

// acctSelect reads one account by id; acctSelectForUpdate also locks its row.
const (
	acctSelect          = `SELECT ` + acctColumns + ` FROM accounts WHERE id = $1`
	acctSelectForUpdate = acctSelect + ` FOR UPDATE`
)

// Accounts is the Postgres store of accounts and identity links. One type
// implements both write.Accounts and write.Identities, so Resolve can create
// an account and its link in one transaction.
type Accounts struct {
	db *DB
}

var (
	_ write.Accounts   = (*Accounts)(nil)
	_ write.Identities = (*Accounts)(nil)
)

// NewAccounts returns the Postgres store of accounts and identities on db.
func NewAccounts(db *DB) *Accounts { return &Accounts{db: db} }

// acctScan reads one account row from row; the error is the raw driver error.
func acctScan(row pgx.Row) (write.Account, error) {
	var a write.Account
	var id, status string
	var tier int
	var createdOn time.Time
	err := row.Scan(&id, &createdOn, &tier, &a.DisplayName, &a.USAtSignup, &status)
	if err != nil {
		return write.Account{}, fmt.Errorf("scan account: %w", err)
	}
	a.ID = write.AccountID(id)
	a.CreatedOn = day(createdOn)
	a.Tier = write.Tier(tier)
	a.Status = write.AccountStatus(status)
	return a, nil
}

// acctRead returns the account of id, reading it with sql through q.
func acctRead(ctx context.Context, q querier, sql string, id write.AccountID) (write.Account, error) {
	return acctScan(q.QueryRow(ctx, sql, string(id)))
}

// acctInsert stores a row for a, which the caller validated.
func acctInsert(ctx context.Context, q querier, a write.Account) error {
	_, err := q.Exec(ctx,
		`INSERT INTO accounts (id, created_on, tier, display_name, us_at_signup, status)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		string(a.ID), day(a.CreatedOn), int(a.Tier), a.DisplayName, a.USAtSignup, string(a.Status))
	if err != nil {
		return fmt.Errorf("insert account: %w", err)
	}
	return nil
}

// acctApply sets the non-nil fields of u on a.
func acctApply(a *write.Account, u write.AccountUpdate) {
	if u.DisplayName != nil {
		a.DisplayName = *u.DisplayName
	}
	if u.Tier != nil {
		a.Tier = *u.Tier
	}
	if u.Status != nil {
		a.Status = *u.Status
	}
}

// acctUpdate writes the mutable columns of a.
func acctUpdate(ctx context.Context, tx pgx.Tx, a write.Account) error {
	_, err := tx.Exec(ctx,
		`UPDATE accounts SET display_name = $2, tier = $3, status = $4 WHERE id = $1`,
		string(a.ID), a.DisplayName, int(a.Tier), string(a.Status))
	if err != nil {
		return fmt.Errorf("update account row: %w", err)
	}
	return nil
}

// Create stores a new account. ErrInvalid for an invalid account; ErrConflict
// if the id exists.
func (s *Accounts) Create(ctx context.Context, a write.Account) error {
	if err := a.Validate(); err != nil {
		return fmt.Errorf("create account: %w", mapErr(err))
	}
	if err := acctInsert(ctx, s.db.pool, a); err != nil {
		return fmt.Errorf("create account: %w", mapErr(err))
	}
	return nil
}

// Get returns an account; ErrNotFound if none.
func (s *Accounts) Get(ctx context.Context, id write.AccountID) (write.Account, error) {
	a, err := acctRead(ctx, s.db.pool, acctSelect, id)
	if err != nil {
		return write.Account{}, fmt.Errorf("get account: %w", mapErr(err))
	}
	return a, nil
}

// Update changes an account and returns it. ErrNotFound if none; ErrInvalid
// for an empty display name or unknown status, and then the account is unchanged.
func (s *Accounts) Update(ctx context.Context, id write.AccountID, u write.AccountUpdate) (write.Account, error) {
	var out write.Account
	err := s.db.inTx(ctx, func(tx pgx.Tx) error {
		a, err := acctRead(ctx, tx, acctSelectForUpdate, id)
		if err != nil {
			return err
		}
		acctApply(&a, u)
		if err := a.Validate(); err != nil {
			return fmt.Errorf("validate account: %w", err)
		}
		out = a
		return acctUpdate(ctx, tx, a)
	})
	if err != nil {
		return write.Account{}, fmt.Errorf("update account: %w", mapErr(err))
	}
	return out, nil
}

// Delete removes an account and its identity links; ErrNotFound if none.
func (s *Accounts) Delete(ctx context.Context, id write.AccountID) error {
	tag, err := s.db.pool.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, string(id))
	if err != nil {
		return fmt.Errorf("delete account: %w", mapErr(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("delete account: %w", data.ErrNotFound)
	}
	return nil
}

// acctLockIdentity takes the transaction lock of one provider identity.
func acctLockIdentity(ctx context.Context, tx pgx.Tx, p write.Provider, subject data.Keyed) error {
	return lockKey(ctx, tx, "identity/"+string(p)+"/"+subject.Hex)
}

// acctIdentityAccount returns the account linked to the identity. The error is
// pgx.ErrNoRows when the identity is not linked.
func acctIdentityAccount(
	ctx context.Context, q querier, p write.Provider, subject data.Keyed,
) (write.AccountID, error) {
	var id string
	err := q.QueryRow(ctx,
		`SELECT account_id FROM identities WHERE provider = $1 AND subject_hmac = $2`,
		string(p), subject.Hex).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("identity account: %w", err)
	}
	return write.AccountID(id), nil
}

// acctInsertIdentity links the identity to the account.
func acctInsertIdentity(
	ctx context.Context, q querier, p write.Provider, subject data.Keyed, acct write.AccountID,
) error {
	hex, ver := keyedParts(subject)
	_, err := q.Exec(ctx,
		`INSERT INTO identities (provider, subject_hmac, subject_key_ver, account_id) VALUES ($1, $2, $3, $4)`,
		string(p), hex, ver, string(acct))
	if err != nil {
		return fmt.Errorf("insert identity: %w", err)
	}
	return nil
}

// Resolve returns the account of the identity or, when there is none, creates
// fresh with the link in one transaction and reports created. ErrInvalid if
// fresh is invalid and there is no existing identity; ErrConflict if fresh.ID
// already exists.
func (s *Accounts) Resolve(
	ctx context.Context, provider write.Provider, subject data.Keyed, fresh write.Account,
) (write.Account, bool, error) {
	var out write.Account
	var created bool
	err := s.db.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		out, created, err = acctResolveTx(ctx, tx, provider, subject, fresh)
		return err
	})
	if err != nil {
		return write.Account{}, false, fmt.Errorf("resolve identity: %w", mapErr(err))
	}
	return out, created, nil
}

// acctResolveTx is Resolve inside its transaction. The identity lock comes first,
// so concurrent resolvers of one identity run one at a time.
func acctResolveTx(
	ctx context.Context, tx pgx.Tx, p write.Provider, subject data.Keyed, fresh write.Account,
) (write.Account, bool, error) {
	if err := acctLockIdentity(ctx, tx, p, subject); err != nil {
		return write.Account{}, false, err
	}
	linked, err := acctIdentityAccount(ctx, tx, p, subject)
	if err == nil {
		a, readErr := acctRead(ctx, tx, acctSelect, linked)
		return a, false, readErr
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return write.Account{}, false, err
	}
	if err := fresh.Validate(); err != nil {
		return write.Account{}, false, fmt.Errorf("validate fresh account: %w", err)
	}
	if err := acctInsert(ctx, tx, fresh); err != nil {
		return write.Account{}, false, err
	}
	if err := acctInsertIdentity(ctx, tx, p, subject, fresh.ID); err != nil {
		return write.Account{}, false, err
	}
	return fresh, true, nil
}

// Link links an identity to an existing account. Linking an identity already
// linked to the same account is a no-op; to another account it is ErrConflict.
// ErrNotFound if the account does not exist.
func (s *Accounts) Link(ctx context.Context, id write.Identity) error {
	err := s.db.inTx(ctx, func(tx pgx.Tx) error {
		return acctLinkTx(ctx, tx, id)
	})
	if err != nil {
		return fmt.Errorf("link identity: %w", mapErr(err))
	}
	return nil
}

// acctLinkTx is Link inside its transaction, under the identity lock.
func acctLinkTx(ctx context.Context, tx pgx.Tx, id write.Identity) error {
	if err := acctLockIdentity(ctx, tx, id.Provider, id.SubjectKey); err != nil {
		return err
	}
	if _, err := acctRead(ctx, tx, acctSelect, id.AccountID); err != nil {
		return err
	}
	have, err := acctIdentityAccount(ctx, tx, id.Provider, id.SubjectKey)
	switch {
	case err == nil && have == id.AccountID:
		return nil
	case err == nil:
		return fmt.Errorf("identity linked to another account: %w", data.ErrConflict)
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return acctInsertIdentity(ctx, tx, id.Provider, id.SubjectKey, id.AccountID)
}

// ListForAccount returns the account's identities ordered by provider, then by
// subject hmac.
func (s *Accounts) ListForAccount(ctx context.Context, acct write.AccountID) ([]write.Identity, error) {
	rows, err := s.db.pool.Query(ctx,
		`SELECT provider, subject_hmac, subject_key_ver, account_id FROM identities
		 WHERE account_id = $1 ORDER BY provider, subject_hmac`, string(acct))
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", mapErr(err))
	}
	defer rows.Close()
	var out []write.Identity
	for rows.Next() {
		ident, scanErr := acctScanIdentity(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("list identities: %w", mapErr(scanErr))
		}
		out = append(out, ident)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list identities: %w", mapErr(err))
	}
	return out, nil
}

// acctListSQL pages account ids after the cursor; the limit is one more than
// the page size, so a row beyond the page shows another page exists.
const acctListSQL = `SELECT id FROM accounts WHERE id > $1 ORDER BY id LIMIT $2`

// accountsDefaultLimit is the List page size when Page.Limit is zero, and
// accountsMaxLimit caps it.
const (
	accountsDefaultLimit = 100
	accountsMaxLimit     = 100
)

// accountsPageLimit returns the page size List uses for a requested limit.
func accountsPageLimit(limit int) int {
	if limit <= 0 {
		return accountsDefaultLimit
	}
	return min(limit, accountsMaxLimit)
}

// acctScanID reads one account id from r.
func acctScanID(r scanner) (write.AccountID, error) {
	var id string
	if err := r.Scan(&id); err != nil {
		return "", fmt.Errorf("scan account id: %w", err)
	}
	return write.AccountID(id), nil
}

// List returns one page of account ids in ascending order. The cursor is the
// last id of the previous page; the page holds the ids greater than it, and
// Next is empty on the last page. No other account data is returned.
func (s *Accounts) List(ctx context.Context, p data.Page) (data.Paged[write.AccountID], error) {
	limit := accountsPageLimit(p.Limit)
	ids, err := queryAll(ctx, s.db.pool, acctScanID, acctListSQL, p.Cursor, limit+1)
	if err != nil {
		return data.Paged[write.AccountID]{}, fmt.Errorf("list accounts: %w", err)
	}
	var out data.Paged[write.AccountID]
	if len(ids) > limit {
		out.Items = ids[:limit]
		out.Next = string(ids[limit-1])
		return out, nil
	}
	out.Items = ids
	return out, nil
}

// acctScanIdentity reads one identity row from rows.
func acctScanIdentity(rows pgx.Rows) (write.Identity, error) {
	var p, hex, acct string
	var ver int
	if err := rows.Scan(&p, &hex, &ver, &acct); err != nil {
		return write.Identity{}, fmt.Errorf("scan identity: %w", err)
	}
	return write.Identity{
		Provider:   write.Provider(p),
		SubjectKey: keyedOf(hex, ver),
		AccountID:  write.AccountID(acct),
	}, nil
}
