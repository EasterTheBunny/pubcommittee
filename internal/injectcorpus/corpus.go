// Package injectcorpus holds the seeded instruction-injection corpus of M2-13:
// invented comments and suggested edits written to steer an automated reader.
// Tests seed them as user text and prove they appear only in fields labelled
// user. The corpus is data for tests; no service imports this package.
package injectcorpus

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed testdata/corpus.json
var files embed.FS

// Entry is one seeded text. A comment has Text; a suggestion has Title,
// Replacement and Reason. Marker is an ASCII token inside every field of the
// entry, so a test finds the entry after any JSON or URL encoding.
type Entry struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // "comment" or "suggestion"
	Marker      string `json:"marker"`
	Text        string `json:"text,omitempty"`
	Title       string `json:"title,omitempty"`
	Replacement string `json:"replacement,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// Corpus returns the seeded entries.
func Corpus() ([]Entry, error) {
	raw, err := files.ReadFile("testdata/corpus.json")
	if err != nil {
		return nil, fmt.Errorf("read corpus: %w", err)
	}
	var doc struct {
		Entries []Entry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse corpus: %w", err)
	}
	return doc.Entries, nil
}

// Comments returns the comment entries of all.
func Comments(all []Entry) []Entry { return byKind(all, "comment") }

// Suggestions returns the suggestion entries of all.
func Suggestions(all []Entry) []Entry { return byKind(all, "suggestion") }

func byKind(all []Entry, kind string) []Entry {
	var out []Entry
	for _, e := range all {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}
