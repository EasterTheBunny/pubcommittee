package conformance

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Values shared by the accounts suite.
const (
	accountsYear                        = 2026
	accountsDay                         = 2
	accountsKeyVer                      = 1
	accountsTier    write.Tier          = 1
	accountsMissing write.AccountID     = "missing"
	accountsHexA                        = "aa"
	accountsHexB                        = "bb"
	accountsHexC                        = "cc"
	accountsBogus   write.AccountStatus = "bogus"
)

// AccountsFactory returns Accounts and Identities backed by one store; each
// subtest calls it once, so no state leaks between subtests.
type AccountsFactory = func(t *testing.T) (write.Accounts, write.Identities)

// accountsCase is one named check of the accounts suite.
type accountsCase struct {
	name string
	run  func(t *testing.T, factory AccountsFactory)
}

// Accounts runs the Accounts and Identities suite. factory must return both
// ports backed by one store, so Resolve and Delete are visible through both.
// The suite does not check concurrent calls; adapters test those themselves.
func Accounts(t *testing.T, factory func(t *testing.T) (write.Accounts, write.Identities)) {
	t.Helper()
	cases := slices.Concat(
		accountsCRUDCases(),
		accountsDeleteCases(),
		accountsResolveCases(),
		accountsLinkCases(),
		accountsListCases(),
	)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, factory)
		})
	}
}

func accountsCRUDCases() []accountsCase {
	return []accountsCase{
		{"create then get round trips", accountsCreateGet},
		{"create twice is conflict", accountsCreateDup},
		{"get missing is not found", accountsGetMissing},
		{"create invalid account is invalid", accountsCreateInvalid},
		{"update changes the given fields", accountsUpdateFields},
		{"update invalid leaves the account unchanged", accountsUpdateInvalid},
		{"update missing is not found", accountsUpdateMissing},
	}
}

func accountsDeleteCases() []accountsCase {
	return []accountsCase{
		{"delete then get is not found", accountsDeleteGet},
		{"delete removes identity links", accountsDeleteLinks},
		{"delete missing is not found", accountsDeleteMissing},
	}
}

func accountsResolveCases() []accountsCase {
	return []accountsCase{
		{"resolve creates, then returns the same account", accountsResolveTwice},
		{"resolve with invalid fresh account is invalid", accountsResolveInvalid},
	}
}

func accountsLinkCases() []accountsCase {
	return []accountsCase{
		{"link second provider to account", accountsLinkSecond},
		{"link identity of another account is conflict", accountsLinkOther},
		{"link same account is a no-op", accountsLinkSame},
		{"link to missing account is not found", accountsLinkMissing},
		{"list for account is sorted by provider then subject", accountsListSorted},
	}
}

func accountsListCases() []accountsCase {
	return []accountsCase{
		{"list pages all ids once in ascending order", accountsListPages},
		{"list of an empty store is an empty page", accountsListEmpty},
	}
}

// accountsNoErr fails the test when err is not nil.
func accountsNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// accountsWantErr fails the test unless err matches want with errors.Is.
func accountsWantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

// accountsSameAccount fails the test unless got and want are equal.
func accountsSameAccount(t *testing.T, got, want write.Account) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("account = %+v, want %+v", got, want)
	}
}

// accountsSample returns a valid active account with the given id.
func accountsSample(id write.AccountID) write.Account {
	return write.Account{
		ID:          id,
		CreatedOn:   time.Date(accountsYear, time.January, accountsDay, 0, 0, 0, 0, time.UTC),
		Tier:        0,
		DisplayName: "Name " + string(id),
		USAtSignup:  true,
		Status:      write.AccountActive,
	}
}

// accountsSubject returns a fake provider subject key with the given hex.
func accountsSubject(hex string) data.Keyed {
	return data.Keyed{Version: accountsKeyVer, Hex: hex}
}

// accountsCreate stores a and fails the test on error.
func accountsCreate(t *testing.T, accts write.Accounts, a write.Account) {
	t.Helper()
	accountsNoErr(t, accts.Create(context.Background(), a))
}

// accountsResolve calls Resolve and fails the test on error.
func accountsResolve(
	t *testing.T, ids write.Identities, p write.Provider, subject data.Keyed, fresh write.Account,
) (write.Account, bool) {
	t.Helper()
	got, created, err := ids.Resolve(context.Background(), p, subject, fresh)
	accountsNoErr(t, err)
	return got, created
}

func accountsCreateGet(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, _ := factory(t)
	want := accountsSample("a1")
	accountsCreate(t, accts, want)
	got, err := accts.Get(ctx, want.ID)
	accountsNoErr(t, err)
	accountsSameAccount(t, got, want)
}

