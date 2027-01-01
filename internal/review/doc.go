package review

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// itemDay is the granularity of the day of an item.
const itemDay = 24 * time.Hour

// BillID is the API id of a bill, for example "us-119-hr-4127".
func BillID(b data.BillRef) string {
	return fmt.Sprintf("%s-%s-%s-%d", b.Jurisdiction, b.Session, b.Type, b.Number)
}

// SectionID is the dotted form of a section path.
func SectionID(path []string) string { return strings.Join(path, ".") }

// RangeOf is "12" for one line and "12-13" for a range.
func RangeOf(from, to int) string {
	if from == to {
		return strconv.Itoa(from)
	}
	return strconv.Itoa(from) + "-" + strconv.Itoa(to)
}

// Day coarsens a time to its UTC day.
func Day(t time.Time) openapi_types.Date {
	return openapi_types.Date{Time: t.UTC().Truncate(itemDay)}
}

// State maps a stored moderation state; empty reads as visible.
func State(s data.ModerationState) apiv1.ItemState {
	if s == "" {
		return apiv1.ItemStateVisible
	}
	return apiv1.ItemState(s)
}

// AnchorRef maps an anchor to its API form, with its address and fragment.
// The range is the stored one, which already includes nested lines.
func AnchorRef(a data.Anchor) apiv1.AnchorRef {
	id, sec := BillID(a.Version.Bill), SectionID(a.Section)
	frag := "#" + sec + "-l" + strconv.Itoa(a.From)
	if a.To != a.From {
		frag += "-" + strconv.Itoa(a.To)
	}
	return apiv1.AnchorRef{
		Bill: id, Code: a.Version.Version, Section: sec, From: a.From, To: a.To,
		Address:  "/v1/bills/" + id + "/v/" + a.Version.Version + "/s/" + sec + "/l/" + RangeOf(a.From, a.To),
		Fragment: &frag,
	}
}

// Comment maps a stored comment; the body shows only while it is visible.
func Comment(c data.Comment, now time.Time) apiv1.Comment {
	out := apiv1.Comment{
		Version: max(c.Meta.Version, 1), AsOf: now.UTC(), Provenance: apiv1.CommentProvenanceUserWritten,
		ContentClass: apiv1.UserContentClassUser, Id: c.ID, ThreadId: c.ThreadID,
		AuthorPseudonym: c.AuthorPseudonym, Day: Day(c.Day), State: State(c.State),
		Address: "/v1/threads/" + c.ThreadID + "/comments#" + c.ID,
	}
	if out.State == apiv1.ItemStateVisible {
		out.Body = &c.Body
	}
	return out
}

// Thread maps a stored thread with its root comment. replies is the number of
// comments after the root.
func Thread(t data.Thread, root data.Comment, replies int, stale bool, now time.Time) apiv1.Thread {
	out := apiv1.Thread{
		Version: max(t.Meta.Version, 1), AsOf: now.UTC(), Provenance: apiv1.ProvenanceUserWritten,
		ContentClass: apiv1.TrustedContentClassPlatform, Id: t.ID, Anchor: AnchorRef(t.Anchor),
		Day: Day(t.Day), State: State(t.State), ReplyCount: replies, Stale: &stale, Root: Comment(root, now),
		Address: "/v1/threads/" + t.ID,
	}
	if t.SuggestionID != "" {
		out.SuggestionId = &t.SuggestionID
	}
	return out
}

// Suggestion maps a stored suggestion. stale is what the stored comparison
// says; the stored mark also counts. A removed or withdrawn suggestion has no
// text.
func Suggestion(x data.Suggestion, stale bool, now time.Time) apiv1.Suggestion {
	out := apiv1.Suggestion{
		Version: max(x.Meta.Version, 1), AsOf: now.UTC(), Provenance: apiv1.SuggestionProvenanceUserWritten,
		ContentClass: apiv1.UserContentClassUser, Id: x.ID, Anchor: AnchorRef(x.Anchor),
		AuthorPseudonym: x.AuthorPseudonym, Day: Day(x.Day), Status: apiv1.SuggestionStatus(x.Status),
		Stale: stale || x.Stale, Revision: x.Revision, State: State(x.State), Address: "/v1/suggestions/" + x.ID,
	}
	if x.CombinedInto != "" {
		out.CombinedInto = &x.CombinedInto
	}
	sr := apiv1.NotReviewed
	if x.StewardReview.Valid() {
		sr = apiv1.StewardReview(x.StewardReview)
	}
	out.StewardReview = &sr
	if x.Edited {
		out.Edited = &x.Edited
	}
	if out.State == apiv1.ItemStateVisible {
		out.Title, out.Replacement, out.Reason = &x.Title, &x.Replacement, &x.Reason
	}
	return out
}

// StewardNote maps the steward note of a log entry: the note labelled user while it stands, or only the removed
// mark after a moderator removed it (M2-25). Both are nil for an entry with no note.
func StewardNote(e data.LogEntry) (*apiv1.StewardNote, *bool) {
	switch {
	case e.Note == "":
		return nil, nil
	case e.NoteRemoved:
		removed := true
		return nil, &removed
	}
	return &apiv1.StewardNote{Text: e.Note, ContentClass: apiv1.UserContentClassUser}, nil
}

// StewardHistoryEntry maps the public log entry of a steward action to its form on the suggested edit: the day,
// the steward's role id, the action in the entry's words, and the note while it stands (M2-25).
func StewardHistoryEntry(e data.LogEntry) apiv1.StewardHistoryEntry {
	out := apiv1.StewardHistoryEntry{
		Id: e.ID, At: openapi_types.Date{Time: e.At.UTC().Truncate(itemDay)}, Action: e.Reason,
	}
	if e.ActorRole == "" {
		// The author's decision on a wording fix (M2-26): said by "the author", with no role id.
		author := true
		out.ByAuthor = &author
	} else {
		out.ActorRole = &e.ActorRole
	}
	out.Note, out.NoteRemoved = StewardNote(e)
	return out
}

// Revision maps one stored revision; shown is false for a removed or
// withdrawn suggestion, whose revisions keep numbers and days but no text.
func Revision(v data.SuggestionRevision, shown bool, now time.Time) apiv1.SuggestionRevision {
	out := apiv1.SuggestionRevision{
		Version: 1, AsOf: now.UTC(), Provenance: apiv1.SuggestionRevisionProvenanceUserWritten,
		ContentClass: apiv1.UserContentClassUser, SuggestionId: v.SuggestionID, Revision: v.Revision,
		Day: Day(v.Day),
	}
	if shown {
		out.Title, out.Replacement, out.Reason = v.Title, v.Replacement, v.Reason
	}
	return out
}
