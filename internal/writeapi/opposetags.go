package writeapi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// The reason tags and rider picks of an Oppose (M2-23, operator 2026-11-28). A tag is a support-valued signal on
// its own item (`oppose_reason` "<bill>:<reason>", `rider_tag` "<bill>:<section>") under its own signal key
// HMAC(k_signal, account ‖ item): nothing stored links a tag to the person's Oppose or to another of their tags.
// The link exists only here, at write time, where the person's own encrypted list names the tags they hold on
// the bill, so a switch, a withdrawal, or a new set clears the earlier ones in the same atomic ledger change.

// tagSet is the checked reasons and rider sections of an Oppose.
type tagSet struct {
	reasons  []string
	sections []string
}

// tagItems returns the items of the set on a bill.
func (t tagSet) tagItems(billID string) []data.ItemRef {
	out := make([]data.ItemRef, 0, len(t.reasons)+len(t.sections))
	for _, r := range t.reasons {
		out = append(out, data.ReasonItem(billID, r))
	}
	for _, sec := range t.sections {
		out = append(out, data.ItemRef{Kind: data.ItemRiderTag, ID: billID + ":" + sec})
	}
	return out
}

// checkTags validates the reasons and rider sections of a signal write. Only a bill signal's Oppose carries
// them; rider sections need the reason unrelated-riders and must be sections of the latest version. Duplicates
// are dropped.
func (s *Server) checkTags(
	ctx context.Context, t signalTarget, val write.SignalValue, in apiv1.SignalInput,
) (tagSet, error) {
	var tags tagSet
	given := in.Reasons != nil || in.RiderSections != nil
	if !given {
		return tags, nil
	}
	if t.item.Kind != data.ItemBillSignal || val != write.SignalOppose {
		return tags, refuseInvalid("reasons and rider sections go only with an Oppose")
	}
	var err error
	if tags, err = parseTags(in); err != nil {
		return tags, err
	}
	if len(tags.sections) == 0 {
		return tags, nil
	}
	if !slices.Contains(tags.reasons, data.ReasonUnrelatedRiders) {
		return tags, refuseInvalid("rider sections need the reason unrelated-riders")
	}
	return tags, s.requireLatestSections(ctx, t.bill, tags.sections)
}

// parseTags reads the reasons and rider sections of a write, without duplicates.
func parseTags(in apiv1.SignalInput) (tagSet, error) {
	var tags tagSet
	if in.Reasons != nil {
		for _, r := range *in.Reasons {
			if !slices.Contains(data.ReasonTags(), string(r)) {
				return tags, refuseInvalid("a reason is not one of too-complex, unrelated-riders, disagree-with-policy")
			}
			tags.reasons = appendNew(tags.reasons, string(r))
		}
	}
	if in.RiderSections != nil {
		for _, sec := range *in.RiderSections {
			if !sectionPattern.MatchString(sec) {
				return tags, refuseInvalid("a rider section id is not a section id")
			}
			tags.sections = appendNew(tags.sections, sec)
		}
	}
	return tags, nil
}

// appendNew appends v unless the list holds it.
func appendNew(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// requireLatestSections is 400 for a section that is not in the latest official version of the bill.
func (s *Server) requireLatestSections(ctx context.Context, bill data.BillRef, sections []string) error {
	ver, err := s.latestVersion(ctx, bill)
	if err != nil {
		return err
	}
	for _, sec := range sections {
		path := strings.Split(sec, ".")
		if !slices.ContainsFunc(ver.Sections, func(x data.Section) bool { return slices.Equal(x.Path, path) }) {
			return refuseInvalid("a rider section is not in the latest version of this bill")
		}
	}
	return nil
}

// latestVersion reads the latest official version of a bill; 404 when it has none.
func (s *Server) latestVersion(ctx context.Context, bill data.BillRef) (data.OfficialVersion, error) {
	vs, err := s.review.Text.ListVersions(ctx, bill)
	if err != nil {
		return data.OfficialVersion{}, fmt.Errorf("list versions: %w", err)
	}
	if len(vs) == 0 {
		return data.OfficialVersion{}, refuseNotFound()
	}
	ver, err := s.review.Text.GetVersion(ctx, vs[len(vs)-1].Ref)
	if err != nil {
		return data.OfficialVersion{}, fmt.Errorf("get version: %w", err)
	}
	return ver, nil
}

// isTagOf reports whether an item is a reason tag or rider pick on the bill.
func isTagOf(item data.ItemRef, billID string) bool {
	return (item.Kind == data.ItemOpposeReason || item.Kind == data.ItemRiderTag) &&
		strings.HasPrefix(item.ID, billID+":")
}

// ownTags lists the reason tags and rider picks the person holds on the bill, from their own encrypted list.
func (s *Server) ownTags(ctx context.Context, acct write.AccountID, billID string) ([]data.ItemRef, error) {
	entries, err := s.ports.MySignals.List(ctx, acct)
	if err != nil {
		return nil, fmt.Errorf("my signals: %w", err)
	}
	var out []data.ItemRef
	for _, e := range entries {
		if isTagOf(e.Item, billID) {
			out = append(out, e.Item)
		}
	}
	return out, nil
}

// setBillSignal stores the Oppose or Support of a bill together with its tags, in one atomic ledger change:
// the bill signal when it differs, each new tag, and the withdrawal of every earlier tag not in the new set.
func (s *Server) setBillSignal(
	ctx context.Context, p Principal, t signalTarget, val write.SignalValue, tags tagSet,
) error {
	key, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, t.item)
	if err != nil {
		return fmt.Errorf("signal key: %w", err)
	}
	_, same, err := s.currentValue(ctx, key, val)
	if err != nil {
		return err
	}
	have, err := s.ownTags(ctx, p.Account.ID, t.item.ID)
	if err != nil {
		return err
	}
	var ch write.Change
	if !same {
		ch.Set = append(ch.Set, write.Signal{
			Key: key, Item: t.item, Value: val, TierAtSignal: p.Account.Tier, CreatedDay: s.now().UTC().Truncate(day),
		})
	}
	want := tags.tagItems(t.item.ID)
	if err := s.newTags(ctx, p, have, want, &ch); err != nil {
		return err
	}
	dropped, err := s.withdrawKeys(ctx, p, have, want, &ch)
	if err != nil {
		return err
	}
	if len(ch.Set) > 0 || len(ch.Withdraw) > 0 {
		if err := s.ports.Signals.Apply(ctx, ch); err != nil {
			return fmt.Errorf("apply signals: %w", err)
		}
	}
	return s.syncOwnList(ctx, p, write.MySignalEntry{Item: t.item, Value: val}, want, dropped)
}

