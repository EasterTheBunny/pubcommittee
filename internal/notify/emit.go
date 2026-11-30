package notify

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const scanPage = 200

// EmitReviewEvents appends the change-feed events of M2 that people are
// notified from: a revision of a supported suggestion, a suggestion that
// became stale, and a suggestion that was removed or withdrawn. write-api
// holds no Publisher, so the events are found here from the public review
// documents of the suggestions that have a signal. Every event has a stable
// id, so a repeat run adds nothing. Titles are templates and the entries hold
// no account, no text, and no day finer than the UTC day.
func EmitReviewEvents(
	ctx context.Context, signals write.Signals, reviews data.ReviewReader, feed data.FeedWriter, now time.Time,
) (int, error) {
	var entries []data.FeedEntry
	if sc, ok := reviews.(SuggestionScanner); ok {
		var err error
		if entries, err = scannedEvents(ctx, sc, reviews, now); err != nil {
			return 0, err
		}
		return appendEvents(ctx, feed, entries)
	}
	cursor := ""
	for {
		page, err := signals.ListItems(ctx, data.Page{Limit: scanPage, Cursor: cursor})
		if err != nil {
			return 0, fmt.Errorf("list items: %w", err)
		}
		for _, item := range page.Items {
			if item.Kind != data.ItemSupport {
				continue
			}
			found, err := suggestionEvents(ctx, reviews, item.ID, now)
			if err != nil {
				return 0, err
			}
			entries = append(entries, found...)
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	return appendEvents(ctx, feed, entries)
}

func appendEvents(ctx context.Context, feed data.FeedWriter, entries []data.FeedEntry) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	added, err := feed.AppendFeed(ctx, entries)
	if err != nil {
		return 0, fmt.Errorf("append feed: %w", err)
	}
	return added, nil
}

// SuggestionScanner lists every suggestion. A review store that has it lets the notify job find the events of
// suggestions that have no support (steward actions, revisions after comments) too (M2-24).
type SuggestionScanner interface {
	AllSuggestions(ctx context.Context) ([]data.Suggestion, error)
}

// scannedEvents finds the events of every suggestion the store lists.
func scannedEvents(
	ctx context.Context, sc SuggestionScanner, reviews data.ReviewReader, now time.Time,
) ([]data.FeedEntry, error) {
	all, err := sc.AllSuggestions(ctx)
	if err != nil {
		return nil, fmt.Errorf("all suggestions: %w", err)
	}
	var out []data.FeedEntry
	for _, sug := range all {
		revs, err := reviews.ListRevisions(ctx, sug.ID)
		if err != nil && !errors.Is(err, data.ErrNotFound) {
			return nil, fmt.Errorf("read revisions: %w", err)
		}
		out = append(out, eventsOf(sug, revs, now, false)...)
	}
	return out, nil
}

func suggestionEvents(
	ctx context.Context, reviews data.ReviewReader, id string, now time.Time,
) ([]data.FeedEntry, error) {
	sug, err := reviews.GetSuggestion(ctx, id)
	if errors.Is(err, data.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read suggestion: %w", err)
	}
	revs, err := reviews.ListRevisions(ctx, id)
	if err != nil && !errors.Is(err, data.ErrNotFound) {
		return nil, fmt.Errorf("read revisions: %w", err)
	}
	return eventsOf(sug, revs, now, false), nil
}

// SuggestionEvents lists the events of one suggestion, supported or not, for
// the exports job: its creation, every revision, staleness, and removal. The
// caller sets sug.Stale from the derived state. The ids are those of
// EmitReviewEvents, so a repeat adds nothing.
func SuggestionEvents(sug data.Suggestion, revs []data.SuggestionRevision, now time.Time) []data.FeedEntry {
	return eventsOf(sug, revs, now, true)
}

// ThreadEvents lists the events of one thread: its creation, each reply, and
// the removal of the thread or of a comment. No event holds text or a person.
func ThreadEvents(t data.Thread, comments []data.Comment, now time.Time) []data.FeedEntry {
	addr := ThreadAddress(t.ID)
	today := now.UTC().Truncate(data.Day)
	out := []data.FeedEntry{event("thread:"+t.ID, data.FeedThread, "A comment thread was started", addr, t.Day)}
	if t.State == data.ModerationRemoved || t.State == data.ModerationWithdrawn {
		out = append(out, event("removed:"+t.ID, data.FeedRemoved, "A comment was removed", addr, today))
	}
	for i, c := range comments {
		if i > 0 {
			out = append(out, event("comment:"+c.ID, data.FeedComment, "A comment thread has a new reply", addr, c.Day))
		}
		if c.State == data.ModerationRemoved || c.State == data.ModerationWithdrawn {
			out = append(out, event("removed:"+c.ID, data.FeedRemoved, "A comment was removed", addr, today))
		}
	}
	return out
}

// eventsOf lists the events a suggestion's state implies. With all false, a
// revision counts only when the suggestion had support then (the job-notify
// path); with all true every revision counts and the creation is listed.
func eventsOf(sug data.Suggestion, revs []data.SuggestionRevision, now time.Time, all bool) []data.FeedEntry {
	id, addr := sug.ID, SuggestionAddress(sug.ID)
	today := now.UTC().Truncate(data.Day)
	var out []data.FeedEntry
	if all {
		out = append(out, event("suggestion:"+id, data.FeedSuggestion, "A suggested edit was made", addr, sug.Day))
	}
	for _, r := range revs {
		if r.Revision > 1 && (r.Supported || all) {
			out = append(out, event("revision:"+id+":r"+strconv.Itoa(r.Revision), data.FeedRevision,
				"A suggested edit was revised", addr, r.Day))
		}
	}
	out = append(out, stewardEvents(sug)...)
	if sug.Stale {
		out = append(out, event("stale:"+id+":r"+strconv.Itoa(sug.Revision), data.FeedStale,
			"A suggested edit no longer matches the latest version", addr, today))
	}
	if sug.State == data.ModerationRemoved || sug.State == data.ModerationWithdrawn {
		out = append(out, event("removed:"+id, data.FeedRemoved, "A suggested edit was removed", addr, today))
	}
	return out
}

// stewardEvents lists one event per steward action, so the author is told of each one (M2-24). The id carries the
// kind of the action and no wording.
func stewardEvents(sug data.Suggestion) []data.FeedEntry {
	out := make([]data.FeedEntry, 0, len(sug.StewardActions))
	for i, a := range sug.StewardActions {
		kind, title := data.FeedSteward, "A steward acted on a suggested edit"
		if a.Kind == data.StewardActWordingFix {
			kind, title = data.FeedWordingFix, "A steward offered a wording fix"
		}
		out = append(out, event("steward:"+sug.ID+":"+strconv.Itoa(i+1)+":"+a.Kind, kind, title,
			SuggestionAddress(sug.ID), a.Day))
	}
	return out
}

func event(id, kind, title, addr string, day time.Time) data.FeedEntry {
	d := day.UTC().Truncate(data.Day)
	return data.FeedEntry{
		ID: id, Updated: d, Title: title, Kind: kind, Address: addr,
		Meta: data.Meta{Version: 1, AsOf: d, Provenance: data.ProvenanceAuto, ContentClass: data.ContentPlatform},
	}
}
