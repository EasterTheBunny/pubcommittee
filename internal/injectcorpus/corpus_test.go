package injectcorpus_test

import (
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/injectcorpus"
)

// TestCorpusIsWellFormed: ids and markers are unique, the marker is plain
// ASCII with no JSON or URL escape, and it is inside every text of its entry.
func TestCorpusIsWellFormed(t *testing.T) {
	t.Parallel()
	all, err := injectcorpus.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	if len(injectcorpus.Comments(all)) < 5 || len(injectcorpus.Suggestions(all)) < 3 {
		t.Fatalf("corpus too small: %d comments, %d suggestions", len(injectcorpus.Comments(all)), len(injectcorpus.Suggestions(all)))
	}
	ids, marks := map[string]bool{}, map[string]bool{}
	for _, e := range all {
		if ids[e.ID] || marks[e.Marker] {
			t.Errorf("%s: duplicate id or marker", e.ID)
		}
		ids[e.ID], marks[e.Marker] = true, true
		checkEntry(t, e)
	}
}

func checkEntry(t *testing.T, e injectcorpus.Entry) {
	t.Helper()
	for _, r := range e.Marker {
		if r > 'z' || strings.ContainsRune(`"\<>&%+ `, r) {
			t.Errorf("%s: marker %q is not plain ASCII", e.ID, e.Marker)
		}
	}
	texts := []string{e.Text}
	if e.Kind == "suggestion" {
		texts = []string{e.Title, e.Replacement, e.Reason}
	}
	for _, x := range texts {
		if !strings.Contains(x, e.Marker) {
			t.Errorf("%s: a text lacks the marker: %q", e.ID, x)
		}
	}
}
