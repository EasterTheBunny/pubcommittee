package writeapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// historyOf lists the steward entries of the public log for one suggested edit, oldest first.
func historyOf(t *testing.T, store *memory.Store, sid string) []data.LogEntry {
	t.Helper()
	page, err := store.ListLog(t.Context(), data.Page{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var out []data.LogEntry
	for _, le := range page.Items {
		if le.Kind == "steward" && le.Subject == "suggestion/"+sid {
			out = append(out, le)
		}
	}
	slices.Reverse(out)
	return out
}

// TestSeveralStewardsActOnOneEdit: two stewards each mark the same edit well formed on the same day, with no
// notes: each is its own entry under its own role id (M2-26).
func TestSeveralStewardsActOnOneEdit(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	author := newClient(t, e, subjTester)
	one, two := newClient(t, e, subjSteward), newClient(t, e, subjSteward2)
	sid := newModerationSuggestion(t, author)
	act := "/v1/steward/suggestions/" + sid + "/actions"
	a := one.do(http.MethodPost, act, `{"action":"mark-well-formed"}`, http.StatusOK)
	b := two.do(http.MethodPost, act, `{"action":"mark-well-formed"}`, http.StatusOK)
	if str(a, "id") == str(b, "id") || str(a, "actor_role") == str(b, "actor_role") {
		t.Fatalf("two stewards share an entry: %v %v", a, b)
	}
	if got := historyOf(t, store, sid); len(got) != 2 {
		t.Fatalf("%d steward entries, want 2", len(got))
	}
}

// TestPendingFixRefusesEveryStewardActionWithItsReason: while a wording fix waits, every steward action by any
// steward is refused with the plain sentence; after the author decides the action goes through (M2-26).
func TestPendingFixRefusesEveryStewardActionWithItsReason(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	author := newClient(t, e, subjTester)
	one, two := newClient(t, e, subjSteward), newClient(t, e, subjSteward2)
	sid := newModerationSuggestion(t, author)
	act := "/v1/steward/suggestions/" + sid + "/actions"
	fix := `{"action":"offer-wording-fix","note":"same note","wording_fix":{"replacement":"Each clinic shall post hours"}}`
	one.do(http.MethodPost, act, fix, http.StatusOK)
	for _, body := range []string{
		`{"action":"mark-well-formed"}`, `{"action":"flag-changed"}`, fix,
		`{"action":"re-anchor","anchor":` + anchorAt("5", "5") + `}`,
	} {
		for _, c := range []*client{one, two} {
			got := c.do(http.MethodPost, act, body, http.StatusConflict)
			if str(got, "detail") != writeapi.StewardFixPendingMessage {
				t.Fatalf("detail = %q", str(got, "detail"))
			}
		}
	}
	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/wording-fix", `{"decision":"reject"}`, http.StatusOK)
	two.do(http.MethodPost, act, `{"action":"mark-well-formed"}`, http.StatusOK)
	x, _ := store.GetSuggestion(t.Context(), sid)
	if x.StewardReview != data.StewardWellFormed {
		t.Fatalf("review = %q", x.StewardReview)
	}
}

// TestModeratorFormsAskToConfirm: the form pages of remove and suspend, and the inline dismissal of the queue,
// send only from a "Confirm" button inside a popup (the HTML popover attribute, no script), naming the action,
// the item and the rule; the steward form opens with the plain sentence while a fix is pending (M2-26).
func TestModeratorFormsAskToConfirm(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	author := newClient(t, e, subjTester)
	sid := newSuggestion(t, author)
	next := url.QueryEscape(webOrigin + "/suggestions/" + sid)
	sb, _ := signedIn(t, e, subjSteward)
	flag := newClient(t, e, subjSteward)
	flag.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusCreated)
	mb, _ := signedIn(t, e, subjModerator)
	for _, op := range []string{"remove", "suspend"} {
		page := mb.do(http.MethodGet, "/forms/"+op+"?target=suggestion/"+sid+"&rule=spam&next="+next, nil, "")
		for _, want := range []string{
			`popovertarget="confirm"`, `data-testid="confirm-popup"`, "suggestion/" + sid, "under rule spam",
			"public moderation log", ">Confirm</button>", ">Cancel</button>", `disabled hidden`,
		} {
			if !strings.Contains(page.Body, want) {
				t.Errorf("%s form lacks %q: %s", op, want, page.Body)
			}
		}
	}
	queue := mb.do(http.MethodGet, "/account/moderation", nil, "")
	if !strings.Contains(queue.Body, `data-testid="confirm-popup"`) || !strings.Contains(queue.Body, "dismiss the flag on suggestion/"+sid) {
		t.Errorf("the dismissal does not ask: %s", queue.Body)
	}
	if page := sb.do(http.MethodGet, "/forms/steward?id="+sid+"&next="+next, nil, ""); strings.Contains(page.Body, "waiting for the author") {
		t.Errorf("a steward form without a fix says one waits")
	}
	fixer := newClient(t, e, subjSteward2)
	fixer.do(http.MethodPost, "/v1/steward/suggestions/"+sid+"/actions",
		`{"action":"offer-wording-fix","wording_fix":{"replacement":"Each clinic shall post hours"}}`, http.StatusOK)
	page := sb.do(http.MethodGet, "/forms/steward?id="+sid+"&next="+next, nil, "")
	if !strings.Contains(page.Body, "waiting for the author&#39;s decision.") {
		t.Errorf("the steward form lacks the sentence: %s", page.Body)
	}
}

// TestAuthorDecisionsAreInTheHistory: a rejected fix, a new offer (same steward, same day, same note), and its
// acceptance are four entries; the author's carry no role id and never the offered wording.
func TestAuthorDecisionsAreInTheHistory(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	author := newClient(t, e, subjTester)
	steward := newClient(t, e, subjSteward)
	sid := newModerationSuggestion(t, author)
	act, dec := "/v1/steward/suggestions/"+sid+"/actions", "/v1/suggestions/"+sid+"/wording-fix"
	fix := `{"action":"offer-wording-fix","note":"same note","wording_fix":{"replacement":"Each clinic shall post hours"}}`
	steward.do(http.MethodPost, act, fix, http.StatusOK)
	author.do(http.MethodPost, dec, `{"decision":"reject"}`, http.StatusOK)
	steward.do(http.MethodPost, act, fix, http.StatusOK)
	author.do(http.MethodPost, dec, `{"decision":"accept"}`, http.StatusOK)
	got := make([]string, 0, 4)
	for _, le := range historyOf(t, store, sid) {
		got = append(got, le.ActorRole+"|"+le.Reason)
	}
	want := []string{
		"steward-1|offered a wording fix to the author", "|the author rejected the wording fix",
		"steward-1|offered a wording fix to the author", "|the author accepted the wording fix",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("history = %q, want %q", got, want)
	}
}
