package data

import (
	"slices"
	"strings"
)

// BillSnapshots returns the snapshots of one bill's items in the bill's newest
// batch, ordered by item kind then id (byte order of "kind/id"). A kind other
// than "" keeps only items of that kind. Adapters that hold every snapshot
// share it, so they list a bill the same way.
func BillSnapshots(all []CountSnapshot, bill string, kind ItemKind) []CountSnapshot {
	var newest CountSnapshot
	for _, s := range all {
		if s.Bill == bill && s.Batch.After(newest.Batch) {
			newest = s
		}
	}
	out := []CountSnapshot{}
	for _, s := range all {
		if s.Bill == bill && s.Batch.Equal(newest.Batch) && (kind == "" || s.Item.Kind == kind) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b CountSnapshot) int { return strings.Compare(a.Item.String(), b.Item.String()) })
	return out
}
