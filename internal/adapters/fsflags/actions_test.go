package fsflags

import (
	"context"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestModActions runs the ModActions conformance suite against fsflags.
func TestModActions(t *testing.T) {
	t.Parallel()
	conformance.ModActions(t, func(t *testing.T) write.ModActions {
		t.Helper()
		s, err := NewActions(Config{Root: t.TempDir()})
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		return s
	})
}

// TestModActionSurvivesRestart checks that an action recorded by one Actions is
// read back by a second Actions on the same directory, as after a restart.
func TestModActionSurvivesRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	first, err := NewActions(Config{Root: root})
	if err != nil {
		t.Fatalf("new first: %v", err)
	}
	at := time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC)
	want := write.ModAction{
		ID:       "act-a",
		ActorKey: data.Keyed{Version: 1, Hex: "m1"},
		Kind:     write.ModSuspension,
		Target:   "thread/t1",
		Rule:     "harassment",
		At:       at,
	}
	if err := first.Record(ctx, want); err != nil {
		t.Fatalf("record: %v", err)
	}

	second, err := NewActions(Config{Root: root})
	if err != nil {
		t.Fatalf("new second: %v", err)
	}
	got, err := second.Get(ctx, "act-a")
	if err != nil {
		t.Fatalf("get after restart: %v", err)
	}
	if !sameAction(got, want) {
		t.Errorf("get after restart = %+v, want %+v", got, want)
	}
	list, err := second.ListByActor(ctx, want.ActorKey, 0)
	if err != nil || len(list) != 1 || list[0].ID != "act-a" {
		t.Errorf("list after restart = %+v, %v", list, err)
	}
}

// sameAction reports whether got carries the stored fields of want. The exact
// time is compared with Equal, since it is decoded from JSON.
func sameAction(got, want write.ModAction) bool {
	return got.ID == want.ID && got.Kind == want.Kind && got.Target == want.Target &&
		got.Rule == want.Rule && got.ActorKey == want.ActorKey && got.At.Equal(want.At)
}
