package readapi_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/contract"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/readapi"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
)

// TestSuggestionCarriesItsStewardHistory: a suggested edit serves the public log entries of its steward actions,
// oldest first, with the note labelled user; a removed note shows only that it was removed; a suggestion with no
// action carries none (M2-25). Every response matches the contract.
func TestSuggestionCarriesItsStewardHistory(t *testing.T) {
	t.Parallel()
	assertStewardHistory(t, stewardHistoryServer(t))
}

// stewardHistoryServer serves a suggestion with two steward actions (the second's note removed) and one with none.
func stewardHistoryServer(t *testing.T) *contract.Harness {
	t.Helper()
	ctx := t.Context()
	store := memory.New()
	if err := seed.Apply(ctx, store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	bill := data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 4127}
	day := time.Date(2026, time.November, reviewDay, 0, 0, 0, 0, time.UTC)
	meta := data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceUserWritten, ContentClass: data.ContentUser}
	key := data.Keyed{Version: 1, Hex: reviewAccountKey}
	for _, id := range []string{"s-acted", "s-quiet"} {
		x := data.Suggestion{
			ID: id, Anchor: data.Anchor{Version: data.VersionRef{Bill: bill, Version: "ih"}, Section: []string{"s4"}, From: 4, To: 4},
			Title: "title", Replacement: "new words", Reason: "because", AuthorPseudonym: "Quiet Heron 0001",
			AuthorKey: key, Day: day, Meta: meta,
		}
		if err := store.CreateSuggestion(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(id, reason, note string, removed bool, hours int) {
		e := data.LogEntry{
			ID: id, At: day.Add(time.Duration(hours) * time.Hour), Kind: "steward", Subject: "suggestion/s-acted",
			Reason: reason, ActorRole: "steward-1", Note: note, NoteRemoved: removed,
			Meta: data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceSource, ContentClass: data.ContentPlatform},
		}
		if err := store.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
		act := data.StewardAction{Kind: data.StewardActWellFormed, Day: day}
		if err := store.NoteStewardAction(ctx, "s-acted", act); err != nil {
			t.Fatal(err)
		}
	}
	entry("e1", "marked well formed", "reads as a full sentence", false, 1)
	entry("e2", "offered a wording fix to the author", "the Act defines Administrator", true, 2)
	if err := store.SetNoteRemoved(ctx, "e2", true); err != nil {
		t.Fatal(err)
	}
	// The author's decision (M2-26): a steward entry with no role id, which is not a steward action of the list.
	author := data.LogEntry{
		ID: "e3", At: day.Add(3 * time.Hour), Kind: "steward", Subject: "suggestion/s-acted",
		Reason: "the author rejected the wording fix",
		Meta:   data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceSource, ContentClass: data.ContentPlatform},
	}
	if err := store.Record(ctx, author); err != nil {
		t.Fatal(err)
	}
	h, err := readapi.Handler(readapi.New(store.PublicReadPorts()), readapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ch, err := contract.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

// stewardEntry is the part of a log entry the history test reads.
type stewardEntry struct {
	ID          string `json:"id"`
	Action      string `json:"action"`
	ActorRole   string `json:"actor_role"`
	ByAuthor    bool   `json:"by_author"`
	NoteRemoved bool   `json:"note_removed"`
	Note        *struct {
		Text  string `json:"text"`
		Class string `json:"content_class"`
	} `json:"note"`
}

func assertStewardHistory(t *testing.T, ch *contract.Harness) {
	t.Helper()
	var got struct {
		Actions []stewardEntry `json:"steward_actions"`
	}
	res := ch.MustGet(t, "/v1/suggestions/s-acted", nil)
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Actions) != 3 || got.Actions[0].ID != "e1" || got.Actions[1].ID != "e2" || got.Actions[2].ID != "e3" {
		t.Fatalf("history = %+v, want e1, e2, then e3", got.Actions)
	}
	if a := got.Actions[2]; !a.ByAuthor || a.ActorRole != "" || a.Action != "the author rejected the wording fix" {
		t.Fatalf("the author's decision = %+v", a)
	}
	assertNoteShown(t, got.Actions[0])
	assertNoteRemoved(t, got.Actions[1])
	if quiet := ch.MustGet(t, "/v1/suggestions/s-quiet", nil); hasKey(quiet.Body, "steward_actions") {
		t.Fatalf("a suggestion with no action carries history: %s", quiet.Body)
	}
	ch.MustGet(t, "/v1/bills/"+seed.TrackedBill+"/v/ih/suggestions", nil)
	ch.MustGet(t, "/v1/moderation-log", nil)
}

func assertNoteShown(t *testing.T, e stewardEntry) {
	t.Helper()
	if e.ActorRole != "steward-1" || e.Note == nil {
		t.Fatalf("entry = %+v", e)
	}
	if e.Note.Text != "reads as a full sentence" || e.Note.Class != "user" {
		t.Fatalf("note = %+v", e.Note)
	}
}

func assertNoteRemoved(t *testing.T, e stewardEntry) {
	t.Helper()
	if e.Note != nil || !e.NoteRemoved || e.Action != "offered a wording fix to the author" {
		t.Fatalf("a removed note is served: %+v", e)
	}
}

func hasKey(body []byte, key string) bool {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return false
	}
	_, ok := m[key]
	return ok
}
