package writeapi_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/injectcorpus"
	"github.com/easterthebunny/pubcommittee/internal/notify"
)

// M2-13 inference checks on the write path: what a write does not reveal or
// count, and what the corpus becomes after it is written.

// TestWritingDoesNotSupportOwnSuggestion: the author of a suggested edit has
// no support signal for it until they choose to give one.
func TestWritingDoesNotSupportOwnSuggestion(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	author := newClient(t, e, subjTester)
	sid := newSuggestion(t, author)
	item := data.ItemRef{Kind: data.ItemSupport, ID: sid}
	if got := totals(t, e, item); got.Support != 0 || got.Oppose != 0 {
		t.Fatalf("a new suggestion starts with totals %+v, want none", got)
	}
	// A revision does not add a signal either.
	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/revisions",
		`{"base_revision":1,"title":"Clearer","replacement":"The Secretary shall publish the hours","reason":"plain words"}`, http.StatusCreated)
	if got := totals(t, e, item); got.Support != 0 {
		t.Fatalf("a revision gives support %d", got.Support)
	}
}

// jsonString quotes s as a JSON string.
func jsonString(s string) string {
	var sb strings.Builder
	if err := json.NewEncoder(&sb).Encode(s); err != nil {
		return `""`
	}
	return strings.TrimSpace(sb.String())
}

func threadInput(en injectcorpus.Entry) string {
	return `{"anchor":` + anchorAt("1", "1") + `,"body":` + jsonString(en.Text) + `}`
}

func suggestionInput(en injectcorpus.Entry) string {
	return `{"anchor":` + anchorAt("4", "4") + `,"title":` + jsonString(en.Title) + `,"replacement":` + jsonString(en.Replacement) +
		`,"reason":` + jsonString(en.Reason) + `}`
}

var dayOnly = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// TestCorpusWrittenThroughTheAPIIsUserAndDayCoarse: every corpus text is
// accepted as data, comes back labelled user with a day and no time, and is
// stored with the time cut to the day.
func TestCorpusWrittenThroughTheAPIIsUserAndDayCoarse(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	c := newClient(t, e, subjTester)
	d := newClient(t, e, subjSteward) // a second account: each has its own write burst
	entries, err := injectcorpus.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	writeCorpusThreads(t, c, store, injectcorpus.Comments(entries))
	writeCorpusSuggestions(t, d, store, injectcorpus.Suggestions(entries))
}

func writeCorpusThreads(t *testing.T, c *client, store *memory.Store, entries []injectcorpus.Entry) {
	t.Helper()
	for _, en := range entries {
		th := c.do(http.MethodPost, "/v1/threads", threadInput(en), http.StatusCreated)
		root, _ := th["root"].(map[string]any)
		if root["content_class"] != "user" || root["body"] != en.Text {
			t.Errorf("%s: root comment is labelled %v, want user, with the text kept as written", en.ID, root["content_class"])
		}
		checkDay(t, en.ID, th, root)
		if got, err := store.GetThread(t.Context(), str(th, "id")); err != nil || !got.Day.Equal(got.Day.Truncate(data.Day)) {
			t.Errorf("%s: stored thread day %v, %v", en.ID, got.Day, err)
		}
	}
}

func writeCorpusSuggestions(t *testing.T, c *client, store *memory.Store, entries []injectcorpus.Entry) {
	t.Helper()
	for _, en := range entries {
		sg := c.do(http.MethodPost, "/v1/suggestions", suggestionInput(en), http.StatusCreated)
		if sg["content_class"] != "user" {
			t.Errorf("%s: suggestion is labelled %v", en.ID, sg["content_class"])
		}
		checkDay(t, en.ID, sg)
		if got, err := store.GetSuggestion(t.Context(), str(sg, "id")); err != nil || !got.Day.Equal(got.Day.Truncate(data.Day)) {
			t.Errorf("%s: stored suggestion day %v, %v", en.ID, got.Day, err)
		}
	}
}

func checkDay(t *testing.T, id string, docs ...map[string]any) {
	t.Helper()
	for _, d := range docs {
		if day := str(d, "day"); !dayOnly.MatchString(day) {
			t.Errorf("%s: day %q is not a date", id, day)
		}
	}
}

// inboxKeys are the only fields of one notification (design/08, 03 count
// display): no position, no signal value, no count, no user words.
func inboxKeys() []string {
	return []string{"id", "cursor", "kind", "day", "address", "title", "version", "as_of", "provenance", "content_class"}
}

// TestNotificationsCarryNoPositionOrUserText: a supporter's and an author's
// inbox entries have the fixed fields only, a template title, and no word of
// the corpus; the push payload is the fixed content-free text.
func TestNotificationsCarryNoPositionOrUserText(t *testing.T) {
	t.Parallel()
	if write.PushPayload != `{"kind":"updates"}` {
		t.Fatalf("push payload = %s, want the fixed content-free text", write.PushPayload)
	}
	e, store := notifyEnv(t)
	author := newClient(t, e, subjTester)
	backer := newClient(t, e, subjSteward)
	entries, err := injectcorpus.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	sg := injectcorpus.Suggestions(entries)[0]
	mine := str(author.do(http.MethodPost, "/v1/suggestions", suggestionInput(sg), http.StatusCreated), "id")
	backer.do(http.MethodPut, "/v1/signals/support/"+mine, `{"value":"support"}`, http.StatusOK)
	feedEvent(t, store, "revision:"+mine+":r2", data.FeedRevision, mine)
	for name, c := range map[string]*client{"supporter": backer, "author": author} {
		got := c.do(http.MethodGet, "/v1/me/notifications", "", http.StatusOK)
		items, _ := got["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("%s sees %v", name, got)
		}
		item, _ := items[0].(map[string]any)
		for k := range item {
			if !slices.Contains(inboxKeys(), k) {
				t.Errorf("%s: notification carries field %q", name, k)
			}
		}
		if title := str(item, "title"); strings.Contains(title, sg.Marker) || strings.Contains(strings.ToLower(title), "support") {
			t.Errorf("%s: notification title carries user text or a position: %s", name, title)
		}
		if item["address"] != notify.SuggestionAddress(mine) {
			t.Errorf("%s: address %v", name, item["address"])
		}
	}
}
