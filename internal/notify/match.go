package notify

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Notification kinds, the values of the contract's Notification.kind that the
// feed events of M2 produce.
const (
	KindRevision   = "revision"
	KindStale      = "stale"
	KindRemoved    = "removed"
	KindReply      = "reply"
	KindNewVersion = "new-version"
	// KindWordingFix and KindSteward tell an author of a steward's action on their suggested edit (M2-24).
	KindWordingFix = "wording-fix"
	KindSteward    = "steward"
)

const (
	suggestionPrefix = "/v1/suggestions/"
	threadPrefix     = "/v1/threads/"
	billPrefix       = "/v1/bills/"
	feedPage         = 200
	// MaxScan bounds how many feed entries one join looks at, so a person who
	// has not read for a long time costs a bounded amount of work.
	MaxScan = 2000
)

// Titles are fixed templates. They never carry user text, an item name, or a
// position (design/08).
func title(kind, address, eventID string) string {
	if kind == KindWordingFix || kind == KindSteward {
		return stewardTitle(eventID)
	}
	if strings.HasPrefix(address, threadPrefix) {
		if kind == KindReply {
			return "A thread you took part in has a new reply"
		}
		return "A comment you wrote was removed"
	}
	switch kind {
	case KindRevision:
		return "A suggested edit you took part in was revised"
	case KindStale:
		return "A suggested edit you took part in no longer matches the latest version"
	case KindRemoved:
		return "A suggested edit you took part in was removed"
	default:
		return "A bill you took part in has a new official version"
	}
}

// stewardTitle is the fixed title of a steward event, by the action kind its id ends with.
func stewardTitle(eventID string) string {
	_, act, _ := strings.Cut(strings.TrimPrefix(eventID, "steward:"), ":")
	_, act, _ = strings.Cut(act, ":")
	switch act {
	case data.StewardActWordingFix:
		return "A steward offered a wording fix to your suggested edit"
	case data.StewardActWellFormed:
		return "A steward marked your suggested edit well formed"
	case data.StewardActReAnchored:
		return "A steward moved your suggested edit to other lines"
	case data.StewardActFlagStale:
		return "A steward flagged that the text your suggested edit anchors to changed"
	}
	return "A steward acted on your suggested edit"
}

// Notification is one update for one person. It is built on request and never
// stored.
type Notification struct {
	ID      string // the feed entry id
	Cursor  string // the feed position, decimal
	Kind    string
	Day     time.Time
	Address string
	Title   string
}

// Person is what a join knows about one person: their own list and how to
// tell whether they wrote a suggestion. Both come from private ports.
type Person struct {
	Signals []write.MySignalEntry
	// IsAuthor reports whether the person wrote the item whose stored author
	// key is given. May be nil: nobody is then an author.
	IsAuthor func(ctx context.Context, stored data.Keyed) (bool, error)
}

// ParseCursor reads a cursor; "" is 0, the start of the feed. A malformed
// cursor is data.ErrInvalid.
func ParseCursor(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(c)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("notification cursor: %w", data.ErrInvalid)
	}
	return n, nil
}

// Feed is a window of the change feed.
type Feed struct {
	// Entries are the entries with Seq greater than the cursor, newest first.
	Entries []data.FeedEntry
	// Head is the Seq of the newest entry, 0 for an empty feed.
	Head int
	// Truncated is set when the scan stopped at MaxScan before the cursor.
	Truncated bool
}

// ReadFeed returns the entries after the feed position after, newest first.
func ReadFeed(ctx context.Context, r data.FeedReader, after int) (Feed, error) {
	var out Feed
	cursor := ""
	for {
		page, err := r.ListFeed(ctx, time.Time{}, data.Page{Limit: feedPage, Cursor: cursor})
		if err != nil {
			return Feed{}, fmt.Errorf("read feed: %w", err)
		}
		for _, e := range page.Items {
			if out.Head == 0 {
				out.Head = e.Seq
			}
			if e.Seq <= after {
				return out, nil
			}
			if len(out.Entries) == MaxScan {
				out.Truncated = true
				return out, nil
			}
			out.Entries = append(out.Entries, e)
		}
		if page.Next == "" {
			return out, nil
		}
		cursor = page.Next
	}
}