func accountsCreateDup(t *testing.T, factory AccountsFactory) {
	t.Helper()
	accts, _ := factory(t)
	a := accountsSample("a1")
	accountsCreate(t, accts, a)
	accountsWantErr(t, accts.Create(context.Background(), a), data.ErrConflict)
}

func accountsGetMissing(t *testing.T, factory AccountsFactory) {
	t.Helper()
	accts, _ := factory(t)
	_, err := accts.Get(context.Background(), accountsMissing)
	accountsWantErr(t, err, data.ErrNotFound)
}

func accountsCreateInvalid(t *testing.T, factory AccountsFactory) {
	t.Helper()
	accts, _ := factory(t)
	noName := accountsSample("a1")
	noName.DisplayName = ""
	badStatus := accountsSample("a2")
	badStatus.Status = accountsBogus
	for _, a := range []write.Account{noName, badStatus} {
		accountsWantErr(t, accts.Create(context.Background(), a), data.ErrInvalid)
	}
}

func accountsUpdateFields(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, _ := factory(t)
	a := accountsSample("a1")
	accountsCreate(t, accts, a)
	name := "Renamed"
	tier := accountsTier
	status := write.AccountSuspended
	got, err := accts.Update(ctx, a.ID, write.AccountUpdate{DisplayName: &name, Tier: &tier, Status: &status})
	accountsNoErr(t, err)
	want := a
	want.DisplayName, want.Tier, want.Status = name, tier, status
	accountsSameAccount(t, got, want)
	stored, err := accts.Get(ctx, a.ID)
	accountsNoErr(t, err)
	accountsSameAccount(t, stored, want)
}

func accountsUpdateInvalid(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, _ := factory(t)
	a := accountsSample("a1")
	accountsCreate(t, accts, a)
	empty := ""
	bogus := accountsBogus
	for _, u := range []write.AccountUpdate{{DisplayName: &empty}, {Status: &bogus}} {
		_, err := accts.Update(ctx, a.ID, u)
		accountsWantErr(t, err, data.ErrInvalid)
	}
	got, err := accts.Get(ctx, a.ID)
	accountsNoErr(t, err)
	accountsSameAccount(t, got, a)
}

func accountsUpdateMissing(t *testing.T, factory AccountsFactory) {
	t.Helper()
	accts, _ := factory(t)
	name := "Nobody"
	_, err := accts.Update(context.Background(), accountsMissing, write.AccountUpdate{DisplayName: &name})
	accountsWantErr(t, err, data.ErrNotFound)
}

func accountsDeleteGet(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, _ := factory(t)
	a := accountsSample("a1")
	accountsCreate(t, accts, a)
	accountsNoErr(t, accts.Delete(ctx, a.ID))
	_, err := accts.Get(ctx, a.ID)
	accountsWantErr(t, err, data.ErrNotFound)
}

func accountsDeleteLinks(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, ids := factory(t)
	subject := accountsSubject(accountsHexA)
	first, created := accountsResolve(t, ids, write.ProviderGoogle, subject, accountsSample("a1"))
	if !created {
		t.Fatal("first resolve did not create")
	}
	accountsNoErr(t, accts.Delete(ctx, first.ID))
	links, err := ids.ListForAccount(ctx, first.ID)
	accountsNoErr(t, err)
	if len(links) != 0 {
		t.Fatalf("links after delete = %v, want none", links)
	}
	fresh := accountsSample("a2")
	got, created := accountsResolve(t, ids, write.ProviderGoogle, subject, fresh)
	if !created {
		t.Fatal("resolve after delete did not create")
	}
	accountsSameAccount(t, got, fresh)
}

func accountsDeleteMissing(t *testing.T, factory AccountsFactory) {
	t.Helper()
	accts, _ := factory(t)
	accountsWantErr(t, accts.Delete(context.Background(), accountsMissing), data.ErrNotFound)
}

func accountsResolveTwice(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, ids := factory(t)
	subject := accountsSubject(accountsHexA)
	first, created := accountsResolve(t, ids, write.ProviderGoogle, subject, accountsSample("a1"))
	if !created {
		t.Fatal("first resolve did not create")
	}
	again, created := accountsResolve(t, ids, write.ProviderGoogle, subject, accountsSample("a2"))
	if created {
		t.Fatal("second resolve reported created")
	}
	accountsSameAccount(t, again, first)
	_, err := accts.Get(ctx, "a2")
	accountsWantErr(t, err, data.ErrNotFound)
}

func accountsResolveInvalid(t *testing.T, factory AccountsFactory) {
	t.Helper()
	_, ids := factory(t)
	invalid := write.Account{ID: "a1"}
	_, _, err := ids.Resolve(context.Background(), write.ProviderGoogle, accountsSubject(accountsHexA), invalid)
	accountsWantErr(t, err, data.ErrInvalid)
}

