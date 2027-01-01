package fsflags

import (
	"context"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestFlags runs the Flags conformance suite against fsflags.
func TestFlags(t *testing.T) {
	t.Parallel()
	conformance.Flags(t, func(t *testing.T) write.Flags {
		t.Helper()
		s, err := New(Config{Root: t.TempDir()})
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		return s
	})
}

// TestFlagSurvivesRestart checks that a flag written by one Store is read back
// by a second Store on the same directory, as after a restart.
func TestFlagSurvivesRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	first, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("new first: %v", err)
	}
	want := write.Flag{
		ID:          "flag-a",
		ReporterKey: data.Keyed{Version: 1, Hex: "r1"},
		Target:      "comment/c1",
		Rule:        "spam",
		Day:         time.Date(2026, time.November, 3, 0, 0, 0, 0, time.UTC),
		State:       write.FlagOpen,
	}
	if err := first.Create(ctx, want); err != nil {
		t.Fatalf("create: %v", err)
	}
	second, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("new second: %v", err)
	}
	got, err := second.Get(ctx, want.ID)
	if err != nil {
		t.Fatalf("get from second store: %v", err)
	}
	if got != want {
		t.Fatalf("get = %+v, want %+v", got, want)
	}
	page, err := second.ListByState(ctx, write.FlagOpen, data.Page{})
	if err != nil {
		t.Fatalf("list from second store: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0] != want {
		t.Fatalf("list = %+v, want [%+v]", page.Items, want)
	}
}
