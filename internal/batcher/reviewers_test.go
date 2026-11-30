package batcher_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	testReviewers  = 20
	testSupporters = 5
	testShareBP    = 2500 // 5 of 20
	day            = 24 * time.Hour
)

// withReviewers wires a reviewer record and adds n reviewers to the bill.
func (e *env) withReviewers(t *testing.T, n int) {
	t.Helper()
	if e.deps.Ports.Reviewers == nil {
		e.deps.Ports.Reviewers = memwrite.NewReviewers()
	}
	for range n {
		e.next++
		r := write.Reviewer{
			Key: data.Keyed{Version: 1, Hex: fmt.Sprintf("r%04d", e.next)}, Bill: testBill, FirstDay: batchA().Truncate(day),
		}
		if err := e.deps.Ports.Reviewers.Record(context.Background(), r); err != nil {
			t.Fatalf("record: %v", err)
		}
	}
}

// TestReviewerTotalAndShareArePublishedTogether: the reviewer total is a
// published count and every other count carries its share of it.
func TestReviewerTotalAndShareArePublishedTogether(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bill := markup() // a single count: a bill signal is suppressed with its oppose count
	e.add(t, bill, write.SignalSupport, testSupporters)
	e.withReviewers(t, testReviewers)
	e.run(t, batchA(), false)

	total := e.latest(t, data.ReviewersItem(testBill))
	if total.Suppressed || total.Published != testReviewers || total.ShareBP != nil || total.Bill != testBill {
		t.Fatalf("reviewer total = %+v", total)
	}
	sup := e.latest(t, bill)
	if sup.ShareBP == nil || *sup.ShareBP != testShareBP {
		t.Fatalf("share = %v, want %d", sup.ShareBP, testShareBP)
	}
	pub, err := e.public.LatestSnapshot(context.Background(), data.ReviewersItem(testBill))
	if err != nil || pub.Published != testReviewers {
		t.Fatalf("public reviewer total = %+v, %v", pub, err)
	}
}

// TestShareIsSuppressedWhenEitherSideIsBelowN: a suppressed reviewer total or a
// suppressed count leaves no share, so a suppressed number cannot be derived.
func TestShareIsSuppressedWhenEitherSideIsBelowN(t *testing.T) {
	t.Parallel()
	bill := markup() // a single count: a bill signal is suppressed with its oppose count
	t.Run("few reviewers", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.add(t, bill, write.SignalSupport, testSupporters)
		e.withReviewers(t, testThreshold-1)
		e.run(t, batchA(), false)
		if total := e.latest(t, data.ReviewersItem(testBill)); !total.Suppressed || total.Published != 0 {
			t.Fatalf("total = %+v, want suppressed", total)
		}
		if sup := e.latest(t, bill); sup.Suppressed || sup.ShareBP != nil {
			t.Fatalf("support = %+v, want published without a share", sup)
		}
	})
	t.Run("few supporters", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.add(t, bill, write.SignalSupport, testThreshold-1)
		e.withReviewers(t, testReviewers)
		e.run(t, batchA(), false)
		if sup := e.latest(t, bill); !sup.Suppressed || sup.ShareBP != nil {
			t.Fatalf("support = %+v, want suppressed without a share", sup)
		}
	})
	t.Run("more supporters than reviewers gives no share", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.add(t, bill, write.SignalSupport, testReviewers)
		e.withReviewers(t, testThreshold)
		e.run(t, batchA(), false)
		if sup := e.latest(t, bill); sup.Suppressed || sup.ShareBP != nil {
			t.Fatalf("support = %+v, want published without a share", sup)
		}
	})
}

// TestReviewersWithoutSignalsStillGetATotal: a bill with only comments has a total.
func TestReviewersWithoutSignalsStillGetATotal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.withReviewers(t, testReviewers)
	e.run(t, batchA(), false)
	if total := e.latest(t, data.ReviewersItem(testBill)); total.Published != testReviewers {
		t.Fatalf("total = %+v", total)
	}
}