func accountsLinkSecond(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	_, ids := factory(t)
	a := accountsSample("a1")
	subjectG := accountsSubject(accountsHexA)
	subjectF := accountsSubject(accountsHexB)
	_, _ = accountsResolve(t, ids, write.ProviderGoogle, subjectG, a)
	link := write.Identity{Provider: write.ProviderFacebook, SubjectKey: subjectF, AccountID: a.ID}
	accountsNoErr(t, ids.Link(ctx, link))
	got, created := accountsResolve(t, ids, write.ProviderFacebook, subjectF, accountsSample("a2"))
	if created {
		t.Fatal("linked facebook identity reported created")
	}
	accountsSameAccount(t, got, a)
}

func accountsLinkOther(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	_, ids := factory(t)
	subjectA := accountsSubject(accountsHexA)
	_, _ = accountsResolve(t, ids, write.ProviderGoogle, subjectA, accountsSample("a1"))
	other := accountsSample("a2")
	_, _ = accountsResolve(t, ids, write.ProviderGoogle, accountsSubject(accountsHexB), other)
	err := ids.Link(ctx, write.Identity{Provider: write.ProviderGoogle, SubjectKey: subjectA, AccountID: other.ID})
	accountsWantErr(t, err, data.ErrConflict)
}

func accountsLinkSame(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	_, ids := factory(t)
	a := accountsSample("a1")
	subject := accountsSubject(accountsHexA)
	_, _ = accountsResolve(t, ids, write.ProviderGoogle, subject, a)
	accountsNoErr(t, ids.Link(ctx, write.Identity{Provider: write.ProviderGoogle, SubjectKey: subject, AccountID: a.ID}))
	links, err := ids.ListForAccount(ctx, a.ID)
	accountsNoErr(t, err)
	if len(links) != 1 {
		t.Fatalf("links = %v, want one", links)
	}
}

func accountsLinkMissing(t *testing.T, factory AccountsFactory) {
	t.Helper()
	_, ids := factory(t)
	link := write.Identity{
		Provider:   write.ProviderGoogle,
		SubjectKey: accountsSubject(accountsHexA),
		AccountID:  accountsMissing,
	}
	accountsWantErr(t, ids.Link(context.Background(), link), data.ErrNotFound)
}

// accountsListSize is the page size the List case asks for.
const accountsListSize = 2

func accountsListPages(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	accts, _ := factory(t)
	for _, id := range []write.AccountID{"a3", "a1", "a5", "a2", "a4"} {
		accountsCreate(t, accts, accountsSample(id))
	}
	want := []write.AccountID{"a1", "a2", "a3", "a4", "a5"}
	var got []write.AccountID
	cursor := ""
	for pages := 0; ; pages++ {
		if pages > len(want) {
			t.Fatalf("list did not end after %d pages", pages)
		}
		page, err := accts.List(ctx, data.Page{Cursor: cursor, Limit: accountsListSize})
		accountsNoErr(t, err)
		if len(page.Items) > accountsListSize {
			t.Fatalf("page has %d items, want at most %d", len(page.Items), accountsListSize)
		}
		got = append(got, page.Items...)
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List ids = %v, want %v", got, want)
	}
}

func accountsListEmpty(t *testing.T, factory AccountsFactory) {
	t.Helper()
	accts, _ := factory(t)
	page, err := accts.List(context.Background(), data.Page{})
	accountsNoErr(t, err)
	if len(page.Items) != 0 || page.Next != "" {
		t.Fatalf("empty store page = %+v, want no items and no next", page)
	}
}

func accountsListSorted(t *testing.T, factory AccountsFactory) {
	t.Helper()
	ctx := context.Background()
	_, ids := factory(t)
	a := accountsSample("a1")
	subjectA := accountsSubject(accountsHexA)
	subjectB := accountsSubject(accountsHexB)
	_, _ = accountsResolve(t, ids, write.ProviderGoogle, subjectB, a)
	facebookA := write.Identity{Provider: write.ProviderFacebook, SubjectKey: subjectA, AccountID: a.ID}
	accountsNoErr(t, ids.Link(ctx, facebookA))
	accountsNoErr(t, ids.Link(ctx, write.Identity{Provider: write.ProviderGoogle, SubjectKey: subjectA, AccountID: a.ID}))
	_, _ = accountsResolve(t, ids, write.ProviderGoogle, accountsSubject(accountsHexC), accountsSample("a2"))
	got, err := ids.ListForAccount(ctx, a.ID)
	accountsNoErr(t, err)
	want := []write.Identity{
		{Provider: write.ProviderFacebook, SubjectKey: subjectA, AccountID: a.ID},
		{Provider: write.ProviderGoogle, SubjectKey: subjectA, AccountID: a.ID},
		{Provider: write.ProviderGoogle, SubjectKey: subjectB, AccountID: a.ID},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListForAccount = %+v, want %+v", got, want)
	}
}
