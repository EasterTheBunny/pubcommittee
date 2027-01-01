package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed values for the ModActions suite.
const (
	modMinutesSecond = 5
	modMinutesThird  = 3
	modMinutesLast   = 9
	modLimit         = 2
	modKeyVersion    = 1
)

func modActorKey() data.Keyed { return data.Keyed{Version: modKeyVersion, Hex: "m1"} }
func modOtherKey() data.Keyed { return data.Keyed{Version: modKeyVersion, Hex: "m2"} }
func modBaseTime() time.Time  { return time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC) }

func modAct(id string, actor data.Keyed, k write.ModActionKind, mins int) write.ModAction {
	return write.ModAction{
		ID: id, ActorKey: actor, Kind: k, Target: "comment/c1", Rule: "spam",
		At: modBaseTime().Add(time.Duration(mins) * time.Minute),
	}
}

// ModActions runs the ModActions suite: record and get, conflicts, validation, marking undone, and the
// newest-first list of one actor. factory returns a fresh, empty adapter for each case.
func ModActions(t *testing.T, factory func(t *testing.T) write.ModActions) {
	t.Helper()
	t.Run("record get and conflict", func(t *testing.T) { t.Parallel(); modRecordGet(t, factory(t)) })
	t.Run("validation", func(t *testing.T) { t.Parallel(); modValidation(t, factory(t)) })
	t.Run("mark undone once", func(t *testing.T) { t.Parallel(); modUndone(t, factory(t)) })
	t.Run("list is the actor's own, newest first, limited", func(t *testing.T) {
		t.Parallel()
		modList(t, factory(t))
	})
}

func modRecordGet(t *testing.T, s write.ModActions) {
	t.Helper()
	ctx := context.Background()
	a := modAct("a1", modActorKey(), write.ModRemoval, 0)
	if err := s.Record(ctx, a); err != nil {
		t.Fatalf("record: %v", err)
	}
	got, err := s.Get(ctx, "a1")
	if err != nil || got.ID != "a1" || got.Kind != write.ModRemoval || !got.At.Equal(a.At) || !got.UndoneAt.IsZero() {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if err := s.Record(ctx, a); !errors.Is(err, data.ErrConflict) {
		t.Errorf("duplicate id: %v, want ErrConflict", err)
	}
	if _, err := s.Get(ctx, "missing"); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("missing: %v, want ErrNotFound", err)
	}
}

func modValidation(t *testing.T, s write.ModActions) {
	t.Helper()
	ctx := context.Background()
	bad := modAct("a1", modActorKey(), write.ModActionKind("bogus"), 0)
	if err := s.Record(ctx, bad); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("unknown kind: %v, want ErrInvalid", err)
	}
	if err := s.Record(ctx, modAct("a2", data.Keyed{}, write.ModRemoval, 0)); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("no actor: %v, want ErrInvalid", err)
	}
}

func modUndone(t *testing.T, s write.ModActions) {
	t.Helper()
	ctx := context.Background()
	if err := s.Record(ctx, modAct("a1", modActorKey(), write.ModSuspension, 0)); err != nil {
		t.Fatal(err)
	}
	at := modBaseTime().Add(time.Hour)
	if err := s.MarkUndone(ctx, "a1", at); err != nil {
		t.Fatalf("mark undone: %v", err)
	}
	if got, _ := s.Get(ctx, "a1"); !got.UndoneAt.Equal(at) {
		t.Errorf("UndoneAt = %v, want %v", got.UndoneAt, at)
	}
	if err := s.MarkUndone(ctx, "a1", at); !errors.Is(err, data.ErrConflict) {
		t.Errorf("second undo: %v, want ErrConflict", err)
	}
	if err := s.MarkUndone(ctx, "missing", at); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("missing: %v, want ErrNotFound", err)
	}
}

func modList(t *testing.T, s write.ModActions) {
	t.Helper()
	ctx := context.Background()
	for _, a := range []write.ModAction{
		modAct("a1", modActorKey(), write.ModRemoval, 0),
		modAct("a2", modActorKey(), write.ModDismissal, modMinutesSecond),
		modAct("a3", modOtherKey(), write.ModRemoval, modMinutesThird),
		modAct("a4", modActorKey(), write.ModSuspension, modMinutesLast),
	} {
		if err := s.Record(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	modWantIDs(t, s, modActorKey(), 0, "a4", "a2", "a1")
	modWantIDs(t, s, modActorKey(), modLimit, "a4", "a2")
	modWantIDs(t, s, data.Keyed{Version: modKeyVersion, Hex: "zz"}, 0)
}

// modWantIDs checks the ids ListByActor returns, in order.
func modWantIDs(t *testing.T, s write.ModActions, actor data.Keyed, limit int, want ...string) {
	t.Helper()
	got, err := s.ListByActor(context.Background(), actor, limit)
	if err != nil || len(got) != len(want) {
		t.Fatalf("list = %+v, %v; want %v", got, err, want)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("list[%d] = %s, want %s", i, got[i].ID, id)
		}
	}
}
