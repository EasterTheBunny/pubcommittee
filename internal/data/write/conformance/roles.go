package conformance

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed ids, scope, day offsets, and page sizes for the Roles suite.
const (
	rolesAcctA       = write.AccountID("acct-a")
	rolesAcctB       = write.AccountID("acct-b")
	rolesMissingAcct = write.AccountID("acct-missing")
	rolesScope       = "scope-a"
	rolesGrantedBy   = "role-granter"
	rolesIDFirst     = "g-first"
	rolesIDMissing   = "g-missing"
	rolesDayLength   = 24 * time.Hour
	rolesTick        = time.Second
	rolesDayOne      = 1
	rolesDayTwo      = 2
	rolesDayThree    = 3
	rolesDayFive     = 5
	rolesDayTen      = 10
	rolesDayTwenty   = 20
	rolesDayThirty   = 30
	rolesPageSize    = 2
	rolesPagedCount  = 5
	rolesMaxPages    = 10
)

// rolesFactory returns a fresh, empty Roles and the Accounts it checks account
// ids against.
type rolesFactory = func(t *testing.T) (write.Roles, write.Accounts)

// rolesCase is one named check of the Roles suite.
type rolesCase struct {
	name string
	run  func(t *testing.T, factory rolesFactory)
}

// Roles runs the Roles suite. factory returns a fresh Roles and the Accounts
// it checks against; each case calls it once.
func Roles(t *testing.T, factory func(t *testing.T) (write.Roles, write.Accounts)) {
	t.Helper()
	cases := slices.Concat(rolesGrantCases(), rolesRevokeCases(), rolesListCases())
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, factory)
		})
	}
}

func rolesGrantCases() []rolesCase {
	return []rolesCase{
		{"grant then list for account", rolesGrantList},
		{"duplicate id is conflict", rolesDuplicate},
		{"unknown account is not found", rolesUnknownAccount},
		{"invalid grants are invalid", rolesInvalid},
	}
}

func rolesRevokeCases() []rolesCase {
	return []rolesCase{
		{"revoke sets end and ends the grant", rolesRevoke},
		{"revoke missing is not found", rolesRevokeMissing},
		{"revoking twice keeps the earlier end", rolesRevokeTwice},
	}
}

func rolesListCases() []rolesCase {
	return []rolesCase{
		{"list active filters by role and time", rolesListActive},
		{"list active is sorted and paged", rolesListActivePaged},
		{"list for account includes ended grants by start", rolesListForAccountEnded},
	}
}

// rolesBase is the fixed start of the suite's timeline.
func rolesBase() time.Time {
	return time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
}

// rolesAt returns the instant days after rolesBase.
func rolesAt(days int) time.Time {
	return rolesBase().Add(time.Duration(days) * rolesDayLength)
}

// rolesAccount returns a valid active account with the given id.
func rolesAccount(id write.AccountID) write.Account {
	return write.Account{
		ID:          id,
		CreatedOn:   rolesBase(),
		Tier:        0,
		DisplayName: "Account " + string(id),
		Status:      write.AccountActive,
	}
}

// rolesGrant returns an open grant of role to acct, starting at start.
func rolesGrant(id string, acct write.AccountID, role write.Role, start time.Time) write.RoleGrant {
	return write.RoleGrant{
		ID:        id,
		AccountID: acct,
		Role:      role,
		Scope:     rolesScope,
		GrantedBy: rolesGrantedBy,
		Start:     start,
	}
}

// rolesEnded returns g with its End set to end.
func rolesEnded(g write.RoleGrant, end time.Time) write.RoleGrant {
	g.End = end
	return g
}

// rolesSetup returns a fresh Roles with accounts A and B created.
func rolesSetup(t *testing.T, factory rolesFactory) write.Roles {
	t.Helper()
	roles, accts := factory(t)
	for _, id := range []write.AccountID{rolesAcctA, rolesAcctB} {
		if err := accts.Create(context.Background(), rolesAccount(id)); err != nil {
			t.Fatalf("create account %q: %v", id, err)
		}
	}
	return roles
}

// rolesMustGrant stores g and fails the test on error.
func rolesMustGrant(t *testing.T, roles write.Roles, g write.RoleGrant) {
	t.Helper()
	if err := roles.Grant(context.Background(), g); err != nil {
		t.Fatalf("grant %q: %v", g.ID, err)
	}
}

