// Package batcher is the count batcher (M2-08): at a fixed interval it totals
// the signals of every item, applies the small-count threshold, and writes one
// snapshot per item and batch. Snapshots are the only way counts reach the
// public: nothing serves a live total, so a published count cannot move in
// response to one person's action inside a batch window (design/11 core rule).
//
// Exact counts with batching and suppression, no noise (M2-00).
package batcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// Prototype defaults. The interval and N are configuration, final values are an
// M2 exit decision (M2-17); the brief minimum is the example of design/03 rule
// 6 and is a placeholder until a decision is recorded.
const (
	DefaultInterval     = time.Hour
	DefaultThreshold    = 5
	DefaultBriefMinimum = 25

	// scanPage is the page size when listing items.
	scanPage = 200
	// opposeSuffix names the oppose count of a bill signal: the support count
	// keeps the bill id, and a CountSnapshot holds one number.
	opposeSuffix = ":oppose"
)

// Config is what a run is configured with.
type Config struct {
	// Interval is the batch length; a batch id is the start of its interval, UTC.
	Interval time.Duration
	// Threshold is N: an exact count below it is suppressed ("fewer than N").
	Threshold int
	// BriefMinimum is the support an item needs to be brief-eligible.
	BriefMinimum int
}

// withDefaults fills zero values and reports ErrInvalid for a bad one.
func (c Config) withDefaults() (Config, error) {
	if c.Interval == 0 {
		c.Interval = DefaultInterval
	}
	if c.Threshold == 0 {
		c.Threshold = DefaultThreshold
	}
	if c.BriefMinimum == 0 {
		c.BriefMinimum = DefaultBriefMinimum
	}
	if c.Interval < time.Minute || c.Threshold < 1 || c.BriefMinimum < 1 {
		return c, fmt.Errorf("batcher config %+v: %w", c, data.ErrInvalid)
	}
	return c, nil
}

// Deps are the ports and helpers of a run.
type Deps struct {
	// Ports holds Signals (read), Snapshots, and SnapshotStore (the audit
	// record in SQL). Snapshots decides what an earlier run already wrote.
	Ports write.BatchPorts
	// Reviews finds the bill of a suggested edit.
	Reviews data.ReviewReader
	// Public receives the same snapshots as public documents for read-api;
	// nil writes only the audit record.
	Public write.SnapshotStore
	Log    *slog.Logger
	Now    func() time.Time
}

// Options are the per-run flags.
type Options struct {
	// Window is the batch to write; the zero value is the batch the clock is in.
	Window time.Time
	// DryRun computes and reports, writing nothing.
	DryRun bool
}

// Report is what a run did, for the job's one-line JSON output.
type Report struct {
	Batch      time.Time `json:"batch"`
	Threshold  int       `json:"threshold"`
	DryRun     bool      `json:"dry_run"`
	Items      int       `json:"items"`
	Published  int       `json:"published"`
	Suppressed int       `json:"suppressed"`
	Eligible   int       `json:"brief_eligible"`
	// Existing counts snapshots an earlier run of this batch had written; they
	// are kept as they are, not recomputed.
	Existing int `json:"existing"`
	// Skipped counts items left out, with the reason in the log.
	Skipped int `json:"skipped"`
}

// count is one number to publish, before suppression.
type count struct {
	item  data.ItemRef
	bill  string
	exact int
	// group names counts that are suppressed together; empty for none.
	group string
	// reviewers marks the bill's distinct-reviewer count (M2-08b): it carries
	// no share, and the share of every other count of the bill is taken of it.
	reviewers bool
	// ofOppose marks a reason or rider-section count of an Oppose (M2-23): its
	// share is taken of the bill's published oppose count of the same batch, and
	// it is suppressed whenever that count is.
	ofOppose bool
	// oppose marks the oppose count of a bill signal: the denominator of the
	// shares of the reasons and rider sections.
	oppose bool
}

// Run writes the snapshots of one batch. It is idempotent: a snapshot an
// earlier run wrote for the batch is kept and written again unchanged, so a
// rerun after a crash completes the batch without moving any published count.
func Run(ctx context.Context, d Deps, cfg Config, opts Options) (Report, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return Report{}, err
	}
	d, err = d.withDefaults()
	if err != nil {
		return Report{}, err
	}
	batch, err := batchOf(d, cfg, opts)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Batch: batch, Threshold: cfg.Threshold, DryRun: opts.DryRun}
	counts, err := collect(ctx, d, batch, &rep)
	if err != nil {
		return rep, err
	}
	rcounts, err := collectReviewers(ctx, d, batch, counts)
	if err != nil {
		return rep, err
	}
	counts = append(counts, rcounts...)
	snaps, err := decide(ctx, d, cfg, batch, counts, &rep)
	if err != nil {
		return rep, err
	}
	if opts.DryRun {
		return rep, nil
	}
	return rep, store(ctx, d, snaps)
}

