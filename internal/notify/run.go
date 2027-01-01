package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Deps are the ports and helpers of a run.
type Deps struct {
	// Ports holds Signals (to find review events), MySignals, PushSubscriptions,
	// NotifyStates, Keys, and Feed.
	Ports write.BatchPorts
	// Reviews reads suggestions: their author key and their bill.
	Reviews data.ReviewReader
	// FeedStore receives the review events; nil skips that step (the feed is
	// then written by another job).
	FeedStore data.FeedWriter
	Notifier  write.Notifier
	Log       *slog.Logger
	Now       func() time.Time
}

// Options are the per-run flags.
type Options struct {
	// DryRun reports what would be sent; nothing is sent, deleted, or moved.
	DryRun bool
}

// Report is what a run did. It holds counts only: no account, no item.
type Report struct {
	DryRun bool `json:"dry_run"`
	// Events is the number of review events added to the feed.
	Events int `json:"events"`
	// Accounts is the number of accounts with at least one device.
	Accounts int `json:"accounts"`
	// NothingNew counts accounts with no update since their cursor.
	NothingNew int `json:"nothing_new"`
	// Sent counts pushes accepted by a push service; with DryRun, the pushes
	// that would be sent.
	Sent int `json:"sent"`
	// Gone counts subscriptions the push service reported gone, now deleted.
	Gone int `json:"gone"`
	// Errors counts accounts or devices left for the next run.
	Errors int `json:"errors"`
}

// ErrIncomplete is returned with the report when some account or device could
// not be handled; the rest of the run completed.
var ErrIncomplete = errors.New("some accounts or devices were left for the next run")

func (d Deps) withDefaults() (Deps, error) {
	p := d.Ports
	if p.MySignals == nil || p.PushSubscriptions == nil || p.NotifyStates == nil || p.Keys == nil ||
		p.Feed == nil || d.Notifier == nil || d.Reviews == nil {
		return d, fmt.Errorf("notify: ports missing: %w", data.ErrInvalid)
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return d, nil
}

// Run adds the review events to the feed, then, for every account with a
// device, joins the feed since the account's cursor with their own list and
// sends one content-free push to each device when something matches. The
// cursor moves only when every device was reached or reported gone.
func Run(ctx context.Context, d Deps, opts Options) (Report, error) {
	d, err := d.withDefaults()
	if err != nil {
		return Report{}, err
	}
	rep := Report{DryRun: opts.DryRun}
	if d.FeedStore != nil && d.Ports.Signals != nil && !opts.DryRun {
		if rep.Events, err = EmitReviewEvents(ctx, d.Ports.Signals, d.Reviews, d.FeedStore, d.Now()); err != nil {
			return rep, err
		}
	}
	if err := eachAccount(ctx, d, func(acct write.AccountID) {
		rep.Accounts++
		if err := notifyAccount(ctx, d, opts, acct, &rep); err != nil {
			rep.Errors++
			d.Log.WarnContext(ctx, "account left for the next run", "err", err)
		}
	}); err != nil {
		return rep, err
	}
	d.Log.InfoContext(ctx, "notify run", "accounts", rep.Accounts, "sent", rep.Sent, "gone", rep.Gone,
		"nothing_new", rep.NothingNew, "errors", rep.Errors)
	if rep.Errors > 0 {
		return rep, ErrIncomplete
	}
	return rep, nil
}

// eachAccount calls fn for every account that has a device subscription.
func eachAccount(ctx context.Context, d Deps, fn func(write.AccountID)) error {
	cursor := ""
	for {
		page, err := d.Ports.PushSubscriptions.ListAccounts(ctx, data.Page{Limit: scanPage, Cursor: cursor})
		if err != nil {
			return fmt.Errorf("list accounts: %w", err)
		}
		for _, acct := range page.Items {
			fn(acct)
		}
		if page.Next == "" {
			return nil
		}
		cursor = page.Next
	}
}

// notifyAccount handles one account. Its errors carry no account id.
func notifyAccount(ctx context.Context, d Deps, opts Options, acct write.AccountID, rep *Report) error {
	st, err := d.Ports.NotifyStates.Get(ctx, acct)
	if err != nil {
		return fmt.Errorf("notify state: %w", err)
	}
	after, err := ParseCursor(st.LastEventCursor)
	if err != nil {
		after = 0
	}
	feed, err := ReadFeed(ctx, d.Ports.Feed, after)
	if err != nil {
		return err
	}
	if len(feed.Entries) == 0 {
		rep.NothingNew++
		return nil
	}
	mine, err := Interests(ctx, d.Ports.MySignals, d.Ports.Keys, acct)
	if err != nil {
		return err
	}
	hits, err := Match(ctx, d.Reviews, mine, feed.Entries)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		rep.NothingNew++
		return advance(ctx, d, opts, acct, feed.Head)
	}
	failed, err := deliver(ctx, d, opts, acct, rep)
	if err != nil || failed {
		return err // a failed device is counted; the cursor stays so the next run tries again
	}
	return advance(ctx, d, opts, acct, feed.Head)
}