// rolesListAcct returns every grant of acct and fails the test on error.
func rolesListAcct(t *testing.T, roles write.Roles, acct write.AccountID) []write.RoleGrant {
	t.Helper()
	got, err := roles.ListForAccount(context.Background(), acct)
	if err != nil {
		t.Fatalf("list for account %q: %v", acct, err)
	}
	return got
}

// rolesCheckEnd fails the test unless the only grant of acct ends at want.
func rolesCheckEnd(t *testing.T, roles write.Roles, acct write.AccountID, want time.Time) {
	t.Helper()
	got := rolesListAcct(t, roles, acct)
	if len(got) != 1 || !got[0].End.Equal(want) {
		t.Fatalf("grants = %+v, want one ending %v", got, want)
	}
}

// rolesSame reports whether two grants are equal, comparing times by instant.
func rolesSame(a, b write.RoleGrant) bool {
	return a.ID == b.ID && a.AccountID == b.AccountID && a.Role == b.Role && a.Scope == b.Scope &&
		a.GrantedBy == b.GrantedBy && a.Start.Equal(b.Start) && a.End.Equal(b.End)
}

// rolesIDs returns the ids of grants in order.
func rolesIDs(grants []write.RoleGrant) []string {
	ids := make([]string, 0, len(grants))
	for _, g := range grants {
		ids = append(ids, g.ID)
	}
	return ids
}

// rolesPagedID returns the id of the i-th grant of the paging check.
func rolesPagedID(i int) string {
	return "p-" + strconv.Itoa(i)
}

// rolesWalk pages through the active grants of role at at, following Next
// with Limit rolesPageSize, and returns their ids in order.
func rolesWalk(t *testing.T, roles write.Roles, role write.Role, at time.Time) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for range rolesMaxPages {
		page, err := roles.ListActive(context.Background(), role, at, data.Page{Cursor: cursor, Limit: rolesPageSize})
		if err != nil {
			t.Fatalf("list active: %v", err)
		}
		if len(page.Items) > rolesPageSize {
			t.Fatalf("page has %d items, want at most %d", len(page.Items), rolesPageSize)
		}
		ids = append(ids, rolesIDs(page.Items)...)
		if page.Next == "" {
			return ids
		}
		cursor = page.Next
	}
	t.Fatalf("pages did not end within %d pages", rolesMaxPages)
	return nil
}

func rolesGrantList(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	want := rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, rolesAt(rolesDayOne))
	rolesMustGrant(t, roles, want)
	got := rolesListAcct(t, roles, rolesAcctA)
	if len(got) != 1 || !rolesSame(got[0], want) {
		t.Fatalf("list for account = %+v, want [%+v]", got, want)
	}
}

func rolesDuplicate(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	rolesMustGrant(t, roles, rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, rolesAt(rolesDayOne)))
	dup := rolesGrant(rolesIDFirst, rolesAcctB, write.RoleModerator, rolesAt(rolesDayTwo))
	if err := roles.Grant(context.Background(), dup); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("duplicate id: %v", err)
	}
}

func rolesUnknownAccount(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	g := rolesGrant(rolesIDFirst, rolesMissingAcct, write.RoleSteward, rolesAt(rolesDayOne))
	if err := roles.Grant(context.Background(), g); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}

func rolesInvalid(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	start := rolesAt(rolesDayOne)
	noScope := rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, start)
	noScope.Scope = ""
	endEqual := rolesEnded(rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, start), start)
	endBefore := rolesEnded(rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, start), start.Add(-rolesDayLength))
	for name, g := range map[string]write.RoleGrant{
		"id is missing":    rolesGrant("", rolesAcctA, write.RoleSteward, start),
		"empty role":       rolesGrant(rolesIDFirst, rolesAcctA, "", start),
		"empty scope":      noScope,
		"end equals start": endEqual,
		"end before start": endBefore,
	} {
		if err := roles.Grant(context.Background(), g); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func rolesRevoke(t *testing.T, factory rolesFactory) {
	t.Helper()
	ctx := context.Background()
	roles := rolesSetup(t, factory)
	start := rolesAt(rolesDayOne)
	rolesMustGrant(t, roles, rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, start))
	if err := roles.Revoke(ctx, rolesIDFirst, start); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("revoke at start: %v", err)
	}
	end := rolesAt(rolesDayThree)
	if err := roles.Revoke(ctx, rolesIDFirst, end); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	rolesCheckEnd(t, roles, rolesAcctA, end)
	got := rolesListAcct(t, roles, rolesAcctA)
	if got[0].ActiveAt(end) || !got[0].ActiveAt(end.Add(-rolesTick)) {
		t.Fatalf("active around end: %+v", got[0])
	}
}

