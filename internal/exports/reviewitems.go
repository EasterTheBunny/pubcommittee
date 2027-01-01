package exports

import (
	"context"
	"errors"
	"fmt"
	"time"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/billxml"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/review"
	"github.com/easterthebunny/pubcommittee/internal/versiondiff"
)

// UserNotice is the notice of a file that holds user-written text.
const UserNotice = Notice + " User-written text is released under CC BY 4.0, attributed to the per-bill pseudonym " +
	"of its author; the pseudonym differs on every bill, so items cannot be joined across bills."

// ExportCount is a published count of one suggested edit, read from the
// newest snapshot with the suppression rule read-api applies: a suppressed
// count carries only FewerThan.
type ExportCount struct {
	Batch      time.Time `json:"batch"`
	Published  *int      `json:"published,omitempty"`
	Suppressed bool      `json:"suppressed"`
	FewerThan  *int      `json:"fewer_than,omitempty"`
}

// ExportComment is one comment. A removed or withdrawn comment has its
// address and state only: no text and no pseudonym.
type ExportComment struct {
	ID           string            `json:"id"`
	Address      string            `json:"address"`
	State        apiv1.ItemState   `json:"state"`
	Pseudonym    string            `json:"pseudonym,omitempty"`
	Day          string            `json:"day,omitempty"`
	Body         *string           `json:"body,omitempty"`
	ContentClass data.ContentClass `json:"content_class"`
}

// ExportThread is a thread with its comments, oldest first.
type ExportThread struct {
	ID      string          `json:"id"`
	Address string          `json:"address"`
	State   apiv1.ItemState `json:"state"`
	Anchor  apiv1.AnchorRef `json:"anchor"`
	Day     string          `json:"day,omitempty"`
	Stale   bool            `json:"stale"`
	// SuggestionID is set on the comment thread of a suggested edit.
	SuggestionID string          `json:"suggestion_id,omitempty"`
	Comments     []ExportComment `json:"comments"`
}

// ExportRevision is one saved state of a suggested edit.
type ExportRevision struct {
	Revision    int    `json:"revision"`
	Day         string `json:"day"`
	Title       string `json:"title"`
	Replacement string `json:"replacement"`
	Reason      string `json:"reason"`
}

// ExportSuggestion is a suggested edit. A removed or withdrawn one has its
// address, anchor, and state only.
type ExportSuggestion struct {
	ID            string            `json:"id"`
	Address       string            `json:"address"`
	State         apiv1.ItemState   `json:"state"`
	Anchor        apiv1.AnchorRef   `json:"anchor"`
	Status        string            `json:"status,omitempty"`
	CombinedInto  string            `json:"combined_into,omitempty"`
	StewardReview string            `json:"steward_review,omitempty"`
	Stale         bool              `json:"stale"`
	Revision      int               `json:"revision,omitempty"`
	Pseudonym     string            `json:"pseudonym,omitempty"`
	Day           string            `json:"day,omitempty"`
	Title         *string           `json:"title,omitempty"`
	Replacement   *string           `json:"replacement,omitempty"`
	Reason        *string           `json:"reason,omitempty"`
	Revisions     []ExportRevision  `json:"revisions,omitempty"`
	Count         *ExportCount      `json:"count,omitempty"`
	ContentClass  data.ContentClass `json:"content_class"`
}

// ReviewItemsFile is the review-items export of one version.
type ReviewItemsFile struct {
	Header

	Bill        string             `json:"bill"`
	Version     string             `json:"version"`
	Threads     []ExportThread     `json:"threads"`
	Suggestions []ExportSuggestion `json:"suggestions"`
}

func reviewItemsID(ref data.VersionRef) string {
	return "review-items." + ref.Bill.ID() + "." + ref.Version + ".json"
}

func dayOf(t time.Time) string { return t.UTC().Truncate(data.Day).Format(time.DateOnly) }

