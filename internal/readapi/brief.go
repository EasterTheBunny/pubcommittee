package readapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/review"
	"github.com/easterthebunny/pubcommittee/internal/selection"
)

// opposeSuffix names the oppose count of a bill signal in the published
// counts: support is under `<bill>`, oppose under `<bill>:oppose` (M2-08).
const opposeSuffix = ":oppose"

// GetBrief serves the data behind a bill's brief page, built only from the
// bill's latest batch of published counts. A bill with no batch is 404.
func (s *Server) GetBrief(w http.ResponseWriter, r *http.Request, bill apiv1.BillPath) {
	if s.ports.Snapshots == nil || s.ports.Reviews == nil {
		notFound(w, detailNoCounts)
		return
	}
	ctx := r.Context()
	res, err := s.resolve(ctx, bill, latestWord, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	snaps, err := collectAll(func(pg data.Page) (data.Paged[data.CountSnapshot], error) {
		return s.ports.Snapshots.ListBillSnapshots(ctx, res.id, "", pg)
	})
	if err != nil {
		fail(w, r, fmt.Errorf("list bill snapshots: %w", err))
		return
	}
	if len(snaps) == 0 {
		notFound(w, "no counts are published for this bill yet")
		return
	}
	b := &briefBuild{s: s, ctx: ctx, res: res, snaps: snaps, texts: map[string]data.OfficialVersion{}}
	out, err := b.build()
	if err != nil {
		fail(w, r, err)
		return
	}
	sendJSON(w, r, cacheBatch, out)
}

// briefBuild holds what one brief is built from: the bill's latest batch of
// snapshots (every count of the brief comes from them) and caches of the
// official texts and threads it reads.
type briefBuild struct {
	s     *Server
	ctx   context.Context //nolint:containedctx // lives for one request-built brief and is never stored beyond it
	res   resolved
	snaps []data.CountSnapshot
	texts map[string]data.OfficialVersion
	// threads caches the threads of each version, by version code.
	threads map[string][]data.Thread
}

func (b *briefBuild) batch() time.Time { return b.snaps[0].Batch.UTC() }

// threshold is the small-count threshold N that every count of the batch used.
func (b *briefBuild) threshold() int {
	for _, sn := range b.snaps {
		if sn.Threshold > 0 {
			return sn.Threshold
		}
	}
	return 0
}

// countValue is the public form of a snapshot; a missing one (nobody has
// signalled yet) reads as fewer than N, which is true of a count of zero.
func (b *briefBuild) countValue(sn *data.CountSnapshot) apiv1.CountValue {
	if sn == nil {
		out := apiv1.CountValue{Suppressed: true}
		if n := b.threshold(); n > 0 {
			out.FewerThan = &n
		}
		return out
	}
	return countValueOf(*sn)
}

// find returns the snapshot of an item in the batch, or nil.
func (b *briefBuild) find(kind data.ItemKind, id string) *data.CountSnapshot {
	i := slices.IndexFunc(b.snaps, func(sn data.CountSnapshot) bool { return sn.Item.Kind == kind && sn.Item.ID == id })
	if i < 0 {
		return nil
	}
	return &b.snaps[i]
}

func (b *briefBuild) build() (apiv1.Brief, error) {
	state := apiv1.BriefReviewStateOpen
	if bill, err := b.s.ports.PublicDocs.GetBill(b.ctx, b.res.ref); err == nil && bill.ReviewState == data.ReviewClosed {
		state = apiv1.BriefReviewStateClosed
	}
	out := apiv1.Brief{
		Version: 1, AsOf: b.batch(), Provenance: apiv1.ProvenanceAuto, ContentClass: apiv1.TrustedContentClassPlatform,
		Bill: b.res.id, Code: b.res.latestCode, ReviewState: state, Batch: b.batch(),
	}
	if n := b.threshold(); n > 0 {
		out.Threshold = &n
	}
	out.Reviewers = b.countValue(b.find(data.ItemBillSignal, b.res.id+data.ReviewersSuffix))
	out.BillSignal.Support = b.countValue(b.find(data.ItemBillSignal, b.res.id))
	out.BillSignal.Oppose = b.countValue(b.find(data.ItemBillSignal, b.res.id+opposeSuffix))
	out.OpposeReasons = b.opposeReasons()
	var err error
	if out.RiderSections, err = b.riderSections(); err != nil {
		return out, err
	}
	if out.Suggestions, err = b.suggestions(); err != nil {
		return out, err
	}
	if out.Disclosure, err = b.disclosure(); err != nil {
		return out, err
	}
	return out, nil
}

// text returns an official version's text, once per brief.
func (b *briefBuild) text(ref data.VersionRef) (data.OfficialVersion, error) {
	if v, ok := b.texts[ref.Version]; ok {
		return v, nil
	}
	v, err := b.s.ports.BillText.GetVersion(b.ctx, ref)
	if err != nil {
		return v, fmt.Errorf("get version: %w", err)
	}
	b.texts[ref.Version] = v
	return v, nil
}

// opposeReasons lists the three reason tags of an Oppose, each with its published count and its share of the
// bill's published oppose count; a tag nobody cited, or one suppressed, reads as fewer than N (M2-23).
func (b *briefBuild) opposeReasons() []apiv1.OpposeReasonShare {
	out := make([]apiv1.OpposeReasonShare, 0, len(data.ReasonTags()))
	for _, tag := range data.ReasonTags() {
		out = append(out, apiv1.OpposeReasonShare{
			Reason: apiv1.OpposeReason(tag), Count: b.countValue(b.find(data.ItemOpposeReason, b.res.id+":"+tag)),
		})
	}
	return out
}

// riderSections lists every section with a published rider-tag row of the
// batch: the unsuppressed ones first, most tagged first, then the suppressed
// ones (fewer than N, no number) in section order of the latest version.
func (b *briefBuild) riderSections() ([]apiv1.RiderSection, error) {
	latest, err := b.text(data.VersionRef{Bill: b.res.ref, Version: b.res.latestCode})
	if err != nil {
		return nil, err
	}
	out := []apiv1.RiderSection{}
	for i := range b.snaps {
		sn := &b.snaps[i]
		_, sec, ok := strings.Cut(sn.Item.ID, ":")
		if sn.Item.Kind != data.ItemRiderTag || !ok {
			continue
		}
		out = append(out, apiv1.RiderSection{
			SectionId: sec, Tags: b.countValue(sn),
			Heading: apiv1.ClassedText{ContentClass: apiv1.TrustedContentClassOfficial, Text: sectionHeading(latest, sec)},
		})
	}
	pos := func(id string) int {
		return slices.IndexFunc(latest.Sections, func(x data.Section) bool { return review.SectionID(x.Path) == id })
	}
	slices.SortStableFunc(out, func(x, y apiv1.RiderSection) int {
		if x.Tags.Suppressed != y.Tags.Suppressed {
			if x.Tags.Suppressed {
				return 1
			}
			return -1
		}
		if x.Tags.Suppressed {
			if c := pos(x.SectionId) - pos(y.SectionId); c != 0 {
				return c
			}
		} else if c := published(y.Tags) - published(x.Tags); c != 0 {
			return c
		}
		return strings.Compare(x.SectionId, y.SectionId)
	})
	return out, nil
}

// sectionHeading is the label and heading of a section of a version; the
// section id when the version has no such section.
func sectionHeading(v data.OfficialVersion, id string) string {
	j := slices.IndexFunc(v.Sections, func(x data.Section) bool { return review.SectionID(x.Path) == id })
	if j < 0 {
		return id
	}
	return strings.TrimSpace(v.Sections[j].Label + " " + v.Sections[j].Heading)
}

// suggestions lists the brief-eligible suggested edits of the batch, by
// section, most supported first inside a section.
func (b *briefBuild) suggestions() ([]apiv1.BriefSuggestion, error) {
	out := []apiv1.BriefSuggestion{}
	for i := range b.snaps {
		sn := &b.snaps[i]
		if sn.Item.Kind != data.ItemSupport || sn.Suppressed || !sn.BriefEligible {
			continue
		}
		x, ok, err := b.visibleSuggestion(sn.Item.ID)
		if err != nil {
			return nil, err
		}
		if !ok || x.Status != data.SuggestionOpen {
			continue
		}
		item, err := b.suggestion(x, sn)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	slices.SortStableFunc(out, compareBriefSuggestions)
	return out, nil
}

// compareBriefSuggestions orders by section, then most supported first.
func compareBriefSuggestions(x, y apiv1.BriefSuggestion) int {
	if c := strings.Compare(x.Anchor.Section, y.Anchor.Section); c != 0 {
		return c
	}
	if c := published(y.Support) - published(x.Support); c != 0 {
		return c
	}
	return strings.Compare(x.SuggestionId, y.SuggestionId)
}

// visibleSuggestion reads a suggested edit; ok is false when it is gone or
// not visible.
func (b *briefBuild) visibleSuggestion(id string) (x data.Suggestion, ok bool, err error) {
	x, err = b.s.ports.Reviews.GetSuggestion(b.ctx, id)
	if errors.Is(err, data.ErrNotFound) {
		return x, false, nil
	}
	if err != nil {
		return x, false, fmt.Errorf("get suggestion: %w", err)
	}
	return x, review.State(x.State) == apiv1.ItemStateVisible, nil
}

// suggestion maps one brief-eligible suggested edit with its comparison text,
// competing suggestions, and top concern.
func (b *briefBuild) suggestion(x data.Suggestion, sn *data.CountSnapshot) (apiv1.BriefSuggestion, error) {
	ver, err := b.text(x.Anchor.Version)
	if err != nil {
		return apiv1.BriefSuggestion{}, err
	}
	label, lines := anchoredText(ver, x.Anchor)
	addr := "/v1/suggestions/" + x.ID
	item := apiv1.BriefSuggestion{
		SuggestionId: x.ID, Address: addr, Anchor: review.AnchorRef(x.Anchor),
		ShortForm: apiv1.ClassedText{ContentClass: apiv1.TrustedContentClassPlatform, Text: shortForm(label, x.Anchor)},
		BillText:  apiv1.ClassedText{ContentClass: apiv1.TrustedContentClassOfficial, Text: lines},
		Replacement: apiv1.UserText{
			ContentClass: apiv1.UserContentClassUser, AuthorPseudonym: x.AuthorPseudonym, Text: x.Replacement, Address: &addr,
		},
		Reason: apiv1.UserText{
			ContentClass: apiv1.UserContentClassUser, AuthorPseudonym: x.AuthorPseudonym, Text: x.Reason, Address: &addr,
		},
		Support: b.countValue(sn), StewardReview: apiv1.NotReviewed, Status: apiv1.BriefSuggestionStatusOpen,
	}
	if x.StewardReview.Valid() {
		item.StewardReview = apiv1.StewardReview(x.StewardReview)
	}
	rivals, err := b.competing(x)
	if err != nil {
		return item, err
	}
	if len(rivals) > 0 {
		item.Competing = &rivals
	}
	c, ok, err := b.topConcern(x.Anchor)
	if err != nil {
		return item, err
	}
	if ok {
		item.TopConcern = &c
	}
	return item, nil
}

// anchoredText returns the section label of an anchor and the official text
// of its lines, one per row.
func anchoredText(v data.OfficialVersion, a data.Anchor) (label, text string) {
	i := slices.IndexFunc(v.Sections, func(s data.Section) bool { return slices.Equal(s.Path, a.Section) })
	if i < 0 {
		return "", ""
	}
	var rows []string
	for _, l := range v.Sections[i].Lines {
		if l.N >= a.From && l.N <= a.To {
			rows = append(rows, l.Text)
		}
	}
	return v.Sections[i].Label, strings.Join(rows, "\n")
}

// shortForm is generated from the anchor alone, never from user text.
func shortForm(label string, a data.Anchor) string {
	if label == "" {
		label = "Section " + review.SectionID(a.Section)
	}
	lines := "line " + strconv.Itoa(a.From)
	if a.To != a.From {
		lines = "lines " + strconv.Itoa(a.From) + "-" + strconv.Itoa(a.To)
	}
	return label + ", " + lines + ": suggested replacement"
}

// overlaps reports whether two anchors of one version share a line of one section.
func overlaps(a, c data.Anchor) bool {
	return a.Version == c.Version && slices.Equal(a.Section, c.Section) && a.From <= c.To && c.From <= a.To
}

// competing lists the other suggested edits on the same lines whose count the
// batch published, most supported first.
func (b *briefBuild) competing(x data.Suggestion) ([]apiv1.CompetingSuggestion, error) {
	var out []apiv1.CompetingSuggestion
	for i := range b.snaps {
		sn := &b.snaps[i]
		if sn.Item.Kind != data.ItemSupport || sn.Item.ID == x.ID {
			continue
		}
		y, ok, err := b.visibleSuggestion(sn.Item.ID)
		if err != nil {
			return nil, err
		}
		if !ok || !overlaps(x.Anchor, y.Anchor) {
			continue
		}
		out = append(out, apiv1.CompetingSuggestion{
			SuggestionId: y.ID, Address: "/v1/suggestions/" + y.ID, Support: b.countValue(sn),
		})
	}
	slices.SortStableFunc(out, func(p, q apiv1.CompetingSuggestion) int {
		if c := published(q.Support) - published(p.Support); c != 0 {
			return c
		}
		return strings.Compare(p.SuggestionId, q.SuggestionId)
	})
	return out, nil
}

// published is the count of a value, zero when it is suppressed.
func published(c apiv1.CountValue) int {
	if c.Published == nil {
		return 0
	}
	return *c.Published
}

// versionThreads returns the threads of one version, once per brief.
func (b *briefBuild) versionThreads(ref data.VersionRef) ([]data.Thread, error) {
	if ts, ok := b.threads[ref.Version]; ok {
		return ts, nil
	}
	ts, err := collectAll(func(pg data.Page) (data.Paged[data.Thread], error) {
		return b.s.ports.Reviews.ListThreads(b.ctx, ref, pg)
	})
	if err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	if b.threads == nil {
		b.threads = map[string][]data.Thread{}
	}
	b.threads[ref.Version] = ts
	return ts, nil
}

// rootOf returns the root comment of a visible thread on the section and the
// number of its comments; ok is false for any other thread.
func (b *briefBuild) rootOf(t data.Thread, section []string) (root data.Comment, size int, ok bool, err error) {
	if review.State(t.State) != apiv1.ItemStateVisible || !slices.Equal(t.Anchor.Section, section) {
		return root, 0, false, nil
	}
	cs, err := collectAll(func(pg data.Page) (data.Paged[data.Comment], error) {
		return b.s.ports.Reviews.ListComments(b.ctx, t.ID, pg)
	})
	if err != nil {
		return root, 0, false, fmt.Errorf("list comments: %w", err)
	}
	if len(cs) == 0 || review.State(cs[0].State) != apiv1.ItemStateVisible {
		return root, 0, false, nil
	}
	return cs[0], len(cs), true, nil
}

// topConcern quotes the root comment of the most active visible thread on the
// anchor's section: the one with the most comments, the lowest id on a tie.
func (b *briefBuild) topConcern(a data.Anchor) (apiv1.UserText, bool, error) {
	threads, err := b.versionThreads(a.Version)
	if err != nil {
		return apiv1.UserText{}, false, err
	}
	var (
		best     data.Comment
		bestSize int
	)
	for _, t := range threads {
		root, size, ok, err := b.rootOf(t, a.Section)
		if err != nil {
			return apiv1.UserText{}, false, err
		}
		if ok && (size > bestSize || (size == bestSize && root.ThreadID < best.ThreadID)) {
			best, bestSize = root, size
		}
	}
	if bestSize == 0 {
		return apiv1.UserText{}, false, nil
	}
	addr := "/v1/threads/" + best.ThreadID + "/comments#" + best.ID
	return apiv1.UserText{
		ContentClass: apiv1.UserContentClassUser, AuthorPseudonym: best.AuthorPseudonym, Text: best.Body, Address: &addr,
	}, true, nil
}

// disclosure is the tracked-set disclosure: how many bills are tracked, under
// which policy version, their sponsor-party balance, and how many an
// administrator selected (design/09 § Coverage neutrality). Counts only.
func (b *briefBuild) disclosure() (apiv1.ClassedText, error) {
	var entries []data.CatalogEntry
	cur := ""
	for {
		pg, err := b.s.ports.PublicDocs.ListCatalog(b.ctx, data.Page{Cursor: cur, Limit: scanBatch})
		if err != nil {
			return apiv1.ClassedText{}, fmt.Errorf("list catalog: %w", err)
		}
		entries = append(entries, pg.Items...)
		if pg.Next == "" {
			break
		}
		cur = pg.Next
	}
	version := 0
	if p, err := b.s.ports.PublicDocs.GetSelectionPolicy(b.ctx); err == nil {
		version = p.Version
	}
	bd := selection.Compute(entries, version, b.batch())
	parties := make([]string, 0, len(bd.BySponsorParty))
	for p, n := range bd.BySponsorParty {
		parties = append(parties, p+" "+strconv.Itoa(n))
	}
	slices.Sort(parties)
	text := fmt.Sprintf("This bill is one of %d tracked bills, chosen by the published selection policy", bd.Tracked)
	if version > 0 {
		text += " (version " + strconv.Itoa(version) + ")"
	}
	text += ". Tracked bills by sponsor party: " + strings.Join(parties, ", ") + "."
	text += fmt.Sprintf(" Selected directly by an administrator: %d.", bd.ByAdministrator)
	return apiv1.ClassedText{ContentClass: apiv1.TrustedContentClassPlatform, Text: text}, nil
}