// Match returns the entries that concern the person, in the order given.
// Only the person's own list and the suggestions it names are read.
func Match(
	ctx context.Context, reviews data.ReviewReader, p Person, entries []data.FeedEntry,
) ([]Notification, error) {
	m := matcher{reviews: reviews, person: p, supports: map[string]bool{}, bills: map[string]bool{}}
	for _, s := range p.Signals {
		switch s.Item.Kind {
		case data.ItemSupport:
			m.supports[s.Item.ID] = true
		case data.ItemBillSignal, data.ItemMarkupRequest:
			m.bills[s.Item.ID] = true
		case data.ItemRiderTag, data.ItemOpposeReason:
		}
	}
	var out []Notification
	for _, e := range entries {
		kind, ok := notificationKind(e.Kind)
		if !ok {
			continue
		}
		hit, err := m.concerns(ctx, kind, e)
		if err != nil {
			return nil, err
		}
		if hit {
			out = append(out, Notification{
				ID: e.ID, Cursor: strconv.Itoa(e.Seq), Kind: kind, Day: e.Updated, Address: e.Address,
				Title: title(kind, e.Address, e.ID),
			})
		}
	}
	return out, nil
}

func notificationKind(feedKind string) (string, bool) {
	switch feedKind {
	case data.FeedRevision:
		return KindRevision, true
	case data.FeedStale:
		return KindStale, true
	case data.FeedRemoved:
		return KindRemoved, true
	case data.FeedComment:
		return KindReply, true
	case data.FeedVersion:
		return KindNewVersion, true
	case data.FeedWordingFix:
		return KindWordingFix, true
	case data.FeedSteward:
		return KindSteward, true
	}
	return "", false
}

type matcher struct {
	reviews  data.ReviewReader
	person   Person
	supports map[string]bool // suggestion ids the person supports
	bills    map[string]bool // bill ids the person signalled or asked to mark up
	// supportBills holds the bills of supported suggestions, read once.
	supportBills map[string]bool
}

func (m *matcher) concerns(ctx context.Context, kind string, e data.FeedEntry) (bool, error) {
	if kind == KindNewVersion {
		bill, ok := billOfAddress(e.Address)
		if !ok {
			return false, nil
		}
		if m.bills[bill] {
			return true, nil
		}
		return m.supportsInBill(ctx, bill)
	}
	if tid, ok := idAfter(e.Address, threadPrefix); ok {
		if kind != KindReply && kind != KindRemoved {
			return false, nil
		}
		return m.concernsThread(ctx, kind, tid, e.ID)
	}
	id, ok := idAfter(e.Address, suggestionPrefix)
	if !ok {
		return false, nil
	}
	return m.concernsSuggestion(ctx, kind, id)
}

// idAfter returns the single path segment after prefix.
func idAfter(address, prefix string) (string, bool) {
	id, ok := strings.CutPrefix(address, prefix)
	return id, ok && id != "" && !strings.Contains(id, "/")
}

// concernsThread reports whether the person took part in the thread: wrote it
// or any of its comments. A reply leaves out the person who wrote that reply;
// a removal concerns only the person who wrote the removed item. eventID is
// the feed id, "comment:<id>" or "removed:<id>".
func (m *matcher) concernsThread(ctx context.Context, kind, threadID, eventID string) (bool, error) {
	if m.person.IsAuthor == nil || m.reviews == nil {
		return false, nil
	}
	_, itemID, _ := strings.Cut(eventID, ":")
	items, err := m.threadItems(ctx, threadID)
	if err != nil || items == nil {
		return false, err
	}
	for _, it := range items {
		mine, err := m.person.IsAuthor(ctx, it.key)
		if err != nil {
			return false, err
		}
		if mine && (kind == KindRemoved) == (it.id == itemID) {
			return true, nil
		}
	}
	return false, nil
}

