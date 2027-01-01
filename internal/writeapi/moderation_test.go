package writeapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

const suggestionText = "The Secretary shall publish the clinic hours"

// modEnv is a write-api with the review, moderation, and steward routes over
// a seeded memory store.
func modEnv(t *testing.T) (*env, *memory.Store) {
	t.Helper()
	return modEnvLines(t, 0)
}

// modEnvLines is modEnv with the suggested-edit line limit set (0 is the default, negative no limit).
func modEnvLines(t *testing.T, maxLines int) (*env, *memory.Store) {
	t.Helper()
	store := memory.New()
	if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
	mp := &writeapi.ModerationPorts{Flags: memwrite.NewFlags(), Log: store, Actions: memwrite.NewModActions()}
	return newEnv(t, envOpts{review: rp, moderation: mp, maxLines: maxLines}), store
}

// moderationEntries keeps the entries moderators wrote; the seed holds others.
func moderationEntries(items []data.LogEntry) []data.LogEntry {
	var out []data.LogEntry
	for _, e := range items {
		if e.Kind == "moderation" {
			out = append(out, e)
		}
	}
	return out
}

func newModerationSuggestion(t *testing.T, c *client) string {
	t.Helper()
	sg := c.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("4", "4")+`,"title":"Clearer","replacement":"`+suggestionText+`","reason":"plain words"}`,
		http.StatusCreated)
	return str(sg, "id")
}

func supportOf(t *testing.T, e *env, sid string) {
	t.Helper()
	sig := write.Signal{
		Key: data.Keyed{Version: 1, Hex: "cd"}, Item: data.ItemRef{Kind: data.ItemSupport, ID: sid},
		Value: write.SignalSupport, CreatedDay: e.clock().Truncate(24 * time.Hour),
	}
	if err := e.ports.Signals.Create(t.Context(), sig); err != nil {
		t.Fatal(err)
	}
}

// TestRemovalIsLoggedWithItsRuleAndNotTheText: a moderator removes a
// suggested edit for a rule; the item shows as removed and the public log has
// the rule, the moderator's public role id, and none of the removed text.
func TestRemovalIsLoggedWithItsRuleAndNotTheText(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	tester := newClient(t, e, subjTester)
	mod := newClient(t, e, subjModerator)
	sid := newModerationSuggestion(t, tester)

	// The author cannot flag their own item, and the refusal names no one (M2-23); another person can.
	own := tester.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusForbidden)
	if d := str(own, "detail"); !strings.Contains(d, "your own") || strings.Contains(strings.ToLower(d), "tester") {
		t.Fatalf("own flag refusal = %v", own)
	}
	other := newClient(t, e, subjSteward)
	f := other.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusCreated)
	other.do(http.MethodPost, "/v1/flags", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusConflict)
	flags := mod.do(http.MethodGet, "/v1/moderator/flags", "", http.StatusOK)
	if items, _ := flags["items"].([]any); len(items) != 1 {
		t.Fatalf("flags = %v", flags)
	}
	entry := mod.do(http.MethodPost, "/v1/moderator/removals",
		`{"target":"suggestion/`+sid+`","rule":"spam","reason":"automated submission","flag_id":"`+str(f, "id")+`"}`, http.StatusOK)
	if str(entry, "actor_role") != "moderator-1" || entry["subject"] != "suggestion/"+sid ||
		!strings.Contains(str(entry, "reason"), "spam") {
		t.Fatalf("log entry = %v", entry)
	}
	x, err := store.GetSuggestion(t.Context(), sid)
	if err != nil || x.State != data.ModerationRemoved {
		t.Fatalf("suggestion = %+v, %v", x, err)
	}
	assertLogHasNoText(t, store, suggestionText, "plain words")
	mod.do(http.MethodPost, "/v1/moderator/removals", `{"target":"suggestion/`+sid+`","rule":"spam"}`, http.StatusConflict)
	if left := mod.do(http.MethodGet, "/v1/moderator/flags", "", http.StatusOK); len(left["items"].([]any)) != 0 {
		t.Fatalf("flag still open: %v", left)
	}
}

// assertLogHasNoText checks the log holds one moderation entry and none of the words.
func assertLogHasNoText(t *testing.T, store *memory.Store, words ...string) {
	t.Helper()
	log, err := store.ListLog(t.Context(), data.Page{})
	if err != nil {
		t.Fatal(err)
	}
	b := fmt.Sprintf("%+v", log)
	if len(moderationEntries(log.Items)) != 1 {
		t.Fatalf("log = %s", b)
	}
	for _, w := range words {
		if strings.Contains(b, w) {
			t.Fatalf("log holds %q: %s", w, b)
		}
	}
}

