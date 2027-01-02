package writeports

import (
	"context"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const portRekeyer = "Rekeyer"

func wrapRekeyer(t timer, n write.Rekeyer) write.Rekeyer {
	if n == nil {
		return nil
	}
	return timedRekeyer{t, n}
}

type timedRekeyer struct {
	t timer
	n write.Rekeyer
}

func (w timedRekeyer) MoveSignals(ctx context.Context, moves []write.KeyMove) (c int, err error) {
	defer w.t.start(ctx, portRekeyer, "MoveSignals", &err)()
	c, err = w.n.MoveSignals(ctx, moves)
	return c, failed("rekeyer move signals", err)
}

func (w timedRekeyer) MoveReviewers(ctx context.Context, moves []write.KeyMove) (c int, err error) {
	defer w.t.start(ctx, portRekeyer, "MoveReviewers", &err)()
	c, err = w.n.MoveReviewers(ctx, moves)
	return c, failed("rekeyer move reviewers", err)
}

func (w timedRekeyer) MoveIdentity(ctx context.Context, p write.Provider, m write.KeyMove) (err error) {
	defer w.t.start(ctx, portRekeyer, "MoveIdentity", &err)()
	return failed("rekeyer move identity", w.n.MoveIdentity(ctx, p, m))
}

func (w timedRekeyer) ResealMySignals(ctx context.Context, version int) (c int, err error) {
	defer w.t.start(ctx, portRekeyer, "ResealMySignals", &err)()
	c, err = w.n.ResealMySignals(ctx, version)
	return c, failed("rekeyer reseal my signals", err)
}

func (w timedRekeyer) ResealPush(ctx context.Context, version int) (c int, err error) {
	defer w.t.start(ctx, portRekeyer, "ResealPush", &err)()
	c, err = w.n.ResealPush(ctx, version)
	return c, failed("rekeyer reseal push", err)
}

func (w timedRekeyer) StaleItems(
	ctx context.Context, version int, p data.Page,
) (r data.Paged[data.ItemRef], err error) {
	defer w.t.start(ctx, portRekeyer, "StaleItems", &err)()
	r, err = w.n.StaleItems(ctx, version, p)
	return r, failed("rekeyer stale items", err)
}

func (w timedRekeyer) StaleBills(ctx context.Context, version int, p data.Page) (r data.Paged[string], err error) {
	defer w.t.start(ctx, portRekeyer, "StaleBills", &err)()
	r, err = w.n.StaleBills(ctx, version, p)
	return r, failed("rekeyer stale bills", err)
}

func (w timedRekeyer) Left(ctx context.Context, v write.StoredVersions) (l write.KeysLeft, err error) {
	defer w.t.start(ctx, portRekeyer, "Left", &err)()
	l, err = w.n.Left(ctx, v)
	return l, failed("rekeyer left", err)
}