// newTags adds to ch a signal for each wanted tag the person does not hold yet. A tag carries no tier: nothing
// about the person's account is stored beside it.
func (s *Server) newTags(ctx context.Context, p Principal, have, want []data.ItemRef, ch *write.Change) error {
	today := s.now().UTC().Truncate(day)
	for _, it := range want {
		if slices.Contains(have, it) {
			continue
		}
		k, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, it)
		if err != nil {
			return fmt.Errorf("signal key: %w", err)
		}
		ch.Set = append(ch.Set, write.Signal{Key: k, Item: it, Value: write.SignalSupport, CreatedDay: today})
	}
	return nil
}

// withdrawKeys adds to ch the withdrawal of each held tag that is not wanted, and returns those items.
func (s *Server) withdrawKeys(
	ctx context.Context, p Principal, have, want []data.ItemRef, ch *write.Change,
) ([]data.ItemRef, error) {
	var dropped []data.ItemRef
	for _, it := range have {
		if slices.Contains(want, it) {
			continue
		}
		k, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, it)
		if err != nil {
			return nil, fmt.Errorf("signal key: %w", err)
		}
		ch.Withdraw = append(ch.Withdraw, k)
		dropped = append(dropped, it)
	}
	return dropped, nil
}

// syncOwnList writes the person's own list to match: the bill entry (when given), the tags they now hold, and
// without the tags dropped. A missing entry to remove is not an error.
func (s *Server) syncOwnList(
	ctx context.Context, p Principal, bill write.MySignalEntry, want, dropped []data.ItemRef,
) error {
	if err := s.ports.MySignals.Put(ctx, p.Account.ID, bill); err != nil {
		return fmt.Errorf("my signals: %w", err)
	}
	for _, it := range want {
		entry := write.MySignalEntry{Item: it, Value: write.SignalSupport}
		if err := s.ports.MySignals.Put(ctx, p.Account.ID, entry); err != nil {
			return fmt.Errorf("my signals: %w", err)
		}
	}
	for _, it := range dropped {
		if err := s.removeOwn(ctx, p, it); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) removeOwn(ctx context.Context, p Principal, it data.ItemRef) error {
	if err := s.ports.MySignals.Remove(ctx, p.Account.ID, it); err != nil && !errors.Is(err, data.ErrNotFound) {
		return fmt.Errorf("my signals: %w", err)
	}
	return nil
}

// clearBillSignal withdraws the person's signal on the bill and every reason tag and rider pick they hold on it,
// in one atomic ledger change, and removes them from the own list.
func (s *Server) clearBillSignal(ctx context.Context, p Principal, item data.ItemRef) error {
	key, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, item)
	if err != nil {
		return fmt.Errorf("signal key: %w", err)
	}
	have, err := s.ownTags(ctx, p.Account.ID, item.ID)
	if err != nil {
		return err
	}
	ch := write.Change{Withdraw: []write.SignalKey{key}}
	dropped, err := s.withdrawKeys(ctx, p, have, nil, &ch)
	if err != nil {
		return err
	}
	if err := s.ports.Signals.Apply(ctx, ch); err != nil {
		return fmt.Errorf("apply signals: %w", err)
	}
	for _, it := range append(dropped, item) {
		if err := s.removeOwn(ctx, p, it); err != nil {
			return err
		}
	}
	return nil
}

// billItem is the item of a bill-level signal.
func billItem(bill data.BillRef) data.ItemRef {
	return data.ItemRef{Kind: data.ItemBillSignal, ID: review.BillID(bill)}
}