func rolesRevokeMissing(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	if err := roles.Revoke(context.Background(), rolesIDMissing, rolesAt(rolesDayOne)); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("revoke missing: %v", err)
	}
}

func rolesRevokeTwice(t *testing.T, factory rolesFactory) {
	t.Helper()
	ctx := context.Background()
	roles := rolesSetup(t, factory)
	rolesMustGrant(t, roles, rolesGrant(rolesIDFirst, rolesAcctA, write.RoleSteward, rolesAt(rolesDayOne)))
	first := rolesAt(rolesDayFive)
	if err := roles.Revoke(ctx, rolesIDFirst, first); err != nil {
		t.Fatalf("first revoke: %v", err)
	}
	if err := roles.Revoke(ctx, rolesIDFirst, rolesAt(rolesDayTen)); err != nil {
		t.Fatalf("second revoke: %v", err)
	}
	rolesCheckEnd(t, roles, rolesAcctA, first)
	earlier := rolesAt(rolesDayTwo)
	if err := roles.Revoke(ctx, rolesIDFirst, earlier); err != nil {
		t.Fatalf("earlier revoke: %v", err)
	}
	rolesCheckEnd(t, roles, rolesAcctA, earlier)
}

// rolesTimeline returns grants at known times for the filter check: one before
// Start, two in force, one after End, and one of another role.
func rolesTimeline() []write.RoleGrant {
	return []write.RoleGrant{
		rolesGrant("future", rolesAcctA, write.RoleSteward, rolesAt(rolesDayTwenty)),
		rolesGrant("live-a", rolesAcctA, write.RoleSteward, rolesAt(rolesDayFive)),
		rolesEnded(rolesGrant("live-b", rolesAcctB, write.RoleSteward, rolesAt(rolesDayOne)), rolesAt(rolesDayThirty)),
		rolesEnded(rolesGrant("ended", rolesAcctA, write.RoleSteward, rolesAt(rolesDayOne)), rolesAt(rolesDayFive)),
		rolesGrant("other", rolesAcctA, write.RoleModerator, rolesAt(rolesDayOne)),
	}
}

func rolesListActive(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	for _, g := range rolesTimeline() {
		rolesMustGrant(t, roles, g)
	}
	page, err := roles.ListActive(context.Background(), write.RoleSteward, rolesAt(rolesDayTen), data.Page{})
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	want := []string{"live-a", "live-b"}
	if !slices.Equal(rolesIDs(page.Items), want) || page.Next != "" {
		t.Fatalf("list active = %v next %q, want %v", rolesIDs(page.Items), page.Next, want)
	}
}

func rolesListActivePaged(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	want := make([]string, 0, rolesPagedCount)
	for i := range rolesPagedCount {
		rolesMustGrant(t, roles, rolesGrant(rolesPagedID(i), rolesAcctA, write.RoleSteward, rolesAt(rolesDayOne)))
		want = append(want, rolesPagedID(i))
	}
	got := rolesWalk(t, roles, write.RoleSteward, rolesAt(rolesDayTen))
	if !slices.Equal(got, want) {
		t.Fatalf("paged ids = %v, want %v", got, want)
	}
}

func rolesListForAccountEnded(t *testing.T, factory rolesFactory) {
	t.Helper()
	roles := rolesSetup(t, factory)
	rolesMustGrant(t, roles, rolesGrant("z-late", rolesAcctA, write.RoleSteward, rolesAt(rolesDayThree)))
	rolesMustGrant(t, roles, rolesGrant("m-mid", rolesAcctA, write.RoleModerator, rolesAt(rolesDayTwo)))
	rolesMustGrant(t, roles, rolesEnded(rolesGrant("a-early", rolesAcctA, write.RoleSteward, rolesAt(rolesDayOne)),
		rolesAt(rolesDayTwo)))
	rolesMustGrant(t, roles, rolesGrant("other", rolesAcctB, write.RoleSteward, rolesAt(rolesDayOne)))
	got := rolesListAcct(t, roles, rolesAcctA)
	want := []string{"a-early", "m-mid", "z-late"}
	if !slices.Equal(rolesIDs(got), want) {
		t.Fatalf("list for account ids = %v, want %v", rolesIDs(got), want)
	}
	if !got[0].End.Equal(rolesAt(rolesDayTwo)) {
		t.Fatalf("ended grant end = %v, want %v", got[0].End, rolesAt(rolesDayTwo))
	}
}
