package firestore

import (
	"errors"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// The write ports are asserted here: read-api links this package and must not link package write.
var (
	_ write.ReviewItems   = (*Store)(nil)
	_ write.SnapshotStore = (*Store)(nil)
)

// TestReview runs the review conformance suite against the emulator.
func TestReview(t *testing.T) {
	t.Parallel()
	conformance.Review(t, func(t *testing.T) (data.ReviewReader, write.ReviewItems) {
		t.Helper()
		s := newStore(t)
		return s, s
	})
}

// TestSnapshots runs the snapshot conformance suite against the emulator.
func TestSnapshots(t *testing.T) {
	t.Parallel()
	conformance.Snapshots(t, func(t *testing.T) (data.Snapshots, write.SnapshotStore) {
		t.Helper()
		s := newStore(t)
		return s, s
	})
}

// seedReview stores two suggestions (s-b, then s-a, with a steward action on s-a) and one thread with one comment.
func seedReview(t *testing.T, s *Store) {
	t.Helper()
	ctx := t.Context()
	anchor := data.Anchor{Version: data.VersionRef{Bill: bill(3), Version: "ih"}, Section: []string{"1"}, From: 1, To: 1}
	day := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	key := data.Keyed{Version: 1, Hex: "aa"}
	for _, id := range []string{"s-b", "s-a"} {
		sg := data.Suggestion{ID: id, Anchor: anchor, Replacement: "x", AuthorKey: key, Day: day}
		if err := s.CreateSuggestion(ctx, sg); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	th := data.Thread{ID: "t-1", Anchor: anchor, AuthorKey: key, Day: day}
	root := data.Comment{ID: "c-1", ThreadID: "t-1", AuthorKey: key, Body: "hi", Day: day}
	if err := s.CreateThread(ctx, th, root); err != nil {
		t.Fatalf("create thread: %v", err)
	}
	act := data.StewardAction{Kind: data.StewardActWellFormed, Day: day}
	if err := s.NoteStewardAction(ctx, "s-a", act); err != nil {
		t.Fatalf("note: %v", err)
	}
}

// noErr fails the test if err is set.
func noErr(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// TestAllSuggestionsAndComments checks the notify job's scan returns every
// suggestion and comment by id, with the steward actions of each suggestion.
func TestAllSuggestionsAndComments(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	got, err := s.AllSuggestions(ctx)
	noErr(t, "all suggestions of an empty store", err)
	if len(got) != 0 {
		t.Fatalf("empty store: %v", got)
	}
	seedReview(t, s)
	all, err := s.AllSuggestions(ctx)
	noErr(t, "all suggestions", err)
	if len(all) != 2 || all[0].ID != "s-a" || all[1].ID != "s-b" {
		t.Fatalf("AllSuggestions = %+v", all)
	}
	if len(all[0].StewardActions) != 1 || all[0].StewardActions[0].Kind != data.StewardActWellFormed {
		t.Errorf("steward actions = %+v", all[0].StewardActions)
	}
	cs, err := s.AllComments(ctx)
	noErr(t, "all comments", err)
	if len(cs) != 1 || cs[0].ID != "c-1" {
		t.Fatalf("AllComments = %+v", cs)
	}
}

// TestLogEntryMissingAndNoNote checks GetLogEntry and SetNoteRemoved against the
// emulator: a missing entry is ErrNotFound, and an entry without a note is ErrInvalid.
func TestLogEntryMissingAndNoNote(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.GetLogEntry(ctx, "nope"); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("get missing: %v, want ErrNotFound", err)
	}
	if err := s.SetNoteRemoved(ctx, "nope", true); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("set note removed on missing: %v, want ErrNotFound", err)
	}
	at := time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)
	if err := s.Record(ctx, data.LogEntry{ID: "plain", At: at, Kind: "k"}); err != nil {
		t.Fatalf("record plain: %v", err)
	}
	if err := s.SetNoteRemoved(ctx, "plain", true); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("set note removed without a note: %v, want ErrInvalid", err)
	}
}

// TestLogEntryNoteRemoved checks that removing and restoring a steward note
// keeps the entry's place and sequence in the log (untested since M2-25).
func TestLogEntryNoteRemoved(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := t.Context()
	at := time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC)
	noErr(t, "record plain", s.Record(ctx, data.LogEntry{ID: "plain", At: at, Kind: "k"}))
	noErr(t, "record noted", s.Record(ctx, data.LogEntry{ID: "noted", At: at, Kind: "steward-note", Note: "a note"}))
	before, err := s.GetLogEntry(ctx, "noted")
	noErr(t, "get noted", err)
	if before.Note != "a note" || before.NoteRemoved || before.Seq == 0 {
		t.Fatalf("get noted = %+v", before)
	}
	noErr(t, "remove note", s.SetNoteRemoved(ctx, "noted", true))
	after, err := s.GetLogEntry(ctx, "noted")
	noErr(t, "get after remove", err)
	if !after.NoteRemoved || after.Seq != before.Seq {
		t.Fatalf("after remove = %+v; want removed, seq %d", after, before.Seq)
	}
	page, err := s.ListLog(ctx, data.Page{})
	noErr(t, "list log", err)
	if len(page.Items) != 2 || page.Items[0].ID != "noted" || page.Items[1].ID != "plain" {
		t.Errorf("log order after remove = %+v", page.Items)
	}
	noErr(t, "restore note", s.SetNoteRemoved(ctx, "noted", false))
	again, err := s.GetLogEntry(ctx, "noted")
	noErr(t, "get after restore", err)
	if again.NoteRemoved {
		t.Errorf("after restore = %+v", again)
	}
}