// threadItem is the id and author key of the thread or one of its comments.
type threadItem struct {
	id  string
	key data.Keyed
}

// threadItems lists the thread and every comment in it; nil for no such thread.
func (m *matcher) threadItems(ctx context.Context, threadID string) ([]threadItem, error) {
	t, err := m.reviews.GetThread(ctx, threadID)
	if errors.Is(err, data.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read thread: %w", err)
	}
	items := []threadItem{{t.ID, t.AuthorKey}}
	cursor := ""
	for {
		page, err := m.reviews.ListComments(ctx, threadID, data.Page{Limit: scanPage, Cursor: cursor})
		if err != nil {
			return nil, fmt.Errorf("read comments: %w", err)
		}
		for _, c := range page.Items {
			items = append(items, threadItem{c.ID, c.AuthorKey})
		}
		if page.Next == "" {
			return items, nil
		}
		cursor = page.Next
	}
}

// concernsSuggestion reports whether the person supports or wrote the suggestion, or (for a revision) commented
// on it. A steward action concerns only its author.
func (m *matcher) concernsSuggestion(ctx context.Context, kind, id string) (bool, error) {
	steward := kind == KindSteward || kind == KindWordingFix
	if m.supports[id] && !steward {
		return true, nil
	}
	if m.person.IsAuthor == nil || m.reviews == nil {
		return false, nil
	}
	mine, err := m.wroteSuggestion(ctx, id)
	if err != nil || mine || kind != KindRevision {
		return mine, err
	}
	return m.commentedOn(ctx, id)
}

// wroteSuggestion reports whether the person wrote the suggestion.
func (m *matcher) wroteSuggestion(ctx context.Context, id string) (bool, error) {
	sug, err := m.reviews.GetSuggestion(ctx, id)
	if errors.Is(err, data.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read suggestion: %w", err)
	}
	return m.person.IsAuthor(ctx, sug.AuthorKey)
}

// commentedOn reports whether the person wrote a comment on the suggestion's own thread.
func (m *matcher) commentedOn(ctx context.Context, id string) (bool, error) {
	items, err := m.threadItems(ctx, "ts-"+id)
	if err != nil {
		return false, err
	}
	for _, it := range items {
		mine, err := m.person.IsAuthor(ctx, it.key)
		if err != nil || mine {
			return mine, err
		}
	}
	return false, nil
}

// supportsInBill reports whether any suggestion the person supports belongs
// to the bill. The suggestions are read once, on the first new version.
func (m *matcher) supportsInBill(ctx context.Context, bill string) (bool, error) {
	if m.supportBills == nil {
		m.supportBills = map[string]bool{}
		if m.reviews == nil {
			return false, nil
		}
		for id := range m.supports {
			sug, err := m.reviews.GetSuggestion(ctx, id)
			if errors.Is(err, data.ErrNotFound) {
				continue
			}
			if err != nil {
				return false, fmt.Errorf("read suggestion: %w", err)
			}
			m.supportBills[sug.Anchor.Version.Bill.ID()] = true
		}
	}
	return m.supportBills[bill], nil
}

// billOfAddress returns the bill id of "/v1/bills/<bill>/v/<version>".
func billOfAddress(addr string) (string, bool) {
	rest, ok := strings.CutPrefix(addr, billPrefix)
	if !ok {
		return "", false
	}
	bill, _, _ := strings.Cut(rest, "/")
	return bill, bill != ""
}

// ThreadAddress is the canonical address of a comment thread.
func ThreadAddress(id string) string { return threadPrefix + id }

// SuggestionAddress is the canonical address of a suggested edit.
func SuggestionAddress(id string) string { return suggestionPrefix + id }
