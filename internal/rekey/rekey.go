// Package rekey is the re-keying job of a key rotation: it moves every stored
// row it can from older key versions to the current one (the procedure is in
// internal/adapters/kmsgcp/AGENTS.md).
//
// A signal or reviewer row does not say whose it is, so its new key can only
// be computed from the person's side: for each account the job takes the items
// of the person's own encrypted list, and for reviewers every bill, computes
// the old and the new key, and moves the row stored under the old one. The
// link between an account and its rows exists in memory only. All moves of a
// run are applied together, ordered by new key, never account by account, so
// neither the order nor the transaction of the rows shows which belong to one
// person. Reports and logs hold counts only.
package rekey

import (
	"context"
	"errors"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// listPage is the page size of every listing.
const listPage = 200

// ErrRowsLeft is returned when rows the job should have moved are still at an
// older version, so that version must stay enabled.
var ErrRowsLeft = errors.New("rows are left at an older key version")

// Options are the options of one run.
type Options struct {
	// Versions are the version to move rows to and the lowest version to look for.
	Versions write.KeyRange
	// DryRun counts the rows left and changes nothing.
	DryRun bool
}

// Report is the result of a run: counts only, never an account or an item.
type Report struct {
	DryRun         bool           `json:"dry_run"`
	Version        int            `json:"version"`
	OldestVersion  int            `json:"oldest_version"`
	Accounts       int            `json:"accounts"`
	SignalsMoved   int            `json:"signals_moved"`
	ReviewersMoved int            `json:"reviewers_moved"`
	ListsResealed  int            `json:"lists_resealed"`
	PushResealed   int            `json:"push_resealed"`
	Before         write.KeysLeft `json:"before"`
	After          write.KeysLeft `json:"after"`
	Done           bool           `json:"done"`
}

// Run moves the rows and counts what is left. It can be repeated, and can run
// beside write-api once every instance uses the new version. ErrRowsLeft when
// rows remain that it should have moved.
func Run(ctx context.Context, p write.PrivatePorts, o Options) (Report, error) {
	rep := Report{DryRun: o.DryRun, Version: o.Versions.Current, OldestVersion: o.Versions.Oldest}
	want, err := storedVersions(ctx, p.Keys, o.Versions.Current)
	if err != nil {
		return rep, err
	}
	if rep.Before, err = p.Rekeyer.Left(ctx, want); err != nil {
		return rep, fmt.Errorf("count rows left: %w", err)
	}
	if !o.DryRun {
		if err := moveAll(ctx, p, o.Versions, want, &rep); err != nil {
			return rep, err
		}
	}
	if rep.After, err = p.Rekeyer.Left(ctx, want); err != nil {
		return rep, fmt.Errorf("count rows left: %w", err)
	}
	rep.Done = rep.After.Done()
	if !o.DryRun && !rep.Done {
		return rep, ErrRowsLeft
	}
	return rep, nil
}

// storedVersions finds the version each encryption key seals with now: it can
// differ from the HMAC version, and the key service alone knows it. It also
// fails early when the keys are not at the version the run was asked for.
func storedVersions(ctx context.Context, k write.Keys, version int) (write.StoredVersions, error) {
	probe, err := k.HMAC(ctx, write.KeySignal, write.CurrentKeyVer, []byte("probe"))
	if err != nil {
		return write.StoredVersions{}, fmt.Errorf("current key: %w", err)
	}
	if probe.Version != version {
		return write.StoredVersions{}, fmt.Errorf("keys are at version %d, not %d: %w",
			probe.Version, version, data.ErrInvalid)
	}
	lists, err := k.Encrypt(ctx, write.KeyMySignals, []byte("probe"))
	if err != nil {
		return write.StoredVersions{}, fmt.Errorf("own list key: %w", err)
	}
	push, err := k.Encrypt(ctx, write.KeyPush, []byte("probe"))
	if err != nil {
		return write.StoredVersions{}, fmt.Errorf("push key: %w", err)
	}
	return write.StoredVersions{HMAC: version, MySignals: lists.Version, Push: push.Version}, nil
}

// moveAll moves the signals and reviewers, then seals the encrypted rows again.
func moveAll(
	ctx context.Context, p write.PrivatePorts, v write.KeyRange, want write.StoredVersions, rep *Report,
) error {
	accounts, err := all(ctx, p.Accounts.List)
	if err != nil {
		return fmt.Errorf("list accounts: %w", err)
	}
	rep.Accounts = len(accounts)
	m := mover{ports: p, versions: v, accounts: accounts}
	if rep.SignalsMoved, err = m.signals(ctx); err != nil {
		return err
	}
	if rep.ReviewersMoved, err = m.reviewers(ctx); err != nil {
		return err
	}
	if rep.ListsResealed, err = p.Rekeyer.ResealMySignals(ctx, want.MySignals); err != nil {
		return fmt.Errorf("own lists: %w", err)
	}
	if rep.PushResealed, err = p.Rekeyer.ResealPush(ctx, want.Push); err != nil {
		return fmt.Errorf("push subscriptions: %w", err)
	}
	return nil
}

// mover computes the moves of every account. It calls the key service twice
// per account and candidate row, one call at a time.
type mover struct {
	ports    write.PrivatePorts
	versions write.KeyRange
	accounts []write.AccountID
}

// signals moves the signals on the people's own lists, then tries every
// account on the items that still have an old signal: one whose own list was
// never written, because the request failed half way.
func (m mover) signals(ctx context.Context) (int, error) {
	listed, err := m.signalPass(ctx, m.listedItems)
	if err != nil {
		return 0, err
	}
	rest, err := m.signalPass(ctx, allItems)
	return listed + rest, err
}

// allItems picks every stale item, whoever the account is.
func allItems(_ context.Context, _ write.AccountID, stale []data.ItemRef) ([]data.ItemRef, error) {
	return stale, nil
}

// signalPass moves the stale signals of the items that pick names for each account.
func (m mover) signalPass(
	ctx context.Context,
	pick func(ctx context.Context, a write.AccountID, stale []data.ItemRef) ([]data.ItemRef, error),
) (int, error) {
	stale, err := all(ctx, func(ctx context.Context, p data.Page) (data.Paged[data.ItemRef], error) {
		return m.ports.Rekeyer.StaleItems(ctx, m.versions.Current, p)
	})
	if err != nil {
		return 0, fmt.Errorf("list stale items: %w", err)
	}
	if len(stale) == 0 {
		return 0, nil
	}
	var moves []write.KeyMove
	for _, a := range m.accounts {
		items, err := pick(ctx, a, stale)
		if err != nil {
			return 0, err
		}
		for _, item := range items {
			_, mv, err := write.SignalKeyMoves(ctx, m.ports.Keys, m.versions.Oldest, a, item)
			if err != nil {
				return 0, fmt.Errorf("signal moves: %w", err)
			}
			moves = append(moves, mv...)
		}
	}
	n, err := m.ports.Rekeyer.MoveSignals(ctx, moves)
	if err != nil {
		return 0, fmt.Errorf("signals: %w", err)
	}
	return n, nil
}

// listedItems returns the stale items on the account's own list.
func (m mover) listedItems(ctx context.Context, a write.AccountID, stale []data.ItemRef) ([]data.ItemRef, error) {
	entries, err := m.ports.MySignals.List(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("own list: %w", err)
	}
	set := make(map[data.ItemRef]struct{}, len(stale))
	for _, it := range stale {
		set[it] = struct{}{}
	}
	var out []data.ItemRef
	for _, e := range entries {
		if _, ok := set[e.Item]; ok {
			out = append(out, e.Item)
		}
	}
	return out, nil
}

// reviewers moves the reviewer rows. Nothing lists the bills a person took
// part in, so every account is tried on every bill that has an old row.
func (m mover) reviewers(ctx context.Context) (int, error) {
	bills, err := all(ctx, func(ctx context.Context, p data.Page) (data.Paged[string], error) {
		return m.ports.Rekeyer.StaleBills(ctx, m.versions.Current, p)
	})
	if err != nil {
		return 0, fmt.Errorf("list stale bills: %w", err)
	}
	var moves []write.KeyMove
	for _, bill := range bills {
		for _, a := range m.accounts {
			_, mv, err := write.ReviewerKeyMoves(ctx, m.ports.Keys, m.versions.Oldest, a, bill)
			if err != nil {
				return 0, fmt.Errorf("reviewer moves: %w", err)
			}
			moves = append(moves, mv...)
		}
	}
	n, err := m.ports.Rekeyer.MoveReviewers(ctx, moves)
	if err != nil {
		return 0, fmt.Errorf("reviewers: %w", err)
	}
	return n, nil
}

// all reads every page of a listing.
func all[T any](
	ctx context.Context, list func(ctx context.Context, p data.Page) (data.Paged[T], error),
) ([]T, error) {
	var out []T
	p := data.Page{Limit: listPage}
	for {
		pg, err := list(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, pg.Items...)
		if pg.Next == "" {
			return out, nil
		}
		p.Cursor = pg.Next
	}
}
