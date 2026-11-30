package write

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// AccountID is the internal id of an account. It never appears in a public
// document, a signal row, or a log.
type AccountID string

// Tier is the verification tier of an account (design/08). M2 uses tier 0
// and 1; later tiers are M5.
type Tier int

// AccountStatus is the state of an account.
type AccountStatus string

// Account statuses. Suspension is in M2 (M2-00).
const (
	AccountActive    AccountStatus = "active"
	AccountSuspended AccountStatus = "suspended"
)

// Account is a person. It holds no name, email, or provider subject.
type Account struct {
	ID          AccountID     `json:"id"`
	CreatedOn   time.Time     `json:"created_on"` // day, UTC midnight
	Tier        Tier          `json:"tier"`
	DisplayName string        `json:"display_name"`
	USAtSignup  bool          `json:"us_at_signup"`
	Status      AccountStatus `json:"status"`
}

// Validate reports ErrInvalid for an empty id, display name, or unknown status.
func (a Account) Validate() error {
	if a.ID == "" || a.DisplayName == "" || a.Tier < 0 {
		return fmt.Errorf("account %q: %w", a.ID, data.ErrInvalid)
	}
	if a.Status != AccountActive && a.Status != AccountSuspended {
		return fmt.Errorf("account %q status %q: %w", a.ID, a.Status, data.ErrInvalid)
	}
	return nil
}

// AccountUpdate changes the fields that are non-nil.
type AccountUpdate struct {
	DisplayName *string
	Tier        *Tier
	Status      *AccountStatus
}

// Accounts stores accounts.
type Accounts interface {
	// Create stores a new account; ErrConflict if the id exists.
	Create(ctx context.Context, a Account) error
	// Get returns an account; ErrNotFound if none.
	Get(ctx context.Context, id AccountID) (Account, error)
	// Update changes an account and returns it; ErrNotFound if none,
	// ErrInvalid for an empty display name or unknown status.
	Update(ctx context.Context, id AccountID, u AccountUpdate) (Account, error)
	// Delete removes an account and its identity links; ErrNotFound if none.
	Delete(ctx context.Context, id AccountID) error
	// List pages through account ids, ordered by id. It serves moderation,
	// which finds the writer of an item by recomputing the item's author
	// key for each account; it returns no other account data.
	List(ctx context.Context, p data.Page) (data.Paged[AccountID], error)
}

// Provider is a sign-in provider.
type Provider string

// Providers at launch (design/08).
const (
	ProviderGoogle   Provider = "google"
	ProviderFacebook Provider = "facebook"
)

// Identity links one provider identity to an account. The raw provider
// subject is never stored: SubjectKey is HMAC(k_identity, provider ‖ subject).
type Identity struct {
	Provider   Provider   `json:"provider"`
	SubjectKey data.Keyed `json:"subject_key"`
	AccountID  AccountID  `json:"account_id"`
}

// Identities maps provider identities to accounts.
type Identities interface {
	// Resolve returns the account of the identity or, when there is none, creates fresh with the
	// link in one atomic step and reports created. ErrInvalid if fresh is
	// invalid.
	Resolve(
		ctx context.Context, provider Provider, subject data.Keyed, fresh Account,
	) (acct Account, created bool, err error)
	// Link links another identity to an existing account; linking an
	// identity already linked to the same account is a no-op, to another
	// account ErrConflict; ErrNotFound if the account does not exist.
	Link(ctx context.Context, id Identity) error
	// ListForAccount returns the account's identities.
	ListForAccount(ctx context.Context, acct AccountID) ([]Identity, error)
}

// Session is a signed-in session. The id is the opaque random value in the
// cookie (architecture § Sessions).
type Session struct {
	ID        string    `json:"id"`
	AccountID AccountID `json:"account_id"`
	CSRFToken string    `json:"csrf_token"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SessionHash returns the hex SHA-256 of a session id: the value a SQL
// adapter stores in place of the id, so a copy of the table holds no usable
// cookie value.
func SessionHash(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:])
}

// Sessions stores sessions in SQL (M2-00). Time is passed in so expiry is testable.
type Sessions interface {
	// Create stores a session; ErrConflict if the id exists, ErrInvalid for
	// an empty id or account or an expiry not after creation.
	Create(ctx context.Context, s Session) error
	// Get returns the session if it has not expired at now; ErrNotFound if
	// none or expired.
	Get(ctx context.Context, id string, now time.Time) (Session, error)
	// Delete removes a session; deleting a missing one is a no-op.
	Delete(ctx context.Context, id string) error
	// DeleteByHash removes the session whose id has the given SessionHash;
	// deleting a missing one is a no-op. A sign-in record names the session it
	// revokes this way, so no raw session id is stored outside the session.
	DeleteByHash(ctx context.Context, hash string) error
	// DeleteForAccount removes every session of an account (sign out
	// everywhere, suspension) and returns how many.
	DeleteForAccount(ctx context.Context, acct AccountID) (int, error)
	// DeleteExpired removes sessions expired at now and returns how many.
	DeleteExpired(ctx context.Context, now time.Time) (int, error)
}

// Role is a kind of role grant (design/05).
type Role string

// Roles.
const (
	RoleSteward   Role = "steward"
	RoleModerator Role = "moderator"
	RoleOffice    Role = "office"
)

// RoleGrant gives an account a role for a scope over a period.
type RoleGrant struct {
	ID        string    `json:"id"`
	AccountID AccountID `json:"account_id"`
	Role      Role      `json:"role"`
	Scope     string    `json:"scope"`      // jurisdiction; for an office, the office
	GrantedBy string    `json:"granted_by"` // public role id of the granting authority
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"` // zero while open
}

// ActiveAt reports whether the grant is in force at t: Start <= t, and End is
// zero or after t.
func (g RoleGrant) ActiveAt(t time.Time) bool {
	return !t.Before(g.Start) && (g.End.IsZero() || t.Before(g.End))
}

// Roles stores role grants.
type Roles interface {
	// Grant stores a grant; ErrConflict if the id exists, ErrNotFound if
	// the account does not exist, ErrInvalid for an empty id, role, or
	// scope or an End not after Start.
	Grant(ctx context.Context, g RoleGrant) error
	// Revoke ends a grant at end; ErrNotFound if none. Revoking an ended
	// grant keeps the earlier end.
	Revoke(ctx context.Context, id string, end time.Time) error
	// ListForAccount returns every grant of an account, ended or not, by Start.
	ListForAccount(ctx context.Context, acct AccountID) ([]RoleGrant, error)
	// ListActive pages through grants of a role in force at t, by id.
	ListActive(ctx context.Context, role Role, t time.Time, p data.Page) (data.Paged[RoleGrant], error)
}