func visible(s data.ModerationState) bool { return s == "" || s == data.ModerationVisible }

// reviewItems exports the review items of one version and records their feed
// events. A version with none has no export. Without review ports nothing is
// done.
func (r *run) reviewItems(ctx context.Context, ref data.VersionRef, latest string) error {
	if r.Ports.Reviews == nil {
		return nil
	}
	threads, err := collect(func(p data.Page) (data.Paged[data.Thread], error) {
		return r.Ports.Reviews.ListThreads(ctx, ref, p)
	})
	if err != nil {
		return fmt.Errorf("list threads %s: %w", ref, err)
	}
	sugs, err := collect(func(p data.Page) (data.Paged[data.Suggestion], error) {
		return r.Ports.Reviews.ListSuggestions(ctx, ref, p)
	})
	if err != nil {
		return fmt.Errorf("list suggestions %s: %w", ref, err)
	}
	if len(threads) == 0 && len(sugs) == 0 {
		return nil
	}
	id := reviewItemsID(ref)
	f := ReviewItemsFile{
		Bill: ref.Bill.ID(), Version: ref.Version, Threads: []ExportThread{}, Suggestions: []ExportSuggestion{},
	}
	var days []time.Time
	for _, t := range threads {
		et, ds, err := r.exportThread(ctx, t, latest)
		if err != nil {
			return err
		}
		f.Threads, days = append(f.Threads, et), append(days, ds...)
	}
	for _, x := range sugs {
		es, ds, err := r.exportSuggestion(ctx, x, latest)
		if err != nil {
			return err
		}
		f.Suggestions, days = append(f.Suggestions, es), append(days, ds...)
	}
	asOf := latestAsOf(r.Now(), days)
	f.Header = newHeader(id, data.ExportReviewItems, asOf, data.ContentUser)
	f.Licence, f.Licences.User, f.Notice = data.LicenceCCBY, data.LicenceCCBY, UserNotice
	// The index entry is platform metadata (its title is a template) and Meta
	// stays platform or official (M2-04); the file itself is labelled user.
	e := entryOf(id, data.ExportReviewItems, "Review items of "+ref.Bill.ID()+" "+ref.Version, jsonType,
		data.LicenceCCBY, asOf, data.ContentPlatform)
	return r.put(ctx, e, f, true)
}

func (r *run) exportThread(ctx context.Context, t data.Thread, latest string) (ExportThread, []time.Time, error) {
	addr := "/v1/threads/" + t.ID
	out := ExportThread{
		ID: t.ID, Address: addr, State: review.State(t.State), Anchor: review.AnchorRef(t.Anchor),
		SuggestionID: t.SuggestionID, Comments: []ExportComment{},
	}
	comments, err := collect(func(p data.Page) (data.Paged[data.Comment], error) {
		return r.Ports.Reviews.ListComments(ctx, t.ID, p)
	})
	if err != nil {
		return out, nil, fmt.Errorf("list comments %s: %w", t.ID, err)
	}
	out.Stale, err = r.stale(ctx, t.Anchor, latest)
	if err != nil {
		return out, nil, err
	}
	days := []time.Time{t.Day}
	r.threadEvents(t, comments)
	if !visible(t.State) {
		// A removed thread keeps its address and state; its comments follow it.
		for _, c := range comments {
			out.Comments = append(out.Comments, ExportComment{
				ID: c.ID, Address: addr + "#" + c.ID, State: review.State(t.State), ContentClass: data.ContentUser,
			})
		}
		return out, days, nil
	}
	out.Day = dayOf(t.Day)
	for _, c := range comments {
		ec := ExportComment{
			ID: c.ID, Address: addr + "#" + c.ID, State: review.State(c.State), ContentClass: data.ContentUser,
		}
		if visible(c.State) {
			body := c.Body
			ec.Pseudonym, ec.Day, ec.Body = c.AuthorPseudonym, dayOf(c.Day), &body
			days = append(days, c.Day)
		}
		out.Comments = append(out.Comments, ec)
	}
	return out, days, nil
}

