package conformance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed values for the reviewer privacy suite.
const (
	rpAlice   = write.AccountID("acct-alice")
	rpBob     = write.AccountID("acct-bob")
	rpBillA   = "us-119-hr-1"
	rpBillB   = "us-119-hr-2"
	rpDay     = 27
	rpPage    = 100
	rpBillsAB = 2
)

// ReviewerPrivacyEnv is the setup ReviewerPrivacy runs against. Keys and
// OtherKeys hold different secrets; Reviewers is fresh.
type ReviewerPrivacyEnv struct {
	Keys      write.Keys
	OtherKeys write.Keys
	Reviewers write.Reviewers
}

// rpRecord records the account as a reviewer of each bill, twice, to show that
// a repeat adds nothing.
func rpRecord(ctx context.Context, t *testing.T, env ReviewerPrivacyEnv, acct write.AccountID, bills ...string) {
	t.Helper()
	day := time.Date(sigYear, time.November, rpDay, 0, 0, 0, 0, time.UTC)
	for _, bill := range bills {
		key, err := write.NewReviewerKey(ctx, env.Keys, acct, bill)
		if err != nil {
			t.Fatalf("reviewer key: %v", err)
		}
		for range 2 {
			if err := env.Reviewers.Record(ctx, write.Reviewer{Key: key, Bill: bill, FirstDay: day}); err != nil {
				t.Fatalf("record: %v", err)
			}
		}
	}
}

// rpHas reports whether the bill's stored reviewers include the key.
func rpHas(ctx context.Context, t *testing.T, r write.Reviewers, bill string, key write.ReviewerKey) bool {
	t.Helper()
	pg, err := r.ListForBill(ctx, bill, data.Page{Limit: rpPage})
	if err != nil {
		t.Fatalf("list for bill: %v", err)
	}
	for _, rv := range pg.Items {
		if rv.Key.Hex == key.Hex {
			return true
		}
	}
	return false
}

// ReviewerPrivacy checks that the reviewer record alone cannot say who took
// part where: no stored value is or contains an account id, one person's rows
// on two bills share no key, the wrong secret finds nothing, the right secret
// finds exactly the bills a person took part in, and a repeat counts once.
func ReviewerPrivacy(t *testing.T, factory func(t *testing.T) ReviewerPrivacyEnv) {
	t.Helper()
	ctx := context.Background()
	env := factory(t)
	rpRecord(ctx, t, env, rpAlice, rpBillA, rpBillB)
	rpRecord(ctx, t, env, rpBob, rpBillB)
	rpCheckStoreAlone(ctx, t, env.Reviewers)
	rpCheckKeys(ctx, t, env)
}

// rpCheckStoreAlone checks the counts, and that no stored key names an account
// or repeats across bills.
func rpCheckStoreAlone(ctx context.Context, t *testing.T, r write.Reviewers) {
	t.Helper()
	until := time.Date(sigYear, time.December, 1, 0, 0, 0, 0, time.UTC)
	for bill, want := range map[string]int{rpBillA: 1, rpBillB: rpBillsAB} {
		got, err := r.Count(ctx, bill, until)
		if err != nil || got != want {
			t.Fatalf("count of %s = %d, %v; want %d", bill, got, err, want)
		}
	}
	seen := map[string]bool{}
	for _, bill := range []string{rpBillA, rpBillB} {
		pg, err := r.ListForBill(ctx, bill, data.Page{Limit: rpPage})
		if err != nil {
			t.Fatalf("list for bill: %v", err)
		}
		for _, rv := range pg.Items {
			if strings.Contains(rv.Key.Hex, "alice") || strings.Contains(rv.Key.Hex, "bob") || seen[rv.Key.Hex] {
				t.Fatalf("stored key %q names an account or repeats across bills", rv.Key.Hex)
			}
			seen[rv.Key.Hex] = true
		}
	}
}

// rpCheckKeys checks what the wrong and the right secret find.
func rpCheckKeys(ctx context.Context, t *testing.T, env ReviewerPrivacyEnv) {
	t.Helper()
	otherA, err := write.NewReviewerKey(ctx, env.OtherKeys, rpAlice, rpBillA)
	if err != nil {
		t.Fatal(err)
	}
	if rpHas(ctx, t, env.Reviewers, rpBillA, otherA) {
		t.Fatal("the wrong secret found a reviewer")
	}
	aliceA, err := write.NewReviewerKey(ctx, env.Keys, rpAlice, rpBillA)
	if err != nil {
		t.Fatal(err)
	}
	bobA, err := write.NewReviewerKey(ctx, env.Keys, rpBob, rpBillA)
	if err != nil {
		t.Fatal(err)
	}
	if !rpHas(ctx, t, env.Reviewers, rpBillA, aliceA) || rpHas(ctx, t, env.Reviewers, rpBillA, bobA) {
		t.Fatal("the right secret did not find exactly the people who took part")
	}
	sig, err := write.NewSignalKey(ctx, env.Keys, rpAlice, data.ItemRef{Kind: data.ItemBillSignal, ID: rpBillA})
	if err != nil {
		t.Fatal(err)
	}
	if sig.Hex == aliceA.Hex {
		t.Fatal("a reviewer key equals a signal key, so the two tables would join")
	}
}
