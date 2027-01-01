package writeapi_test

import (
	"net/http"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

func reviewerCount(t *testing.T, e *env, bill string) int {
	t.Helper()
	n, err := e.ports.Reviewers.Count(t.Context(), bill, e.clock().AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestOnePersonCountsOnceAsReviewerWhateverTheyDo: a comment, a reply, a
// suggested edit, a bill signal, a support, and a withdrawal make one reviewer
// of the bill; nobody else is counted, and no answer carries a count.
func TestOnePersonCountsOnceAsReviewerWhateverTheyDo(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)
	th := c.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("1", "1")+`,"body":"Why this wording?"}`, http.StatusCreated)
	c.do(http.MethodPost, "/v1/threads/"+str(th, "id")+"/comments", `{"body":"A reply"}`, http.StatusCreated)
	sid := newSuggestion(t, c)
	c.do(http.MethodPut, "/v1/signals/bill_signal/"+billPath, `{"value":"support"}`, http.StatusOK)
	got := c.do(http.MethodPut, "/v1/signals/support/"+sid, `{"value":"support"}`, http.StatusOK)
	if len(got) != 2 {
		t.Fatalf("receipt %v carries more than item and value", got)
	}
	c.do(http.MethodDelete, "/v1/signals/support/"+sid, "", http.StatusNoContent)
	c.do(http.MethodDelete, "/v1/signals/bill_signal/"+billPath, "", http.StatusNoContent)
	if n := reviewerCount(t, e, billPath); n != 1 {
		t.Fatalf("reviewers after one person acted and withdrew = %d, want 1", n)
	}
	other.do(http.MethodPut, "/v1/signals/bill_signal/"+billPath, `{"value":"oppose"}`, http.StatusOK)
	if n := reviewerCount(t, e, billPath); n != 2 {
		t.Fatalf("reviewers after a second person signalled = %d, want 2", n)
	}
}

// TestMarkupRequestCountsOnlyWhenConfiguredAndKeysDoNotJoin: a markup request is
// a review action only when configured (open question); one person's reviewer
// keys on two bills and their signal key share nothing.
func TestMarkupRequestCountsOnlyWhenConfiguredAndKeysDoNotJoin(t *testing.T) {
	t.Parallel()
	for _, counts := range []bool{false, true} {
		ports := memwrite.NewPrivatePorts(newKeys(t))
		store := memory.New()
		if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
			t.Fatal(err)
		}
		addEligibleBill(t, store)
		rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
		e := newEnv(t, envOpts{ports: ports, review: rp, markupHit: counts})
		c := newClient(t, e, subjTester)
		c.do(http.MethodPut, "/v1/signals/bill_signal/"+billPath, `{"value":"support"}`, http.StatusOK)
		c.do(http.MethodPut, "/v1/markup-requests/"+eligibleBil, "", http.StatusOK)
		want := 0
		if counts {
			want = 1
		}
		if n := reviewerCount(t, e, eligibleBil); n != want {
			t.Fatalf("markup counts=%v: reviewers of the markup bill = %d, want %d", counts, n, want)
		}
		if n := reviewerCount(t, e, billPath); n != 1 {
			t.Fatalf("reviewers of the signalled bill = %d, want 1", n)
		}
		assertKeysDoNotJoin(t, e, accountOf(t, e, c))
	}
}

// assertKeysDoNotJoin checks that the one person's reviewer keys on two
// bills share nothing with each other or with their signal key.
func assertKeysDoNotJoin(t *testing.T, e *env, acct write.AccountID) {
	t.Helper()
	a, err := write.NewReviewerKey(t.Context(), e.ports.Keys, acct, billPath)
	if err != nil {
		t.Fatal(err)
	}
	b, err := write.NewReviewerKey(t.Context(), e.ports.Keys, acct, eligibleBil)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := write.NewSignalKey(t.Context(), e.ports.Keys, acct, data.ItemRef{Kind: data.ItemBillSignal, ID: billPath})
	if err != nil {
		t.Fatal(err)
	}
	if a.Hex == b.Hex || a.Hex == sig.Hex || b.Hex == sig.Hex {
		t.Fatalf("keys join: %s %s %s", a.Hex, b.Hex, sig.Hex)
	}
}