// deliver sends one push to each device of the account and reports whether
// any device failed in a way worth trying again.
func deliver(ctx context.Context, d Deps, opts Options, acct write.AccountID, rep *Report) (failed bool, err error) {
	subs, err := d.Ports.PushSubscriptions.ListForAccount(ctx, acct)
	if err != nil {
		return false, fmt.Errorf("list subscriptions: %w", err)
	}
	for _, sub := range subs {
		if opts.DryRun {
			rep.Sent++
			continue
		}
		switch err := d.Notifier.Send(ctx, sub); {
		case err == nil:
			rep.Sent++
			if err := d.Ports.PushSubscriptions.MarkOK(ctx, sub.ID, d.Now().UTC().Truncate(data.Day)); err != nil {
				d.Log.WarnContext(ctx, "mark ok failed", "err", err)
			}
		case errors.Is(err, write.ErrSubscriptionGone):
			rep.Gone++
			if err := d.Ports.PushSubscriptions.Delete(ctx, sub.ID); err != nil && !errors.Is(err, data.ErrNotFound) {
				return failed, fmt.Errorf("delete gone subscription: %w", err)
			}
		default:
			rep.Errors++
			failed = true
			d.Log.WarnContext(ctx, "push failed", "err", err)
		}
	}
	return failed, nil
}

// advance moves the account's event cursor to head, keeping the read cursor
// as it is now (the person may have read since this run started).
func advance(ctx context.Context, d Deps, opts Options, acct write.AccountID, head int) error {
	if opts.DryRun {
		return nil
	}
	st, err := d.Ports.NotifyStates.Get(ctx, acct)
	if err != nil {
		return fmt.Errorf("notify state: %w", err)
	}
	st.AccountID = acct
	st.LastEventCursor = strconv.Itoa(head)
	if err := d.Ports.NotifyStates.Put(ctx, st); err != nil {
		return fmt.Errorf("save notify state: %w", err)
	}
	return nil
}

// Interests reads the person's own list and builds the author test. The list
// is held only for the call.
func Interests(ctx context.Context, my write.MySignals, keys write.Keys, acct write.AccountID) (Person, error) {
	entries, err := my.List(ctx, acct)
	if err != nil {
		return Person{}, fmt.Errorf("list signals: %w", err)
	}
	return Person{Signals: entries, IsAuthor: AuthorTest(keys, acct)}, nil
}

// AuthorTest returns a function that recomputes HMAC(k_author, account id) at
// the stored key version and compares it with the stored author key.
func AuthorTest(keys write.Keys, acct write.AccountID) func(context.Context, data.Keyed) (bool, error) {
	return func(ctx context.Context, stored data.Keyed) (bool, error) {
		if stored.Hex == "" {
			return false, nil
		}
		got, err := keys.HMAC(ctx, write.KeyAuthor, stored.Version, write.JoinParts(string(acct)))
		if err != nil {
			return false, fmt.Errorf("author key: %w", err)
		}
		return got == stored, nil
	}
}