// TestThreadRemovalAndDismissal: removing a thread removes its root comment;
// a dismissed flag is logged and leaves the item visible.
func TestThreadRemovalAndDismissal(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	tester := newClient(t, e, subjTester)
	mod := newClient(t, e, subjModerator)
	th := tester.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"abusive words"}`, http.StatusCreated)
	tid := str(th, "id")
	tester.do(http.MethodPost, "/v1/flags", `{"target":"thread/`+tid+`","rule":"harassment"}`, http.StatusForbidden)
	f := newClient(t, e, subjSteward).do(http.MethodPost, "/v1/flags", `{"target":"thread/`+tid+`","rule":"harassment"}`, http.StatusCreated)
	mod.do(http.MethodPost, "/v1/moderator/flags/"+str(f, "id")+"/dismissal", `{"reason":"not abuse"}`, http.StatusOK)
	mod.do(http.MethodPost, "/v1/moderator/flags/"+str(f, "id")+"/dismissal", `{}`, http.StatusConflict)
	if got, _ := store.GetThread(t.Context(), tid); got.State != data.ModerationVisible {
		t.Fatalf("thread = %+v", got)
	}
	mod.do(http.MethodPost, "/v1/moderator/removals", `{"target":"thread/`+tid+`","rule":"harassment"}`, http.StatusOK)
	got, _ := store.GetThread(t.Context(), tid)
	root, _ := store.GetComment(t.Context(), str(th["root"].(map[string]any), "id"))
	if got.State != data.ModerationRemoved || root.State != data.ModerationRemoved {
		t.Fatalf("thread = %+v, root = %+v", got, root)
	}
}

// TestRolesGateStewardAndModeratorRoutes: a tester without a role gets 403 on
// every steward and moderator route; a steward cannot moderate and a
// moderator cannot steward.
func TestRolesGateStewardAndModeratorRoutes(t *testing.T) {
	t.Parallel()
	e, _ := modEnv(t)
	tester := newClient(t, e, subjTester)
	steward := newClient(t, e, subjSteward)
	mod := newClient(t, e, subjModerator)
	sid := newModerationSuggestion(t, tester)
	rm := `{"target":"suggestion/` + sid + `","rule":"spam"}`
	su := `{"target":"suggestion/` + sid + `","rule":"spam","reason":"r"}`
	act := `{"action":"mark-well-formed"}`
	for _, c := range []*client{tester, steward} {
		c.do(http.MethodGet, "/v1/moderator/flags", "", http.StatusForbidden)
		c.do(http.MethodPost, "/v1/moderator/flags/x/dismissal", `{}`, http.StatusForbidden)
		c.do(http.MethodPost, "/v1/moderator/removals", rm, http.StatusForbidden)
		c.do(http.MethodPost, "/v1/moderator/suspensions", su, http.StatusForbidden)
	}
	tester.do(http.MethodPost, "/v1/steward/suggestions/"+sid+"/actions", act, http.StatusForbidden)
	mod.do(http.MethodPost, "/v1/steward/suggestions/"+sid+"/actions", act, http.StatusForbidden)
	steward.do(http.MethodPost, "/v1/steward/suggestions/"+sid+"/actions", act, http.StatusOK)
}

// TestWordingFixChangesTheSuggestionOnlyAfterTheAuthorAccepts: the fix is
// pending and the text unchanged until the author accepts; a rejection leaves
// the text as it was; an accepted fix is a new revision that keeps support.
func TestWordingFixChangesTheSuggestionOnlyAfterTheAuthorAccepts(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	author := newClient(t, e, subjTester)
	steward := newClient(t, e, subjSteward)
	sid := newModerationSuggestion(t, author)
	supportOf(t, e, sid)
	act := "/v1/steward/suggestions/" + sid + "/actions"
	fix := `{"action":"offer-wording-fix","wording_fix":{"replacement":"The Secretary shall publish the hours of each clinic"}}`

	entry := steward.do(http.MethodPost, act, fix, http.StatusOK)
	if str(entry, "actor_role") != "steward-1" || strings.Contains(str(entry, "reason"), "each clinic") {
		t.Fatalf("log entry = %v", entry)
	}
	x, _ := store.GetSuggestion(t.Context(), sid)
	if x.Revision != 1 || x.Replacement != suggestionText || x.StewardReview != data.StewardWordingFixPending {
		t.Fatalf("suggestion before the decision = %+v", x)
	}
	steward.do(http.MethodPost, act, `{"action":"mark-well-formed"}`, http.StatusConflict)
	steward.do(http.MethodPost, "/v1/suggestions/"+sid+"/wording-fix", `{"decision":"accept"}`, http.StatusNotFound)

	assertRejection(t, store, author, sid)

	steward.do(http.MethodPost, act, fix, http.StatusOK)
	out := author.do(http.MethodPost, "/v1/suggestions/"+sid+"/wording-fix", `{"decision":"accept"}`, http.StatusOK)
	if out["revision"] != float64(2) || out["steward_review"] != "not-reviewed" {
		t.Fatalf("accepted = %v", out)
	}
	assertFixAccepted(t, e, store, sid)
	steward.do(http.MethodPost, act, `{"action":"mark-well-formed"}`, http.StatusOK)
	if x, _ = store.GetSuggestion(t.Context(), sid); x.StewardReview != data.StewardWellFormed {
		t.Fatalf("review = %q", x.StewardReview)
	}
}

// assertRejection has the author reject the pending fix and checks the text
// is as it was and nothing is left to accept.
func assertRejection(t *testing.T, store *memory.Store, author *client, sid string) {
	t.Helper()
	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/wording-fix", `{"decision":"reject"}`, http.StatusOK)
	x, _ := store.GetSuggestion(t.Context(), sid)
	if x.Revision != 1 || x.Replacement != suggestionText || x.PendingFix != nil || x.StewardReview != data.StewardNotReviewed {
		t.Fatalf("suggestion after rejection = %+v", x)
	}
	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/wording-fix", `{"decision":"accept"}`, http.StatusConflict)
}

// assertFixAccepted checks the accepted wording is the latest revision, marked
// for the supporters, and that support is untouched.
func assertFixAccepted(t *testing.T, e *env, store *memory.Store, sid string) {
	t.Helper()
	x, _ := store.GetSuggestion(t.Context(), sid)
	revs, _ := store.ListRevisions(t.Context(), sid)
	if x.Replacement != "The Secretary shall publish the hours of each clinic" || len(revs) != 2 || !revs[1].Supported {
		t.Fatalf("suggestion = %+v, revisions = %+v", x, revs)
	}
	assertSupport(t, e, sid, 1)
}

func assertSupport(t *testing.T, e *env, sid string, want int) {
	t.Helper()
	tot, err := e.ports.Signals.Aggregate(t.Context(), data.ItemRef{Kind: data.ItemSupport, ID: sid}, e.clock().AddDate(0, 0, 1))
	if err != nil || tot.Support != want {
		t.Fatalf("support = %+v, %v", tot, err)
	}
}

// TestReAnchorKeepsSupportAndFlagChangedMarksStale: a re-anchored suggestion
// is at its new anchor with its id and support; flagging marks it stale.
func TestReAnchorKeepsSupportAndFlagChangedMarksStale(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	author := newClient(t, e, subjTester)
	steward := newClient(t, e, subjSteward)
	sid := newModerationSuggestion(t, author)
	supportOf(t, e, sid)
	act := "/v1/steward/suggestions/" + sid + "/actions"

	steward.do(http.MethodPost, act, `{"action":"flag-changed"}`, http.StatusOK)
	if x, _ := store.GetSuggestion(t.Context(), sid); !x.Stale {
		t.Fatalf("not stale: %+v", x)
	}
	steward.do(http.MethodPost, act, `{"action":"re-anchor","anchor":`+anchorAt("4", "4")+`}`, http.StatusConflict)
	steward.do(http.MethodPost, act, `{"action":"re-anchor"}`, http.StatusBadRequest)
	entry := steward.do(http.MethodPost, act, `{"action":"re-anchor","anchor":`+anchorAt("1", "1")+`}`, http.StatusOK)
	if !strings.Contains(str(entry, "reason"), "re-anchored") {
		t.Fatalf("log entry = %v", entry)
	}
	x, _ := store.GetSuggestion(t.Context(), sid)
	if x.Anchor.From != 1 || x.Stale || x.ID != sid {
		t.Fatalf("suggestion = %+v", x)
	}
	assertSupport(t, e, sid, 1)
}

// TestSuspensionBlocksTheWriter: a moderator suspends the account that wrote
// an item, through the item; the account's sessions end, it cannot write, and
// the log names the rule and the role id but no account.
func TestSuspensionBlocksTheWriter(t *testing.T) {
	t.Parallel()
	e, store := modEnv(t)
	author := newClient(t, e, subjTester)
	mod := newClient(t, e, subjModerator)
	sid := newModerationSuggestion(t, author)
	tgt := `"target":"suggestion/` + sid + `","rule":"spam"`

	mod.do(http.MethodPost, "/v1/moderator/suspensions", `{`+tgt+`,"reason":" "}`, http.StatusBadRequest)
	entry := mod.do(http.MethodPost, "/v1/moderator/suspensions", `{`+tgt+`,"reason":"automated submission"}`, http.StatusOK)
	if str(entry, "actor_role") != "moderator-1" || !strings.Contains(str(entry, "reason"), "spam") {
		t.Fatalf("log entry = %v", entry)
	}
	author.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("4", "4")+`,"body":"x"}`, http.StatusUnauthorized)
	mod.do(http.MethodPost, "/v1/moderator/suspensions", `{`+tgt+`,"reason":"again"}`, http.StatusConflict)
	assertLogHasNoText(t, store, "acct", subjTester)
}

// TestModeratorCannotSuspendThemself guards the one account no moderator may
// suspend.
func TestModeratorCannotSuspendThemself(t *testing.T) {
	t.Parallel()
	e, _ := modEnv(t)
	mod := newClient(t, e, subjModerator)
	sid := newModerationSuggestion(t, mod)
	mod.do(http.MethodPost, "/v1/moderator/suspensions",
		`{"target":"suggestion/`+sid+`","rule":"spam","reason":"r"}`, http.StatusConflict)
}
