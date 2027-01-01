package writeports

import (
	"context"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

func wrapReviewers(t timer, n write.Reviewers) write.Reviewers {
	if n == nil {
		return nil
	}
	return timedReviewers{t, n}
}

type timedReviewers struct {
	t timer
	n write.Reviewers
}

func (w timedReviewers) Record(ctx context.Context, r write.Reviewer) (err error) {
	defer w.t.start(ctx, "Reviewers", "Record", &err)()
	return failed("reviewers record", w.n.Record(ctx, r))
}

func (w timedReviewers) Count(ctx context.Context, bill string, until time.Time) (c int, err error) {
	defer w.t.start(ctx, "Reviewers", "Count", &err)()
	c, err = w.n.Count(ctx, bill, until)
	return c, failed("reviewers count", err)
}

func (w timedReviewers) ListBills(ctx context.Context, p data.Page) (r data.Paged[string], err error) {
	defer w.t.start(ctx, "Reviewers", "ListBills", &err)()
	r, err = w.n.ListBills(ctx, p)
	return r, failed("reviewers list bills", err)
}

func (w timedReviewers) ListForBill(
	ctx context.Context, bill string, p data.Page,
) (r data.Paged[write.Reviewer], err error) {
	defer w.t.start(ctx, "Reviewers", "ListForBill", &err)()
	r, err = w.n.ListForBill(ctx, bill, p)
	return r, failed("reviewers list for bill", err)
}
