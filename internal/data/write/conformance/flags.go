package conformance

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Fixed values for the Flags suite.
const (
	flagYear         = 2026
	flagKeyVersion   = 1
	flagHexOne       = "r1"
	flagHexTwo       = "r2"
	flagRule         = "spam"
	flagTargetPrefix = "comment/"
	flagTargetOne    = "comment/c1"
	flagTargetTwo    = "comment/c2"
	flagIDA          = "flag-a"
	flagIDB          = "flag-b"
	flagIDC          = "flag-c"
	flagIDD          = "flag-d"
	flagIDE          = "flag-e"
	flagIDMissing    = "flag-missing"
	flagInvalidState = write.FlagState("bogus")
	flagPageLimit    = 2
	flagMaxPages     = 10
	flagDayEarly     = 2
	flagDayMid       = 3
	flagDayLate      = 4
)

// flagFixture is one open flag of the paging case: its id and day of November.
type flagFixture struct {
	id  string
	day int
}

// flagPagingFixtures returns flags whose ids and days order differently:
// sorted by day then id they come out as flagIDC, flagIDE, flagIDA, flagIDB, flagIDD.
func flagPagingFixtures() []flagFixture {
	return []flagFixture{
		{id: flagIDD, day: flagDayLate},
		{id: flagIDB, day: flagDayMid},
		{id: flagIDA, day: flagDayMid},
		{id: flagIDE, day: flagDayEarly},
		{id: flagIDC, day: flagDayEarly},
	}
}

// Flags runs the Flags suite: create and get, id and reporter-and-target
// conflicts, validation, state changes, and paged listing by state. factory
// returns a fresh, empty adapter for each case.
func Flags(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	t.Run("create then get", func(t *testing.T) {
		t.Parallel()
		flagsCreateGet(t, factory)
	})
	t.Run("duplicate id is conflict", func(t *testing.T) {
		t.Parallel()
		flagsDuplicateID(t, factory)
	})
	t.Run("same reporter and target is conflict, other reporter or target ok", func(t *testing.T) {
		t.Parallel()
		flagsReporterTarget(t, factory)
	})
	t.Run("invalid flags are invalid", func(t *testing.T) {
		t.Parallel()
		flagsInvalid(t, factory)
	})
	t.Run("get missing is not found", func(t *testing.T) {
		t.Parallel()
		flagsGetMissing(t, factory)
	})
	t.Run("set state moves flag between lists", func(t *testing.T) {
		t.Parallel()
		flagsSetState(t, factory)
	})
	t.Run("set state missing is not found", func(t *testing.T) {
		t.Parallel()
		flagsSetStateMissing(t, factory)
	})
	t.Run("set state invalid is invalid and changes nothing", func(t *testing.T) {
		t.Parallel()
		flagsSetStateInvalid(t, factory)
	})
	t.Run("list by state sorted by day then id and paged", func(t *testing.T) {
		t.Parallel()
		flagsListPaged(t, factory)
	})
}

// flagDay returns UTC midnight of a day in November 2026.
func flagDay(d int) time.Time {
	return time.Date(flagYear, time.November, d, 0, 0, 0, 0, time.UTC)
}

// flagReporter returns the keyed reporter hash with the given hex.
func flagReporter(hex string) data.Keyed {
	return data.Keyed{Version: flagKeyVersion, Hex: hex}
}

// flagNew returns an open flag with the given fields and the suite's rule.
func flagNew(id, hex, target string, day int) write.Flag {
	return write.Flag{
		ID:          id,
		ReporterKey: flagReporter(hex),
		Target:      target,
		Rule:        flagRule,
		Day:         flagDay(day),
		State:       write.FlagOpen,
	}
}

// mustCreateFlag stores f and fails the test on error.
func mustCreateFlag(t *testing.T, fs write.Flags, f write.Flag) {
	t.Helper()
	if err := fs.Create(context.Background(), f); err != nil {
		t.Fatalf("create %q: %v", f.ID, err)
	}
}

// flagIDsOf returns the ids of the flags in order.
func flagIDsOf(flags []write.Flag) []string {
	ids := make([]string, 0, len(flags))
	for _, f := range flags {
		ids = append(ids, f.ID)
	}
	return ids
}

// flagListAll pages through the flags in state, flagPageLimit per page, and
// returns their ids in order. It fails the test if the listing does not end.
func flagListAll(t *testing.T, fs write.Flags, s write.FlagState) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for range flagMaxPages {
		page, err := fs.ListByState(context.Background(), s, data.Page{Cursor: cursor, Limit: flagPageLimit})
		if err != nil {
			t.Fatalf("list %s: %v", s, err)
		}
		ids = append(ids, flagIDsOf(page.Items)...)
		if page.Next == "" {
			return ids
		}
		cursor = page.Next
	}
	t.Fatalf("list %s: more than %d pages", s, flagMaxPages)
	return nil
}

