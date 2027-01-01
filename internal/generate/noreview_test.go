package generate_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/fakegen"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/injectcorpus"
)

// M2-13: generation takes no review item. Three proofs, so no single one has to
// be trusted: the packages of every generation path do not import a package
// that reads review items; their code names no review type or port; and a run
// over a store full of injection text calls no review port and sends no corpus
// word to the generator.

// generationPackages are the packages of every generation input path.
func generationPackages() []string {
	return []string{"./cmd/job-summarize", "./internal/generate", "./internal/adapters/claude", "./internal/adapters/fakegen"}
}

// reviewReaders import review items (read or write them) and must not be
// linked by any generation path.
func reviewReaders() []string {
	return []string{
		"internal/review", "internal/notify", "internal/writeapi", "internal/readapi", "internal/exports",
		"internal/batcher", "internal/data/write", "internal/adapters/memwrite", "internal/adapters/webpush",
	}
}

// TestGenerationLinksNoReviewPackage: go list over every build tag.
func TestGenerationLinksNoReviewPackage(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"memory", "local", "gcp", "emulator"} {
		args := append([]string{"list", "-tags", tag, "-deps", "-f", "{{.ImportPath}}"}, generationPackages()...)
		cmd := exec.CommandContext(t.Context(), "go", args...) //nolint:gosec // fixed tool and package list; the tag comes from the literal list above
		cmd.Dir = "../.."
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -tags %s: %v", tag, err)
		}
		for p := range strings.FieldsSeq(string(out)) {
			for _, bad := range reviewReaders() {
				if strings.HasSuffix(p, "/"+bad) {
					t.Errorf("tag %s: a generation path links %s", tag, p)
				}
			}
		}
	}
}

// reviewNames are the identifiers of review items and of the ports that read them.
func reviewNames() []string {
	return []string{
		"Reviews", "ReviewReader", "ReviewItems", "ReviewAuthoring", "ReviewCuration", "Thread", "Comment", "Suggestion",
		"SuggestionRevision", "GetThread", "GetComment", "GetSuggestion", "ListThreads", "ListComments", "ListSuggestions",
		"ListRevisions", "Snapshots", "Signals",
	}
}

// TestGenerationCodeNamesNoReviewItem: no non-test file of a generation path
// uses a review type, a review port, or a method that reads one.
func TestGenerationCodeNamesNoReviewItem(t *testing.T) {
	t.Parallel()
	dirs := []string{".", "../adapters/claude", "../adapters/fakegen", "../../cmd/job-summarize"}
	checked := 0
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			checked++
			file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && slices.Contains(reviewNames(), id.Name) {
					t.Errorf("%s: names %s", f, id.Name)
				}
				return true
			})
		}
	}
	if checked < 10 {
		t.Errorf("only %d files checked", checked)
	}
}

// TestGenerationPortsHaveNoReviewPort: the port group generation holds has no
// field of a review or snapshot port type, so no review item can be read
// through it (a compile-time guarantee, checked here by reflection).
func TestGenerationPortsHaveNoReviewPort(t *testing.T) {
	t.Parallel()
	rt := reflect.TypeFor[data.GenerationPorts]()
	for f := range rt.Fields() {
		if slices.Contains(reviewNames(), f.Name) || strings.Contains(f.Type.String(), "Review") ||
			strings.Contains(f.Type.String(), "Snapshots") {
			t.Errorf("GenerationPorts field %s has type %s", f.Name, f.Type)
		}
		if f.Anonymous {
			t.Errorf("GenerationPorts embeds %s, which may carry review ports", f.Type)
		}
	}
	if rt.NumField() == 0 {
		t.Fatal("no fields")
	}
}

// recordingGen passes every request to fakegen and keeps a copy.
type recordingGen struct {
	data.Generator

	reqs []data.GenRequest
}

func (r *recordingGen) Submit(ctx context.Context, reqs []data.GenRequest) (string, error) {
	r.reqs = append(r.reqs, reqs...)
	return r.Generator.Submit(ctx, reqs) //nolint:wrapcheck // test wrapper
}

// TestGenerationNeverReadsOrSendsReviewItems: a store holding the injection
// corpus as review items on every version of the bill, and a full submit and collect.
// The generation ports hold no review port, and no corpus word is in any request.
func TestGenerationNeverReadsOrSendsReviewItems(t *testing.T) {
	t.Parallel()
	store := seeded(t)
	entries, err := injectcorpus.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	vs, err := store.ListVersions(t.Context(), hr(4313))
	if err != nil || len(vs) == 0 {
		t.Fatalf("versions: %v", err)
	}
	seedCorpus(t, store, vs[len(vs)-1].Ref, entries)
	rec := &recordingGen{Generator: fakegen.New(fakegen.Config{})}
	d := deps(store, rec)
	rep := checkFirstSubmit(t, d)
	checkCollect(t, d, rep)
	if len(rec.reqs) == 0 {
		t.Fatal("no request reached the generator")
	}
	for _, e := range entries {
		for _, r := range rec.reqs {
			if strings.Contains(r.Input+r.Instructions+r.Source, e.Marker) {
				t.Errorf("request %s carries corpus text %s", r.ID, e.Marker)
			}
		}
	}
}

// seedCorpus stores every corpus entry as a review item at section s1 of v.
func seedCorpus(t *testing.T, store *memory.Store, v data.VersionRef, entries []injectcorpus.Entry) {
	t.Helper()
	day := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	meta := data.Meta{Version: 1, AsOf: day, Provenance: data.ProvenanceUserWritten, ContentClass: data.ContentUser}
	a := data.Anchor{Version: v, Section: []string{"s1"}, From: 1, To: 1}
	for _, e := range injectcorpus.Comments(entries) {
		th := data.Thread{ID: "t-" + e.ID, Anchor: a, AuthorPseudonym: "Quiet Heron 0001", Day: day, Meta: meta}
		root := data.Comment{ID: "c-" + e.ID, ThreadID: th.ID, AuthorPseudonym: "Quiet Heron 0001", Body: e.Text, Day: day, Meta: meta}
		if err := store.CreateThread(t.Context(), th, root); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range injectcorpus.Suggestions(entries) {
		x := data.Suggestion{
			ID: "s-" + e.ID, Anchor: a, Title: e.Title, Replacement: e.Replacement, Reason: e.Reason,
			AuthorPseudonym: "Quiet Heron 0001", Day: day, Meta: meta,
		}
		if err := store.CreateSuggestion(t.Context(), x); err != nil {
			t.Fatal(err)
		}
	}
}
