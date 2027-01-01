package writeapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// stewardRig is a suggested edit, its author, a steward, and a moderator.
type stewardRig struct {
	t       *testing.T
	store   *memory.Store
	author  *client
	steward *client
	mod     *client
	sid     string
}

func newStewardRig(t *testing.T) *stewardRig {
	t.Helper()
	e, store := modEnv(t)
	r := &stewardRig{
		t: t, store: store, author: newClient(t, e, subjTester),
		steward: newClient(t, e, subjSteward), mod: newClient(t, e, subjModerator),
	}
	r.sid = newModerationSuggestion(t, r.author)
	return r
}

func (r *stewardRig) act(body string) map[string]any {
	r.t.Helper()
	return r.steward.do(http.MethodPost, "/v1/steward/suggestions/"+r.sid+"/actions", body, http.StatusOK)
}

func noteText(m map[string]any) string {
	n, _ := m["note"].(map[string]any)
	return str(n, "text")
}

// TestStewardNoteIsOptionalAndShort: a note rides with the log entry under the steward's role id and shows in the
// answer, labelled user and trimmed; none is allowed; one over 500 characters is refused (M2-25).
func TestStewardNoteIsOptionalAndShort(t *testing.T) {
	t.Parallel()
	r := newStewardRig(t)
	hdr := writeHdr(r.steward.csrf)
	hdr.Set("Content-Type", "application/json")
	hdr.Set("Cookie", "__session="+r.steward.b.cookies["__session"])
	long := `{"action":"mark-well-formed","note":"` + strings.Repeat("n", 501) + `"}`
	path := "/v1/steward/suggestions/" + r.sid + "/actions"
	if got := r.steward.b.do(http.MethodPost, path, hdr, long); got.StatusCode != http.StatusBadRequest {
		t.Fatalf("long note = %d, want 400", got.StatusCode)
	}
	ok := r.act(`{"action":"mark-well-formed","note":" ` + strings.Repeat("n", 498) + ` "}`)
	note, _ := ok["note"].(map[string]any)
	if str(ok, "actor_role") != "steward-1" || len(noteText(ok)) != 498 || str(note, "content_class") != "user" {
		t.Fatalf("answer = %v", ok)
	}
	if plain := r.act(`{"action":"flag-changed"}`); plain["note"] != nil {
		t.Fatalf("an action with no note carries one: %v", plain)
	}
}

// TestWordingFixNoteIsPublicButNotTheWording: the note on a wording fix is in the public log; the offered words
// are not.
func TestWordingFixNoteIsPublicButNotTheWording(t *testing.T) {
	t.Parallel()
	r := newStewardRig(t)
	fix := `{"action":"offer-wording-fix","note":"The Act defines Administrator",` +
		`"wording_fix":{"replacement":"Each clinic shall post hours"}}`
	if got := r.act(fix); noteText(got) != "The Act defines Administrator" {
		t.Fatalf("fix answer = %v", got)
	}
	page, err := r.store.ListLog(t.Context(), data.Page{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	notes := 0
	for _, le := range page.Items {
		if le.Kind != "steward" {
			continue
		}
		if le.Subject != "suggestion/"+r.sid || le.ActorRole != "steward-1" || strings.Contains(le.Reason+le.Note, "Each clinic") {
			t.Fatalf("steward entry = %+v", le)
		}
		if le.Note != "" {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("%d entries with a note, want 1", notes)
	}
}

// TestStewardNoteCanBeFlaggedAndRemoved: another account flags the note, the steward cannot flag their own, a
// moderator removes it (upholding the flag): the entry stays with the note marked removed and the action stands;
// undo inside the window restores the note.
func TestStewardNoteCanBeFlaggedAndRemoved(t *testing.T) {
	t.Parallel()
	r := newStewardRig(t)
	entry := r.act(`{"action":"mark-well-formed","note":"Reads as a complete sentence"}`)
	id := str(entry, "id")
	target := "steward-note/" + id
	flag := `{"target":"` + target + `","rule":"spam"}`
	r.steward.do(http.MethodPost, "/v1/flags", flag, http.StatusForbidden)
	r.author.do(http.MethodPost, "/v1/flags", flag, http.StatusCreated)
	r.author.do(http.MethodPost, "/v1/flags", `{"target":"steward-note/nothing","rule":"spam"}`, http.StatusNotFound)
	if n := openFlags(r.mod); n != 1 {
		t.Fatalf("open flags = %d, want 1", n)
	}

	removal := `{"target":"` + target + `","rule":"spam"}`
	r.mod.do(http.MethodPost, "/v1/moderator/removals", removal, http.StatusOK)
	r.assertRemoved(id)
	if n := openFlags(r.mod); n != 0 {
		t.Fatalf("the flag is still open (%d)", n)
	}
	r.mod.do(http.MethodPost, "/v1/moderator/removals", removal, http.StatusConflict)

	undoID, undoable := hasUndo(t, r.mod)
	if !undoable {
		t.Fatal("removal of a note is not undoable")
	}
	r.mod.do(http.MethodPost, "/v1/moderator/actions/"+undoID+"/undo", `{"reason":"mistake"}`, http.StatusOK)
	if got, _ := r.store.GetLogEntry(t.Context(), id); got.NoteRemoved {
		t.Fatal("note still removed after undo")
	}
}

// assertRemoved checks the entry kept its action and role id with the note marked removed, and the suggestion's
// steward status stands.
func (r *stewardRig) assertRemoved(id string) {
	r.t.Helper()
	got, err := r.store.GetLogEntry(r.t.Context(), id)
	if err != nil || !got.NoteRemoved || got.Reason != "marked well formed" || got.ActorRole != "steward-1" {
		r.t.Fatalf("entry after removal = %+v, %v", got, err)
	}
	if x, err := r.store.GetSuggestion(r.t.Context(), r.sid); err != nil || x.StewardReview != data.StewardWellFormed {
		r.t.Fatalf("the action did not stand: %+v %v", x, err)
	}
}

func openFlags(mod *client) int {
	open := mod.do(http.MethodGet, "/v1/moderator/flags", "", http.StatusOK)
	items, _ := open["items"].([]any)
	return len(items)
}

// assertInboxLinksToPage: an inbox link goes to the page of the item, which the web app serves without the API's
// version prefix (M2-25).
func assertInboxLinksToPage(t *testing.T, body, sid string) {
	t.Helper()
	if strings.Contains(body, "/v1/suggestions/"+sid) {
		t.Errorf("an inbox link points at the API path, not the page: %s", body)
	}
}