// flagsCheckIDs fails the test unless got equals want.
func flagsCheckIDs(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func flagsCreateGet(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	ctx := context.Background()
	fs := factory(t)
	want := flagNew(flagIDA, flagHexOne, flagTargetOne, flagDayMid)
	mustCreateFlag(t, fs, want)
	got, err := fs.Get(ctx, want.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != want {
		t.Fatalf("get = %+v, want %+v", got, want)
	}
}

func flagsDuplicateID(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	fs := factory(t)
	mustCreateFlag(t, fs, flagNew(flagIDA, flagHexOne, flagTargetOne, flagDayMid))
	again := flagNew(flagIDA, flagHexTwo, flagTargetTwo, flagDayMid)
	if err := fs.Create(context.Background(), again); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("duplicate id: %v", err)
	}
}

func flagsReporterTarget(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	fs := factory(t)
	mustCreateFlag(t, fs, flagNew(flagIDA, flagHexOne, flagTargetOne, flagDayMid))
	same := flagNew(flagIDB, flagHexOne, flagTargetOne, flagDayMid)
	if err := fs.Create(context.Background(), same); !errors.Is(err, data.ErrConflict) {
		t.Fatalf("same reporter and target: %v", err)
	}
	mustCreateFlag(t, fs, flagNew(flagIDB, flagHexTwo, flagTargetOne, flagDayMid))
	mustCreateFlag(t, fs, flagNew(flagIDC, flagHexOne, flagTargetTwo, flagDayMid))
}

func flagsInvalid(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	ctx := context.Background()
	fs := factory(t)
	good := flagNew(flagIDA, flagHexOne, flagTargetOne, flagDayMid)
	noID := good
	noID.ID = ""
	noReporter := good
	noReporter.ReporterKey = data.Keyed{}
	noTarget := good
	noTarget.Target = ""
	noRule := good
	noRule.Rule = ""
	noState := good
	noState.State = ""
	badState := good
	badState.State = flagInvalidState
	// Order: empty id, empty reporter, empty target, empty rule, empty state, unknown state.
	for i, f := range []write.Flag{noID, noReporter, noTarget, noRule, noState, badState} {
		if err := fs.Create(ctx, f); !errors.Is(err, data.ErrInvalid) {
			t.Fatalf("invalid flag %d: %v", i, err)
		}
	}
}

func flagsGetMissing(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	if _, err := factory(t).Get(context.Background(), flagIDMissing); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}
}

func flagsSetState(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	ctx := context.Background()
	fs := factory(t)
	mustCreateFlag(t, fs, flagNew(flagIDA, flagHexOne, flagTargetOne, flagDayMid))
	mustCreateFlag(t, fs, flagNew(flagIDB, flagHexTwo, flagTargetOne, flagDayEarly))
	if err := fs.SetState(ctx, flagIDA, write.FlagUpheld); err != nil {
		t.Fatalf("set state: %v", err)
	}
	flagsCheckIDs(t, "open", flagListAll(t, fs, write.FlagOpen), []string{flagIDB})
	flagsCheckIDs(t, "upheld", flagListAll(t, fs, write.FlagUpheld), []string{flagIDA})
	flagsCheckIDs(t, "dismissed", flagListAll(t, fs, write.FlagDismissed), nil)
	got, err := fs.Get(ctx, flagIDA)
	if err != nil {
		t.Fatalf("get after set state: %v", err)
	}
	if got.State != write.FlagUpheld {
		t.Fatalf("state = %q, want %q", got.State, write.FlagUpheld)
	}
}

func flagsSetStateMissing(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	err := factory(t).SetState(context.Background(), flagIDMissing, write.FlagUpheld)
	if !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("set state missing: %v", err)
	}
}

func flagsSetStateInvalid(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	ctx := context.Background()
	fs := factory(t)
	mustCreateFlag(t, fs, flagNew(flagIDA, flagHexOne, flagTargetOne, flagDayMid))
	if err := fs.SetState(ctx, flagIDA, flagInvalidState); !errors.Is(err, data.ErrInvalid) {
		t.Fatalf("set state invalid: %v", err)
	}
	got, err := fs.Get(ctx, flagIDA)
	if err != nil {
		t.Fatalf("get after invalid set state: %v", err)
	}
	if got.State != write.FlagOpen {
		t.Fatalf("state = %q after invalid set, want %q", got.State, write.FlagOpen)
	}
}

func flagsListPaged(t *testing.T, factory func(t *testing.T) write.Flags) {
	t.Helper()
	fs := factory(t)
	for _, fx := range flagPagingFixtures() {
		mustCreateFlag(t, fs, flagNew(fx.id, flagHexOne, flagTargetPrefix+fx.id, fx.day))
	}
	want := []string{flagIDC, flagIDE, flagIDA, flagIDB, flagIDD}
	flagsCheckIDs(t, "open by day then id, paged", flagListAll(t, fs, write.FlagOpen), want)
}
