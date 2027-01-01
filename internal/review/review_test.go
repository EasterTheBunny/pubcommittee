package review_test

import (
	"context"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

func TestStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bill := data.BillRef{Jurisdiction: "us", Session: "119", Type: "hr", Number: 1234}
	store := memory.New()
	if err := store.PutComparison(ctx, staleComparison(bill)); err != nil {
		t.Fatalf("PutComparison: %v", err)
	}
	anchor := func(version string, section []string, from, to int) data.Anchor {
		return data.Anchor{
			Version: data.VersionRef{Bill: bill, Version: version},
			Section: section,
			From:    from,
			To:      to,
		}
	}
	s1 := []string{"s1"}
	cases := []struct {
		name   string
		comps  data.ComparisonReader
		anchor data.Anchor
		latest string
		want   bool
	}{
		{name: "unchanged line", comps: store, anchor: anchor("ih", s1, 1, 1), latest: "rh", want: false},
		{name: "unchanged and changed lines", comps: store, anchor: anchor("ih", s1, 1, 2), latest: "rh", want: true},
		{name: "removed line", comps: store, anchor: anchor("ih", s1, 3, 3), latest: "rh", want: true},
		{name: "moved line", comps: store, anchor: anchor("ih", s1, 4, 4), latest: "rh", want: false},
		{name: "changed line on latest", comps: store, anchor: anchor("rh", s1, 2, 2), latest: "rh", want: false},
		{name: "no stored comparison", comps: store, anchor: anchor("ih", s1, 2, 2), latest: "eh", want: false},
		{name: "section not covered", comps: store, anchor: anchor("ih", []string{"s9"}, 1, 1), latest: "rh", want: false},
		{name: "nil store", comps: nil, anchor: anchor("ih", s1, 2, 2), latest: "rh", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := review.Stale(ctx, tc.comps, tc.anchor, tc.latest, "m/1")
			if err != nil {
				t.Fatalf("Stale: unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("Stale = %t, want %t", got, tc.want)
			}
		})
	}
}

// staleComparison returns a comparison of ih to rh with one section s1 of
// four old lines: 1 unchanged, 2 changed, 3 removed, 4 moved to line 5.
func staleComparison(bill data.BillRef) data.Comparison {
	return data.Comparison{
		Ref: data.ComparisonRef{
			Bill: bill, From: "ih", To: "rh", Method: "m/1",
		},
		FromSHA256:   "00",
		ToSHA256:     "01",
		LineCountOld: 4,
		LineCountNew: 5,
		Sections: []data.SectionComparison{{
			Path:    []string{"s1"},
			NewPath: []string{"s1"},
			Status:  data.SectionChanged,
			Lines: []data.LineMapping{
				{N: 1, Class: data.LineUnchanged, New: &data.LineLoc{Section: []string{"s1"}, N: 1}},
				{N: 2, Class: data.LineChanged, New: &data.LineLoc{Section: []string{"s1"}, N: 2}},
				{N: 3, Class: data.LineRemoved},
				{N: 4, Class: data.LineMoved, New: &data.LineLoc{Section: []string{"s1"}, N: 5}},
			},
			Changes: []data.ComparisonChange{
				{
					Kind: data.ChangeModified, BeforeSection: []string{"s1"}, BeforeFrom: 2, BeforeTo: 2,
					AfterSection: []string{"s1"}, AfterFrom: 2, AfterTo: 2,
				},
				{Kind: data.ChangeRemoved, BeforeSection: []string{"s1"}, BeforeFrom: 3, BeforeTo: 3},
			},
		}},
		Meta: data.Meta{
			Version:      1,
			AsOf:         time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			Provenance:   data.ProvenanceAuto,
			ContentClass: data.ContentPlatform,
		},
	}
}
