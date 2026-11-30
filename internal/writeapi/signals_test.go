package writeapi_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	billPath    = "us-119-hr-4127"
	eligibleBil = "us-119-hr-77"
)

func totals(t *testing.T, e *env, item data.ItemRef) write.Totals {
	t.Helper()
	tot, err := e.ports.Signals.Aggregate(t.Context(), item, e.clock().AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	return tot
}

func accountOf(t *testing.T, e *env, c *client) write.AccountID {
	t.Helper()
	sess, err := e.ports.Sessions.Get(t.Context(), c.b.cookies["__session"], e.clock())
	if err != nil {
		t.Fatal(err)
	}
	return sess.AccountID
}

// addEligibleBill puts an untracked catalog bill that takes markup requests.
func addEligibleBill(t *testing.T, store *memory.Store) data.BillRef {
	t.Helper()
	ref := data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 77}
	err := store.PutCatalogEntry(t.Context(), data.CatalogEntry{
		Bill: ref, Title: "Example Eligible Act", MarkupStatus: data.MarkupEligible,
		Reasons: []string{}, Meta: data.Meta{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func newSuggestion(t *testing.T, c *client) string {
	t.Helper()
	sg := c.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("4", "4")+`,"title":"Clearer","replacement":"The Secretary shall publish hours","reason":"plain words"}`,
		http.StatusCreated)
	return str(sg, "id")
}

// TestSupportOncePerPersonAndWithdraw: a second support by the same person is
// the same single signal, a withdrawal leaves it out of the next count, the
// answers carry no count, and the support lets the author's revision rule see it.
func TestSupportOncePerPersonAndWithdraw(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	author := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)
	sid := newSuggestion(t, author)
	item := data.ItemRef{Kind: data.ItemSupport, ID: sid}
	path := "/v1/signals/support/" + sid

	r1 := other.do(http.MethodPut, path, `{"value":"support"}`, http.StatusOK)
	r2 := other.do(http.MethodPut, path, `{"value":"support"}`, http.StatusOK)
	if str(r1, "value") != "support" || len(r1) != 2 || len(r2) != 2 {
		t.Fatalf("receipts = %v, %v; want only item and value", r1, r2)
	}
	if got := totals(t, e, item).Support; got != 1 {
		t.Fatalf("support after two identical PUTs = %d, want 1", got)
	}
	other.do(http.MethodPut, path, `{"value":"oppose"}`, http.StatusBadRequest)
	other.do(http.MethodDelete, path, "", http.StatusNoContent)
	other.do(http.MethodDelete, path, "", http.StatusNoContent)
	if got := totals(t, e, item).Support; got != 0 {
		t.Fatalf("support after withdrawal = %d, want 0", got)
	}
	other.do(http.MethodPut, path, `{"value":"support"}`, http.StatusOK)
	if got := totals(t, e, item).Support; got != 1 {
		t.Fatalf("support after support again = %d, want 1", got)
	}
	other.do(http.MethodPut, "/v1/signals/support/nosuchid", `{"value":"support"}`, http.StatusNotFound)
	other.do(http.MethodDelete, "/v1/signals/support/nosuchid", "", http.StatusNoContent)
}

// TestBillSignalSwitchesDirectly: one signal per person per bill; support
// switches to oppose without a withdrawal and replaces the old value.
func TestBillSignalSwitchesDirectly(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	item := data.ItemRef{Kind: data.ItemBillSignal, ID: billPath}
	path := "/v1/signals/bill_signal/" + billPath

	c.do(http.MethodPut, path, `{"value":"support"}`, http.StatusOK)
	if tot := totals(t, e, item); tot.Support != 1 || tot.Oppose != 0 {
		t.Fatalf("after support: %+v", tot)
	}
	got := c.do(http.MethodPut, path, `{"value":"oppose"}`, http.StatusOK)
	if str(got, "value") != "oppose" {
		t.Fatalf("receipt = %v", got)
	}
	if tot := totals(t, e, item); tot.Support != 0 || tot.Oppose != 1 {
		t.Fatalf("after switch: %+v", tot)
	}
	list := c.do(http.MethodGet, "/v1/me/signals", "", http.StatusOK)
	if items, _ := list["items"].([]any); len(items) != 1 {
		t.Fatalf("own list after switch = %v, want one entry", list)
	}
	c.do(http.MethodDelete, path, "", http.StatusNoContent)
	if tot := totals(t, e, item); tot != (write.Totals{}) {
		t.Fatalf("after withdrawal: %+v", tot)
	}
	c.do(http.MethodPut, "/v1/signals/bill_signal/us-119-hr-9", `{"value":"support"}`, http.StatusNotFound)
	c.do(http.MethodPut, "/v1/signals/bill_signal/bogus", `{"value":"support"}`, http.StatusBadRequest)
}

// TestSignalsFreezeWhenTheBillCloses: no set or withdrawal once review is closed.
func TestSignalsFreezeWhenTheBillCloses(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	c := newClient(t, e, subjTester)
	path := "/v1/signals/bill_signal/" + billPath
	c.do(http.MethodPut, path, `{"value":"support"}`, http.StatusOK)

	b, err := store.GetBill(t.Context(), data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 4127})
	if err != nil {
		t.Fatal(err)
	}
	b.ReviewState = data.ReviewClosed
	if err := store.PutBill(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	c.do(http.MethodPut, path, `{"value":"oppose"}`, http.StatusConflict)
	c.do(http.MethodDelete, path, "", http.StatusConflict)
	if tot := totals(t, e, data.ItemRef{Kind: data.ItemBillSignal, ID: billPath}); tot.Support != 1 {
		t.Fatalf("frozen signal changed: %+v", tot)
	}
}

// TestMarkupRequests: only eligible bills, an optional private reason (empty
// allowed), withdrawal deletes the reason, repeats change nothing.
func TestMarkupRequests(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	ref := addEligibleBill(t, store)
	c := newClient(t, e, subjTester)
	item := data.ItemRef{Kind: data.ItemMarkupRequest, ID: eligibleBil}
	path := "/v1/markup-requests/" + eligibleBil

	c.do(http.MethodPut, "/v1/markup-requests/"+billPath, "", http.StatusConflict)
	c.do(http.MethodPut, "/v1/markup-requests/us-119-hr-9", "", http.StatusConflict)
	c.do(http.MethodPut, "/v1/markup-requests/us-119-hr-5000", "", http.StatusNotFound)

	got := c.do(http.MethodPut, path, "", http.StatusOK)
	if str(got, "value") != "support" {
		t.Fatalf("receipt = %v", got)
	}
	c.do(http.MethodPut, path, `{"reason":"my district needs it"}`, http.StatusOK)
	c.do(http.MethodPut, path, "", http.StatusOK)
	if got := totals(t, e, item).Support; got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
	rs, err := e.ports.RequestReasons.ListForBill(t.Context(), ref, data.Page{})
	if err != nil || len(rs.Items) != 1 || rs.Items[0].Reason != "my district needs it" {
		t.Fatalf("reasons = %+v, %v", rs, err)
	}
	c.do(http.MethodPut, path, `{"reason":""}`, http.StatusOK)
	rs, _ = e.ports.RequestReasons.ListForBill(t.Context(), ref, data.Page{})
	if len(rs.Items) != 0 {
		t.Fatalf("an empty reason should clear the stored one: %+v", rs)
	}
	c.do(http.MethodPut, path, `{"reason":"again"}`, http.StatusOK)
	c.do(http.MethodDelete, path, "", http.StatusNoContent)
	c.do(http.MethodDelete, path, "", http.StatusNoContent)
	rs, _ = e.ports.RequestReasons.ListForBill(t.Context(), ref, data.Page{})
	if len(rs.Items) != 0 || totals(t, e, item).Support != 0 {
		t.Fatalf("withdrawal left a reason or a count: %+v", rs)
	}
}

// TestMarkupReasonIsBounded: the contract bounds the reason; a client that ignores it is refused.
func TestMarkupReasonIsBounded(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	addEligibleBill(t, store)
	c := newClient(t, e, subjTester)
	path := "/v1/markup-requests/" + eligibleBil
	hdr := writeHdr(c.csrf)
	hdr.Set("Content-Type", "application/json")
	long := `{"reason":"` + strings.Repeat("x", 1001) + `"}`
	if got := c.b.do(http.MethodPut, path, hdr, long); got.StatusCode != http.StatusBadRequest {
		t.Fatalf("long reason = %d, want 400", got.StatusCode)
	}
}

// TestOwnSignalsArePrivate: each person lists and withdraws only their own.
func TestOwnSignalsArePrivate(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	addEligibleBill(t, store)
	a := newClient(t, e, subjTester)
	b := newClient(t, e, subjSteward)
	a.do(http.MethodPut, "/v1/signals/bill_signal/"+billPath, `{"value":"oppose"}`, http.StatusOK)
	a.do(http.MethodPut, "/v1/markup-requests/"+eligibleBil, "", http.StatusOK)

	la := a.do(http.MethodGet, "/v1/me/signals", "", http.StatusOK)
	if items, _ := la["items"].([]any); len(items) != 2 {
		t.Fatalf("own list = %v, want two", la)
	}
	lb := b.do(http.MethodGet, "/v1/me/signals", "", http.StatusOK)
	if items, _ := lb["items"].([]any); len(items) != 0 {
		t.Fatalf("another person's list = %v, want empty", lb)
	}
	// B's withdrawal of the same items touches only B's (absent) signals.
	b.do(http.MethodDelete, "/v1/signals/bill_signal/"+billPath, "", http.StatusNoContent)
	b.do(http.MethodDelete, "/v1/markup-requests/"+eligibleBil, "", http.StatusNoContent)
	la = a.do(http.MethodGet, "/v1/me/signals", "", http.StatusOK)
	if items, _ := la["items"].([]any); len(items) != 2 {
		t.Fatalf("own list after another's withdrawal = %v, want two", la)
	}
	a.do(http.MethodDelete, "/v1/markup-requests/"+eligibleBil, "", http.StatusNoContent)
	la = a.do(http.MethodGet, "/v1/me/signals", "", http.StatusOK)
	if items, _ := la["items"].([]any); len(items) != 1 {
		t.Fatalf("own list after withdrawal = %v, want one", la)
	}
}

// TestSignalWritesNeedTheBarriers: the routes sit behind session, Origin, and token.
func TestSignalWritesNeedTheBarriers(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	b := e.browser()
	for _, rt := range [][2]string{
		{http.MethodPut, "/v1/signals/bill_signal/" + billPath},
		{http.MethodDelete, "/v1/signals/bill_signal/" + billPath},
		{http.MethodPut, "/v1/markup-requests/" + eligibleBil},
		{http.MethodDelete, "/v1/markup-requests/" + eligibleBil},
		{http.MethodGet, "/v1/me/signals"},
	} {
		hdr := http.Header{"Content-Type": {"application/json"}, "Origin": {webOrigin}}
		if got := b.do(rt[0], rt[1], hdr, `{"value":"support"}`); got.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s without a session = %d, want 401", rt[0], rt[1], got.StatusCode)
		}
	}
}

// TestLedgerHoldsNoAccountLink: the stored signals and reasons carry no account id or
// subject, and a copy of them cannot be tied to the account without the signal key.
func TestLedgerHoldsNoAccountLink(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	addEligibleBill(t, store)
	c := newClient(t, e, subjTester)
	acct := accountOf(t, e, c)
	c.do(http.MethodPut, "/v1/signals/bill_signal/"+billPath, `{"value":"support"}`, http.StatusOK)
	c.do(http.MethodPut, "/v1/markup-requests/"+eligibleBil, `{"reason":"why"}`, http.StatusOK)

	item := data.ItemRef{Kind: data.ItemBillSignal, ID: billPath}
	sigs, err := e.ports.Signals.ListForItem(t.Context(), item, data.Page{})
	if err != nil || len(sigs.Items) != 1 {
		t.Fatalf("signals = %+v, %v", sigs, err)
	}
	reasons, err := e.ports.RequestReasons.ListForBill(t.Context(),
		data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 77}, data.Page{})
	if err != nil || len(reasons.Items) != 1 {
		t.Fatalf("reasons = %+v, %v", reasons, err)
	}
	assertNoIdentity(t, sigs, reasons)
	assertKeyLinks(t, acct, item, sigs.Items[0].Key)
	if sigs.Items[0].CreatedDay != e.clock().UTC().Truncate(24*time.Hour) {
		t.Fatalf("created day = %v, want day precision", sigs.Items[0].CreatedDay)
	}
}

// assertKeyLinks checks that only the real signal key recomputes the stored key.
func assertKeyLinks(t *testing.T, acct write.AccountID, item data.ItemRef, stored write.SignalKey) {
	t.Helper()
	wrong, err := localkeys.New(localkeys.Config{Secret: []byte("another-secret-0123456789abcdef0123")})
	if err != nil {
		t.Fatal(err)
	}
	guess, err := write.NewSignalKey(t.Context(), wrong, acct, item)
	if err != nil {
		t.Fatal(err)
	}
	if guess == stored {
		t.Fatal("a key from another secret links the signal to the account")
	}
	right, err := write.NewSignalKey(t.Context(), newKeys(t), acct, item)
	if err != nil || right != stored {
		t.Fatalf("the real key must link: %v", err)
	}
}
