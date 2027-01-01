package writeapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const opposePath = "/v1/signals/bill_signal/" + billPath

// mine returns the person's own list as "<kind>:<id>=<value>", sorted.
func mine(t *testing.T, c *client) []string {
	t.Helper()
	list := c.do(http.MethodGet, "/v1/me/signals", "", http.StatusOK)
	items, _ := list["items"].([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		m, _ := it.(map[string]any)
		ref, _ := m["item"].(map[string]any)
		out = append(out, str(ref, "kind")+":"+str(ref, "id")+"="+str(m, "value"))
	}
	slices.Sort(out)
	return out
}

func tagTotals(t *testing.T, e *env, kind data.ItemKind, id string) int {
	t.Helper()
	return totals(t, e, data.ItemRef{Kind: kind, ID: id}).Support
}

// TestOpposeWithReasonsAndRidersIsOneWrite: an Oppose with two reasons and two sections stores all of it, the own list
// shows it, a new set replaces the old one, and the lists given are the person's whole set.
func TestOpposeWithReasonsAndRidersIsOneWrite(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	body := `{"value":"oppose","reasons":["too-complex","unrelated-riders"],"rider_sections":["s1","s4"]}`
	r := c.do(http.MethodPut, opposePath, body, http.StatusOK)
	if len(r) != 2 || str(r, "value") != "oppose" {
		t.Fatalf("receipt = %v; want only item and value", r)
	}
	want := []string{
		"bill_signal:" + billPath + "=oppose",
		"oppose_reason:" + billPath + ":too-complex=support",
		"oppose_reason:" + billPath + ":unrelated-riders=support",
		"rider_tag:" + billPath + ":s1=support",
		"rider_tag:" + billPath + ":s4=support",
	}
	if got := mine(t, c); !slices.Equal(got, want) {
		t.Fatalf("own list = %v\nwant %v", got, want)
	}
	for _, id := range []string{"too-complex", "unrelated-riders"} {
		if n := tagTotals(t, e, data.ItemOpposeReason, billPath+":"+id); n != 1 {
			t.Fatalf("reason %s = %d, want 1", id, n)
		}
	}
	if n := tagTotals(t, e, data.ItemRiderTag, billPath+":s4"); n != 1 {
		t.Fatalf("rider s4 = %d, want 1", n)
	}
	checkReplacedSet(t, e, c, body)
}

// checkReplacedSet writes the same Oppose again (nothing changes), then a new set, and checks what it replaced.
func checkReplacedSet(t *testing.T, e *env, c *client, body string) {
	t.Helper()
	c.do(http.MethodPut, opposePath, body, http.StatusOK)
	c.do(http.MethodPut, opposePath,
		`{"value":"oppose","reasons":["unrelated-riders","disagree-with-policy"],"rider_sections":["s4"]}`, http.StatusOK)
	if n := tagTotals(t, e, data.ItemOpposeReason, billPath+":too-complex"); n != 0 {
		t.Fatalf("dropped reason still counts: %d", n)
	}
	if n := tagTotals(t, e, data.ItemRiderTag, billPath+":s1"); n != 0 {
		t.Fatalf("dropped rider still counts: %d", n)
	}
	if n := tagTotals(t, e, data.ItemRiderTag, billPath+":s4"); n != 1 {
		t.Fatalf("kept rider = %d, want 1", n)
	}
	// Dropping the reason unrelated-riders takes the rider picks with it: they are refused without it.
	c.do(http.MethodPut, opposePath, `{"value":"oppose","reasons":["too-complex"],"rider_sections":["s4"]}`,
		http.StatusBadRequest)
	c.do(http.MethodPut, opposePath, `{"value":"oppose","reasons":["too-complex"]}`, http.StatusOK)
	if n := tagTotals(t, e, data.ItemRiderTag, billPath+":s4"); n != 0 {
		t.Fatalf("rider without its reason = %d, want 0", n)
	}
	if got := mine(t, c); len(got) != 2 {
		t.Fatalf("own list = %v, want the Oppose and one reason", got)
	}
}

// TestSwitchingOrWithdrawingClearsReasonsAndRiders: a Support, and a withdrawal, remove every reason and rider.
func TestSwitchingOrWithdrawingClearsReasonsAndRiders(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	body := `{"value":"oppose","reasons":["too-complex","unrelated-riders"],"rider_sections":["s4"]}`
	for _, end := range []func(){
		func() { c.do(http.MethodPut, opposePath, `{"value":"support"}`, http.StatusOK) },
		func() { c.do(http.MethodDelete, opposePath, "", http.StatusNoContent) },
	} {
		c.do(http.MethodPut, opposePath, body, http.StatusOK)
		if got := mine(t, c); len(got) != 4 {
			t.Fatalf("own list = %v, want four", got)
		}
		end()
		for _, it := range []data.ItemRef{
			{Kind: data.ItemOpposeReason, ID: billPath + ":too-complex"},
			{Kind: data.ItemOpposeReason, ID: billPath + ":unrelated-riders"},
			{Kind: data.ItemRiderTag, ID: billPath + ":s4"},
		} {
			if n := totals(t, e, it).Support; n != 0 {
				t.Fatalf("%s still counts %d", it, n)
			}
		}
	}
	// After the withdrawal nothing is left; after a Support only the Support is.
	if got := mine(t, c); len(got) != 0 {
		t.Fatalf("own list after withdrawal = %v", got)
	}
}

// TestRefusedTagWritesChangeNothing: a reason or rider on a Support, a rider without unrelated-riders, a section
// not in the latest version are refused with a message and store nothing.
func TestRefusedTagWritesChangeNothing(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	cases := map[string]string{
		"a reason on a Support":      `{"value":"support","reasons":["too-complex"]}`,
		"a rider on a Support":       `{"value":"support","reasons":["unrelated-riders"],"rider_sections":["s4"]}`,
		"a rider without its reason": `{"value":"oppose","reasons":["too-complex"],"rider_sections":["s4"]}`,
		"a rider without any reason": `{"value":"oppose","rider_sections":["s4"]}`,
		"a missing section":          `{"value":"oppose","reasons":["unrelated-riders"],"rider_sections":["zz9"]}`,
	}
	for name, body := range cases {
		out := c.do(http.MethodPut, opposePath, body, http.StatusBadRequest)
		if str(out, "detail") == "" {
			t.Fatalf("%s: the refusal has no message: %v", name, out)
		}
	}
	if got := mine(t, c); len(got) != 0 {
		t.Fatalf("a refused write stored %v", got)
	}
	// A reason on a suggested edit's support is refused too.
	sid := newSuggestion(t, newClient(t, e, subjSteward))
	c.do(http.MethodPut, "/v1/signals/support/"+sid, `{"value":"support","reasons":["too-complex"]}`, http.StatusBadRequest)
}

// TestTagRowsCarryNoAccountOrTier: the stored tag rows hold a key, an item, and a day; no tier, and no
// field names the account, the Oppose, or another tag.
func TestTagRowsCarryNoAccountOrTier(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	c := newClient(t, e, subjTester)
	c.do(http.MethodPut, opposePath,
		`{"value":"oppose","reasons":["too-complex","unrelated-riders"],"rider_sections":["s4"]}`, http.StatusOK)
	acct := accountOf(t, e, c)
	seen := 0
	for _, it := range []data.ItemRef{
		{Kind: data.ItemOpposeReason, ID: billPath + ":too-complex"},
		{Kind: data.ItemRiderTag, ID: billPath + ":s4"},
	} {
		pg, err := e.ports.Signals.ListForItem(t.Context(), it, data.Page{})
		if err != nil || len(pg.Items) != 1 {
			t.Fatalf("rows of %s = %+v, %v", it, pg, err)
		}
		row := pg.Items[0]
		if row.TierAtSignal != 0 {
			t.Fatalf("a tag row holds tier %d", row.TierAtSignal)
		}
		// The key is not the key of the Oppose or of another tag: nothing stored relates them.
		oppose, err := write.NewSignalKey(t.Context(), newKeys(t), acct, data.ItemRef{Kind: data.ItemBillSignal, ID: billPath})
		if err != nil {
			t.Fatal(err)
		}
		if row.Key == oppose || strings.Contains(row.Key.Hex, string(acct)) {
			t.Fatalf("a tag key relates to the Oppose or the account: %+v", row.Key)
		}
		// Only the real signal key links the row to the account.
		assertKeyLinks(t, acct, it, row.Key)
		seen++
	}
	if seen != 2 {
		t.Fatalf("rows checked = %d", seen)
	}
}