func (r *run) exportSuggestion(
	ctx context.Context, x data.Suggestion, latest string,
) (ExportSuggestion, []time.Time, error) {
	stale, err := r.stale(ctx, x.Anchor, latest)
	if err != nil {
		return ExportSuggestion{}, nil, err
	}
	stale = stale || x.Stale
	revs, err := r.Ports.Reviews.ListRevisions(ctx, x.ID)
	if err != nil && !errors.Is(err, data.ErrNotFound) {
		return ExportSuggestion{}, nil, fmt.Errorf("list revisions %s: %w", x.ID, err)
	}
	r.suggestionEvents(x, revs, stale)
	out := ExportSuggestion{
		ID: x.ID, Address: "/v1/suggestions/" + x.ID, State: review.State(x.State), Anchor: review.AnchorRef(x.Anchor),
		Stale: stale, ContentClass: data.ContentUser,
	}
	days := []time.Time{x.Day}
	if !visible(x.State) {
		return out, days, nil
	}
	sr := x.StewardReview
	if !sr.Valid() {
		sr = data.StewardNotReviewed
	}
	title, repl, reason := x.Title, x.Replacement, x.Reason
	out.Status, out.CombinedInto, out.StewardReview = string(x.Status), x.CombinedInto, string(sr)
	out.Revision = x.Revision
	out.Pseudonym, out.Day = x.AuthorPseudonym, dayOf(x.Day)
	out.Title, out.Replacement, out.Reason = &title, &repl, &reason
	for _, v := range revs {
		out.Revisions = append(out.Revisions, ExportRevision{
			Revision: v.Revision, Day: dayOf(v.Day), Title: v.Title, Replacement: v.Replacement, Reason: v.Reason,
		})
		days = append(days, v.Day)
	}
	count, err := r.count(ctx, x.ID)
	if err != nil {
		return out, nil, err
	}
	if count != nil {
		out.Count = count
		days = append(days, count.Batch)
	}
	return out, days, nil
}

// count reads the newest published snapshot of a suggestion. None published
// is no count. Counts never come from the live signals.
func (r *run) count(ctx context.Context, id string) (*ExportCount, error) {
	if r.Ports.Snapshots == nil {
		return nil, nil //nolint:nilnil // no snapshot port: no count
	}
	s, err := r.Ports.Snapshots.LatestSnapshot(ctx, data.ItemRef{Kind: data.ItemSupport, ID: id})
	if errors.Is(err, data.ErrNotFound) {
		return nil, nil //nolint:nilnil // nothing published yet: no count
	}
	if err != nil {
		return nil, fmt.Errorf("latest snapshot %s: %w", id, err)
	}
	c := &ExportCount{Batch: s.Batch.UTC(), Suppressed: s.Suppressed}
	if s.Suppressed {
		if s.Threshold > 0 {
			n := s.Threshold
			c.FewerThan = &n
		}
		return c, nil
	}
	n := s.Published
	c.Published = &n
	return c, nil
}

// stale tells whether the anchored lines changed or were removed in the
// latest version, from the stored comparison, as read-api derives it.
func (r *run) stale(ctx context.Context, a data.Anchor, latest string) (bool, error) {
	if r.Ports.Comparisons == nil {
		return false, nil
	}
	s, err := review.Stale(ctx, r.Ports.Comparisons, a, latest, versiondiff.Method(billxml.ParserVersion))
	if err != nil {
		return false, fmt.Errorf("stale %s: %w", a.Version, err)
	}
	return s, nil
}

func collect[T any](fetch func(data.Page) (data.Paged[T], error)) ([]T, error) {
	var out []T
	cursor := ""
	for {
		pg, err := fetch(data.Page{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		out = append(out, pg.Items...)
		if pg.Next == "" {
			return out, nil
		}
		cursor = pg.Next
	}
}
