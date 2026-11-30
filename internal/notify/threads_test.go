package notify_test

import (
	"context"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/notify"
)

// thread stores a thread by alice with a reply by bob.
func (e *env) thread(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	anchor := data.Anchor{Version: data.VersionRef{Bill: billRef(1), Version: "ih"}, Section: []string{"1"}, From: 1, To: 1}
	th := data.Thread{ID: "thr-1", Anchor: anchor, AuthorKey: e.author(alice), Day: today()}
	root := data.Comment{ID: "c-1", ThreadID: "thr-1", AuthorKey: e.author(alice), Body: "x", Day: today()}
	if err := e.store.CreateThread(ctx, th, root); err != nil {
		t.Fatal(err)
	}
	reply := data.Comment{ID: "c-2", ThreadID: "thr-1", AuthorKey: e.author(bob), Body: "y", Day: today()}
	if err := e.store.AddComment(ctx, reply); err != nil {
		t.Fatal(err)
	}
}

func TestRepliesReachThreadParticipantsButNotTheReplier(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.thread(t)
	e.feed(feedEntry("comment:c-2", data.FeedComment, notify.ThreadAddress("thr-1")))
	e.wantKinds(alice, 0, notify.KindReply)
	e.wantKinds(bob, 0)
	e.wantKinds(carol, 0)
	got := e.match(alice, 0)
	if strings.Contains(got[0].Title, "thr-1") || strings.Contains(got[0].Title, "c-2") {
		t.Errorf("title %q names an item", got[0].Title)
	}
}

func TestRemovalOfAReplyReachesItsAuthorOnly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.thread(t)
	e.feed(feedEntry("removed:c-2", data.FeedRemoved, notify.ThreadAddress("thr-1")))
	e.wantKinds(bob, 0, notify.KindRemoved)
	e.wantKinds(alice, 0)
}

func TestSuggestionEventsCoverUnsupportedSuggestionsAndThreadEvents(t *testing.T) {
	t.Parallel()
	s := data.Suggestion{ID: "s-1", Day: today(), Revision: 2, State: data.ModerationRemoved, Stale: true}
	revs := []data.SuggestionRevision{{SuggestionID: "s-1", Revision: 1}, {SuggestionID: "s-1", Revision: 2, Day: today()}}
	ids := map[string]bool{}
	for _, f := range notify.SuggestionEvents(s, revs, today()) {
		ids[f.ID] = true
	}
	for _, want := range []string{"suggestion:s-1", "revision:s-1:r2", "stale:s-1:r2", "removed:s-1"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, ids)
		}
	}
	th := data.Thread{ID: "thr-1", Day: today(), State: data.ModerationRemoved}
	cs := []data.Comment{{ID: "c-1"}, {ID: "c-2", Day: today(), State: data.ModerationRemoved}}
	got := map[string]bool{}
	for _, f := range notify.ThreadEvents(th, cs, today()) {
		got[f.ID] = true
		if f.Address != notify.ThreadAddress("thr-1") {
			t.Errorf("entry %+v address", f)
		}
	}
	for _, want := range []string{"thread:thr-1", "removed:thr-1", "comment:c-2", "removed:c-2"} {
		if !got[want] {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if got["comment:c-1"] {
		t.Error("the root comment is not a reply")
	}
}
