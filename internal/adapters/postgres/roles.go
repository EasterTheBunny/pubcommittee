package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Roles is the PostgreSQL write.Roles. A zero End is stored as NULL end_at.
type Roles struct {
	db *DB
}

var _ write.Roles = (*Roles)(nil)

// NewRoles returns a Roles on db.
func NewRoles(db *DB) *Roles {
	return &Roles{db: db}
}

// selectRoleGrants is the column list every grant read uses, in scanRoleGrant order.
const selectRoleGrants = `SELECT id, account_id, role, scope, granted_by, start_at, end_at FROM roles`

// roleGrantEnd returns the end_at argument: NULL for a zero End, else End in UTC.
func roleGrantEnd(end time.Time) any {
	if end.IsZero() {
		return nil
	}
	return end.UTC()
}

// scanRoleGrant reads one row of selectRoleGrants into a RoleGrant.
func scanRoleGrant(row pgx.Row) (write.RoleGrant, error) {
	var g write.RoleGrant
	var acct, role string
	var end *time.Time
	if err := row.Scan(&g.ID, &acct, &role, &g.Scope, &g.GrantedBy, &g.Start, &end); err != nil {
		return write.RoleGrant{}, fmt.Errorf("scan role grant: %w", err)
	}
	g.AccountID = write.AccountID(acct)
	g.Role = write.Role(role)
	g.Start = g.Start.UTC()
	if end != nil {
		g.End = end.UTC()
	}
	return g, nil
}

// Grant stores a grant. data.ErrInvalid for an empty id, role, or scope or an
// End that is set and not after Start; data.ErrConflict if the id exists;
// data.ErrNotFound if the account does not exist.
func (s *Roles) Grant(ctx context.Context, g write.RoleGrant) error {
	if g.ID == "" || g.Role == "" || g.Scope == "" || (!g.End.IsZero() && !g.End.After(g.Start)) {
		return fmt.Errorf("grant role: %w", data.ErrInvalid)
	}
	_, err := s.db.pool.Exec(ctx,
		`INSERT INTO roles (id, account_id, role, scope, granted_by, start_at, end_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		g.ID, string(g.AccountID), string(g.Role), g.Scope, g.GrantedBy, g.Start.UTC(), roleGrantEnd(g.End))
	if err != nil {
		return fmt.Errorf("grant role %q: %w", g.ID, mapErr(err))
	}
	return nil
}

// Revoke ends a grant at end; data.ErrNotFound if none; data.ErrInvalid if end
// is not after the grant's Start. A grant that already ends at or before end
// keeps its earlier end. The read and write run in one transaction.
func (s *Roles) Revoke(ctx context.Context, id string, end time.Time) error {
	err := s.db.inTx(ctx, func(tx pgx.Tx) error {
		return revokeGrant(ctx, tx, id, end.UTC())
	})
	if err != nil {
		return fmt.Errorf("revoke role grant %q: %w", id, mapErr(err))
	}
	return nil
}

// revokeGrant locks the grant row, then sets its end_at to end unless it
// already ends at or before end. Called inside Revoke's transaction.
func revokeGrant(ctx context.Context, tx pgx.Tx, id string, end time.Time) error {
	var start time.Time
	var current *time.Time
	err := tx.QueryRow(ctx,
		`SELECT start_at, end_at FROM roles WHERE id = $1 FOR UPDATE`, id).Scan(&start, &current)
	if err != nil {
		return mapErr(err)
	}
	if !end.After(start) {
		return fmt.Errorf("end not after start: %w", data.ErrInvalid)
	}
	if current != nil && !current.After(end) {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE roles SET end_at = $2 WHERE id = $1`, id, end)
	return mapErr(err)
}

// ListForAccount returns every grant of an account, ended or not, by Start then id.
func (s *Roles) ListForAccount(ctx context.Context, acct write.AccountID) ([]write.RoleGrant, error) {
	rows, err := s.db.pool.Query(ctx,
		selectRoleGrants+` WHERE account_id = $1 ORDER BY start_at, id`, string(acct))
	if err != nil {
		return nil, fmt.Errorf("list role grants: %w", mapErr(err))
	}
	grants, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (write.RoleGrant, error) {
		return scanRoleGrant(r)
	})
	if err != nil {
		return nil, fmt.Errorf("list role grants: %w", mapErr(err))
	}
	return grants, nil
}

// ListActive pages through the grants of role in force at t, by id. The cursor
// names the last id of the previous page.
func (s *Roles) ListActive(
	ctx context.Context, role write.Role, t time.Time, p data.Page,
) (data.Paged[write.RoleGrant], error) {
	after, err := roleCursorID(p.Cursor)
	if err != nil {
		return data.Paged[write.RoleGrant]{}, fmt.Errorf("list active roles: %w", err)
	}
	limit := pageLimit(p)
	rows, err := s.db.pool.Query(ctx,
		selectRoleGrants+` WHERE role = $1 AND start_at <= $2 AND (end_at IS NULL OR end_at > $2)
		 AND id > $3 ORDER BY id LIMIT $4`,
		string(role), t.UTC(), after, limit+1)
	if err != nil {
		return data.Paged[write.RoleGrant]{}, fmt.Errorf("list active roles: %w", mapErr(err))
	}
	grants, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (write.RoleGrant, error) {
		return scanRoleGrant(r)
	})
	if err != nil {
		return data.Paged[write.RoleGrant]{}, fmt.Errorf("list active roles: %w", mapErr(err))
	}
	var page data.Paged[write.RoleGrant]
	if len(grants) > limit {
		page.Next = encodeCursor(grants[limit-1].ID)
		grants = grants[:limit]
	}
	page.Items = grants
	return page, nil
}

// roleCursorID returns the grant id a ListActive cursor names; the empty
// cursor names none, so every id sorts after it.
func roleCursorID(c string) (string, error) {
	parts, ok, err := decodeCursor(c)
	if err != nil || !ok {
		return "", err
	}
	return parts[0], nil
}