// withDefaults checks the ports a run needs and fills the clock and the log.
func (d Deps) withDefaults() (Deps, error) {
	if d.Ports.Signals == nil || d.Ports.Snapshots == nil || d.Ports.SnapshotStore == nil || d.Reviews == nil {
		return d, fmt.Errorf("batcher needs signals, snapshots, and reviews: %w", data.ErrInvalid)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return d, nil
}

// batchOf returns the batch to write: the named window, or the one the clock is in.
func batchOf(d Deps, cfg Config, opts Options) (time.Time, error) {
	batch := opts.Window.UTC()
	if opts.Window.IsZero() {
		batch = d.Now().UTC().Truncate(cfg.Interval)
	}
	if !batch.Equal(batch.Truncate(cfg.Interval)) {
		return time.Time{}, fmt.Errorf("window %s is not a batch start (every %s): %w", batch, cfg.Interval, data.ErrInvalid)
	}
	return batch, nil
}

// store writes the audit record of each snapshot, then its public document.
func store(ctx context.Context, d Deps, snaps []data.CountSnapshot) error {
	for _, s := range snaps {
		if err := d.Ports.SnapshotStore.PutSnapshot(ctx, s); err != nil {
			return fmt.Errorf("write snapshot of %s: %w", s.Item, err)
		}
		if d.Public == nil {
			continue
		}
		if err := d.Public.PutSnapshot(ctx, s); err != nil {
			return fmt.Errorf("publish snapshot of %s: %w", s.Item, err)
		}
	}
	return nil
}

// collect totals every item with a signal. The totals are read from the
// ledger as it is when the batch runs; nothing else reads them.
func collect(ctx context.Context, d Deps, batch time.Time, rep *Report) ([]count, error) {
	var out []count
	cursor := ""
	for {
		page, err := d.Ports.Signals.ListItems(ctx, data.Page{Cursor: cursor, Limit: scanPage})
		if err != nil {
			return nil, fmt.Errorf("list signal items: %w", err)
		}
		for _, item := range page.Items {
			rep.Items++
			cs, err := countsOf(ctx, d, item, batch)
			if err != nil {
				d.Log.WarnContext(ctx, "item skipped", "item", item.String(), "err", err.Error())
				rep.Skipped++
				continue
			}
			out = append(out, cs...)
		}
		if page.Next == "" {
			return out, nil
		}
		cursor = page.Next
	}
}

// collectReviewers totals the distinct reviewers of every bill that has a count
// or a reviewer, up to the batch day: the denominator of each share is the
// people who took a review action on the bill up to the batch (design 03
// § Count display; the reporting-period alternative is an open question). A
// bill with counts but no reviewer reads as zero, which is suppressed.
func collectReviewers(ctx context.Context, d Deps, batch time.Time, counts []count) ([]count, error) {
	if d.Ports.Reviewers == nil {
		return nil, nil
	}
	bills := map[string]bool{}
	for _, c := range counts {
		if c.bill != "" {
			bills[c.bill] = true
		}
	}
	cursor := ""
	for {
		page, err := d.Ports.Reviewers.ListBills(ctx, data.Page{Cursor: cursor, Limit: scanPage})
		if err != nil {
			return nil, fmt.Errorf("list reviewer bills: %w", err)
		}
		for _, b := range page.Items {
			bills[b] = true
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	out := make([]count, 0, len(bills))
	for _, bill := range slices.Sorted(maps.Keys(bills)) {
		n, err := d.Ports.Reviewers.Count(ctx, bill, batch)
		if err != nil {
			return nil, fmt.Errorf("count reviewers of %s: %w", bill, err)
		}
		out = append(out, count{item: data.ReviewersItem(bill), bill: bill, exact: n, reviewers: true})
	}
	return out, nil
}

// countsOf returns the numbers to publish for one item: support, and for a
// bill signal oppose too, which is suppressed together with support.
func countsOf(ctx context.Context, d Deps, item data.ItemRef, batch time.Time) ([]count, error) {
	bill, err := billOf(ctx, d.Reviews, item)
	if err != nil {
		return nil, err
	}
	t, err := d.Ports.Signals.Aggregate(ctx, item, batch)
	if err != nil {
		return nil, fmt.Errorf("aggregate %s: %w", item, err)
	}
	if item.Kind == data.ItemOpposeReason || item.Kind == data.ItemRiderTag {
		return []count{{item: item, bill: bill, exact: t.Support, ofOppose: true}}, nil
	}
	if item.Kind != data.ItemBillSignal {
		return []count{{item: item, bill: bill, exact: t.Support}}, nil
	}
	group := item.String()
	oppose := data.ItemRef{Kind: data.ItemBillSignal, ID: item.ID + opposeSuffix}
	return []count{
		{item: item, bill: bill, exact: t.Support, group: group},
		{item: oppose, bill: bill, exact: t.Oppose, group: group, oppose: true},
	}, nil
}

// billOf returns the id of the bill an item belongs to.
func billOf(ctx context.Context, reviews data.ReviewReader, item data.ItemRef) (string, error) {
	switch item.Kind {
	case data.ItemBillSignal, data.ItemMarkupRequest:
		return item.ID, nil
	case data.ItemRiderTag, data.ItemOpposeReason:
		bill, _, ok := strings.Cut(item.ID, ":")
		if !ok || bill == "" {
			return "", fmt.Errorf("%s id %q is not <bill>:<section or reason>: %w", item.Kind, item.ID, data.ErrInvalid)
		}
		return bill, nil
	case data.ItemSupport:
		s, err := reviews.GetSuggestion(ctx, item.ID)
		if err != nil {
			return "", fmt.Errorf("suggestion %s: %w", item.ID, err)
		}
		return review.BillID(s.Anchor.Version.Bill), nil
	}
	return "", fmt.Errorf("item kind %q: %w", item.Kind, data.ErrInvalid)
}

// decide turns exact counts into snapshots: a count below N is suppressed, a
// group is suppressed as a whole when any of its counts is, and an item that an
// earlier run of this batch already wrote keeps what was written.
func decide(
	ctx context.Context, d Deps, cfg Config, batch time.Time, counts []count, rep *Report,
) ([]data.CountSnapshot, error) {
	low := map[string]bool{}
	for _, c := range counts {
		if c.group != "" && c.exact < cfg.Threshold {
			low[c.group] = true
		}
	}
	// The reviewer totals come first, then the oppose counts, then the rest: a
	// share is taken of the total as it is published, so a rerun keeps the total
	// it wrote and the shares follow it.
	ordered := slices.SortedStableFunc(slices.Values(counts), func(a, b count) int {
		if c := compareBool(b.reviewers, a.reviewers); c != 0 {
			return c
		}
		return compareBool(b.oppose, a.oppose)
	})
	out := make([]data.CountSnapshot, 0, len(counts))
	pub := published{totals: map[string]int{}, opposers: map[string]int{}}
	for _, c := range ordered {
		s, ok, err := existing(ctx, d, c.item, batch)
		if err != nil {
			return nil, err
		}
		if ok {
			rep.Existing++
		} else {
			s = newSnapshot(cfg, batch, c, low[c.group], pub)
		}
		pub.note(c, s)
		out = append(out, s)
		tally(rep, s)
	}
	return out, nil
}

// published holds the totals a share is taken of, by bill; a bill is absent when its total is suppressed.
type published struct {
	totals   map[string]int // the distinct reviewers of the bill
	opposers map[string]int // the oppose count of the bill
}

// note records the snapshot of a count that other counts are shares of.
func (p published) note(c count, s data.CountSnapshot) {
	switch {
	case s.Suppressed:
	case c.reviewers:
		p.totals[c.bill] = s.Published
	case c.oppose:
		p.opposers[c.bill] = s.Published
	}
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// newSnapshot decides one count: suppressed below N or with its group, else
// published with the brief flag and its share of the bill's published
// reviewers. A share exists only when both numbers are published.
func newSnapshot(cfg Config, batch time.Time, c count, groupLow bool, pub published) data.CountSnapshot {
	s := data.CountSnapshot{Item: c.item, Batch: batch, Bill: c.bill, Threshold: cfg.Threshold}
	if c.exact < cfg.Threshold || groupLow {
		s.Suppressed = true
		return s
	}
	if c.ofOppose {
		// A reason or rider count and its share are "fewer than N" whenever either side is below N.
		total, ok := pub.opposers[c.bill]
		bp, shared := data.ShareBPOf(c.exact, total)
		if !ok || !shared {
			s.Suppressed = true
			return s
		}
		s.Published, s.ShareBP = c.exact, &bp
		return s
	}
	s.Published = c.exact
	s.BriefEligible = c.item.Kind == data.ItemSupport && c.exact >= cfg.BriefMinimum
	if total, ok := pub.totals[c.bill]; ok && !c.reviewers {
		if bp, ok := data.ShareBPOf(c.exact, total); ok {
			s.ShareBP = &bp
		}
	}
	return s
}

// tally adds a snapshot to the report.
func tally(rep *Report, s data.CountSnapshot) {
	switch {
	case s.Suppressed:
		rep.Suppressed++
	default:
		rep.Published++
	}
	if s.BriefEligible {
		rep.Eligible++
	}
}

// existing returns the snapshot an earlier run wrote for the item in the batch.
// A newer snapshot means the window is behind what is published, which is an
// error: an old batch must not be filled in with today's totals.
func existing(ctx context.Context, d Deps, item data.ItemRef, batch time.Time) (data.CountSnapshot, bool, error) {
	latest, err := d.Ports.Snapshots.LatestSnapshot(ctx, item)
	switch {
	case errors.Is(err, data.ErrNotFound):
		return data.CountSnapshot{}, false, nil
	case err != nil:
		return data.CountSnapshot{}, false, fmt.Errorf("latest snapshot of %s: %w", item, err)
	case latest.Batch.Equal(batch):
		return latest, true, nil
	case latest.Batch.After(batch):
		return data.CountSnapshot{}, false, fmt.Errorf(
			"%s already has batch %s, after the window %s: %w", item, latest.Batch.Format(time.RFC3339),
			batch.Format(time.RFC3339), data.ErrConflict)
	}
	return data.CountSnapshot{}, false, nil
}
