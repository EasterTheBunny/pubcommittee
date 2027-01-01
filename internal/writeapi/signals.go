package writeapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"unicode/utf8"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

const catalogScanPage = 200

// signalRoutes registers the signal and markup-request routes. They need the
// ledger ports and the review ports (bills, suggestions, official text), so
// they are registered only when both are wired.
func (s *Server) signalRoutes() {
	if s.review.Docs == nil || s.ports.Signals == nil || s.ports.MySignals == nil || s.ports.RequestReasons == nil {
		return
	}
	s.HandleWrite("PUT /v1/signals/{kind}/{id}", s.putSignal)
	s.HandleWrite("DELETE /v1/signals/{kind}/{id}", s.withdrawSignal)
	s.HandleWrite("PUT /v1/markup-requests/{bill}", s.putMarkupRequest)
	s.HandleWrite("DELETE /v1/markup-requests/{bill}", s.withdrawMarkupRequest)
	s.HandleSession("GET /v1/me/signals", s.listMySignals)
}

// signalTarget is what a signal is about, resolved and checked.
type signalTarget struct {
	item data.ItemRef
	bill data.BillRef
}

// resolveSignalTarget checks that the item exists and its bill takes signals
// (review open). A missing item is 404, an invalid id 400, a closed bill 409.
func (s *Server) resolveSignalTarget(ctx context.Context, kind, id string) (signalTarget, error) {
	switch apiv1.SignalKindPath(kind) {
	case apiv1.SignalKindPathSupport:
		return s.supportTarget(ctx, id)
	case apiv1.SignalKindPathBillSignal:
		bill, ok := parseBill(id)
		if !ok {
			return signalTarget{}, refuseInvalid("the id is not a bill id")
		}
		if err := s.requireOpenBill(ctx, bill); err != nil {
			return signalTarget{}, err
		}
		return signalTarget{item: billItem(bill), bill: bill}, nil
	default:
		return signalTarget{}, refuseInvalid("unknown signal kind")
	}
}

func (s *Server) supportTarget(ctx context.Context, id string) (signalTarget, error) {
	if !itemIDPattern.MatchString(id) {
		return signalTarget{}, refuseNotFound()
	}
	x, err := s.review.Reader.GetSuggestion(ctx, id)
	if err != nil {
		return signalTarget{}, fmt.Errorf("get suggestion: %w", err)
	}
	if x.State != "" && x.State != data.ModerationVisible {
		return signalTarget{}, refuseNotFound()
	}
	bill := x.Anchor.Version.Bill
	if err := s.checkOpen(ctx, bill); err != nil {
		return signalTarget{}, err
	}
	return signalTarget{item: data.ItemRef{Kind: data.ItemSupport, ID: x.ID}, bill: bill}, nil
}

// requireOpenBill is 404 for a bill that is not tracked and 409 for one whose
// review is closed.
func (s *Server) requireOpenBill(ctx context.Context, bill data.BillRef) error {
	b, err := s.review.Docs.GetBill(ctx, bill)
	if err != nil {
		return fmt.Errorf("get bill: %w", err)
	}
	if b.ReviewState == data.ReviewClosed {
		return refuseConflict("review of this bill is closed")
	}
	return nil
}

// signalFail writes the failure of a signal route: a refusal, a typed port
// error, or 503; never an error string.
func (s *Server) signalFail(w http.ResponseWriter, r *http.Request, err error) {
	s.reply(w, r, "", nil, err)
}

func receipt(item data.ItemRef, v write.SignalValue) apiv1.SignalReceipt {
	return apiv1.SignalReceipt{
		Item:  apiv1.ItemRef{Kind: apiv1.ItemKind(item.Kind), Id: item.ID},
		Value: apiv1.SignalReceiptValue(v),
	}
}

// putSignal sets the caller's signal on an item. It is idempotent: the same
// value again changes nothing, a different value on a bill replaces the
// earlier one, and a withdrawn signal becomes active again. An Oppose may
// carry reason tags and rider sections; they are written, switched, and
// cleared with the signal in one atomic change (M2-23). The answer carries
// no count.
func (s *Server) putSignal(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.SignalInput
	if !decodeJSON(w, r, &in) {
		return
	}
	kind := r.PathValue("kind")
	val := write.SignalValue(in.Value)
	billKind := kind == string(apiv1.SignalKindPathBillSignal)
	if val != write.SignalSupport && (val != write.SignalOppose || !billKind) {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "this kind of signal takes only support", "")
		return
	}
	t, err := s.resolveSignalTarget(r.Context(), kind, r.PathValue("id"))
	if err == nil {
		err = s.storeSignal(r.Context(), p, t, val, in)
	}
	if err != nil {
		s.signalFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt(t.item, val))
}

// storeSignal checks the reason tags and rider sections of the write, counts the person as a reviewer of the
// bill, and stores the signal; a bill signal goes with its tags in one atomic change.
func (s *Server) storeSignal(
	ctx context.Context, p Principal, t signalTarget, val write.SignalValue, in apiv1.SignalInput,
) error {
	tags, err := s.checkTags(ctx, t, val, in)
	if err != nil {
		return err
	}
	if err := s.noteReviewer(ctx, p.Account.ID, t.bill); err != nil {
		return err
	}
	if t.item.Kind == data.ItemBillSignal {
		return s.setBillSignal(ctx, p, t, val, tags)
	}
	return s.setSignal(ctx, p, t.item, val)
}

// setSignal stores the signal in the ledger and the person's own list. A
// lost race on Create is resolved by reading what the winner stored.
func (s *Server) setSignal(ctx context.Context, p Principal, item data.ItemRef, val write.SignalValue) error {
	key, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, item)
	if err != nil {
		return fmt.Errorf("signal key: %w", err)
	}
	if err := s.ledgerSet(ctx, p, key, item, val); err != nil {
		return err
	}
	if err := s.ports.MySignals.Put(ctx, p.Account.ID, write.MySignalEntry{Item: item, Value: val}); err != nil {
		return fmt.Errorf("my signals: %w", err)
	}
	return nil
}

// ledgerSet writes the signal to the ledger: nothing when the person already
// has this value, a switch of a bill signal as one atomic Replace (a batch
// taken in between must not miss the person), otherwise Create.
func (s *Server) ledgerSet(
	ctx context.Context, p Principal, key write.SignalKey, item data.ItemRef, val write.SignalValue,
) error {
	switching, same, err := s.currentValue(ctx, key, val)
	if err != nil || same {
		return err
	}
	sig := write.Signal{
		Key: key, Item: item, Value: val, TierAtSignal: p.Account.Tier, CreatedDay: s.now().UTC().Truncate(day),
	}
	if switching {
		if err := s.ports.Signals.Replace(ctx, sig); err != nil {
			return fmt.Errorf("replace signal: %w", err)
		}
		return nil
	}
	err = s.ports.Signals.Create(ctx, sig)
	if errors.Is(err, data.ErrConflict) {
		// A concurrent duplicate won: accept it when it has the value asked for.
		got, gerr := s.ports.Signals.Get(ctx, key)
		if gerr == nil && !got.Withdrawn && got.Value == val {
			return nil
		}
		return refuseConflict("the signal changed at the same time; try again")
	}
	if err != nil {
		return fmt.Errorf("create signal: %w", err)
	}
	return nil
}

// currentValue reports whether the person already has the value active (same)
// and whether an active signal with another value is to be switched.
func (s *Server) currentValue(
	ctx context.Context, key write.SignalKey, val write.SignalValue,
) (switching, same bool, err error) {
	cur, err := s.ports.Signals.Get(ctx, key)
	switch {
	case errors.Is(err, data.ErrNotFound):
		return false, false, nil
	case err != nil:
		return false, false, fmt.Errorf("get signal: %w", err)
	case cur.Withdrawn:
		return false, false, nil
	case cur.Value == val:
		return false, true, nil
	}
	return true, false, nil
}

// withdrawSignal withdraws the caller's signal. It answers 204 whether or not
// a signal existed, so the answer reveals nothing; a closed bill answers 409.
func (s *Server) withdrawSignal(w http.ResponseWriter, r *http.Request, p Principal) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	t, err := s.resolveSignalTarget(r.Context(), kind, id)
	var ref refusal
	if errors.Is(err, data.ErrNotFound) || (errors.As(err, &ref) && ref.status == http.StatusNotFound) {
		// The item is gone, removed, or was never there. Clear a support the
		// caller may still hold on a removed suggestion; anything else has none.
		err = nil
		if kind == string(apiv1.SignalKindPathSupport) && itemIDPattern.MatchString(id) {
			err = s.clearSignal(r.Context(), p, data.ItemRef{Kind: data.ItemSupport, ID: id})
		}
		s.done(w, r, err)
		return
	}
	if err == nil && t.item.Kind == data.ItemBillSignal {
		// A withdrawal takes the reason tags and rider picks with it.
		err = s.clearBillSignal(r.Context(), p, t.item)
	} else if err == nil {
		err = s.clearSignal(r.Context(), p, t.item)
	}
	s.done(w, r, err)
}

// clearSignal withdraws the ledger entry and removes the own-list entry; a
// missing one is not an error.
func (s *Server) clearSignal(ctx context.Context, p Principal, item data.ItemRef) error {
	key, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, item)
	if err != nil {
		return fmt.Errorf("signal key: %w", err)
	}
	if err := s.ports.Signals.Withdraw(ctx, key); err != nil && !errors.Is(err, data.ErrNotFound) {
		return fmt.Errorf("withdraw signal: %w", err)
	}
	if err := s.ports.MySignals.Remove(ctx, p.Account.ID, item); err != nil && !errors.Is(err, data.ErrNotFound) {
		return fmt.Errorf("my signals: %w", err)
	}
	return nil
}

// markupItem is the item of a markup request: the bill.
func markupItem(bill data.BillRef) data.ItemRef {
	return data.ItemRef{Kind: data.ItemMarkupRequest, ID: review.BillID(bill)}
}

// eligibleForMarkup is 404 for a bill not in the catalog and 409 for one whose
// markup status is not eligible. The catalog port has no single-entry read,
// so a bill that is already tracked is answered from its own document and
// anything else is found by paging the catalog.
func (s *Server) eligibleForMarkup(ctx context.Context, bill data.BillRef) error {
	if _, err := s.review.Docs.GetBill(ctx, bill); err == nil {
		return refuseConflict("this bill is not eligible for a markup request")
	} else if !errors.Is(err, data.ErrNotFound) {
		return fmt.Errorf("get bill: %w", err)
	}
	cursor := ""
	for {
		pg, err := s.review.Docs.ListCatalog(ctx, data.Page{Cursor: cursor, Limit: catalogScanPage})
		if err != nil {
			return fmt.Errorf("catalog: %w", err)
		}
		for _, e := range pg.Items {
			if e.Bill != bill {
				continue
			}
			if e.MarkupStatus != data.MarkupEligible {
				return refuseConflict("this bill is not eligible for a markup request")
			}
			return nil
		}
		if pg.Next == "" {
			return refuseNotFound()
		}
		cursor = pg.Next
	}
}

// decodeOptionalJSON reads a body that may be omitted. An absent body leaves
// dst alone and reports present false.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) (present, ok bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil || int64(len(raw)) > maxBodyBytes {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the body is not the expected JSON", "")
		return false, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return false, true
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return true, decodeJSON(w, r, dst)
}

// setMarkup stores the markup request signal, and counts the person as a
// reviewer of the bill when configured.
func (s *Server) setMarkup(ctx context.Context, p Principal, bill data.BillRef, item data.ItemRef) error {
	if err := s.noteMarkupReviewer(ctx, p.Account.ID, bill); err != nil {
		return err
	}
	return s.setSignal(ctx, p, item, write.SignalSupport)
}

// putMarkupRequest sets the caller's request that a catalog bill be marked up,
// with an optional private reason. A body that carries a reason (even an
// empty one) sets it; an omitted body leaves an earlier reason as it was.
func (s *Server) putMarkupRequest(w http.ResponseWriter, r *http.Request, p Principal) {
	bill, ok := parseBill(r.PathValue("bill"))
	if !ok {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the id is not a bill id", "")
		return
	}
	var in apiv1.MarkupRequestInput
	present, ok := decodeOptionalJSON(w, r, &in)
	if !ok {
		return
	}
	if in.Reason != nil && utf8.RuneCountInString(*in.Reason) > maxReasonRunes {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the reason is too long", "")
		return
	}
	if err := s.eligibleForMarkup(r.Context(), bill); err != nil {
		s.signalFail(w, r, err)
		return
	}
	item := markupItem(bill)
	if err := s.setMarkup(r.Context(), p, bill, item); err != nil {
		s.signalFail(w, r, err)
		return
	}
	if present && in.Reason != nil {
		if err := s.storeReason(r.Context(), p, bill, item, *in.Reason); err != nil {
			s.signalFail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, receipt(item, write.SignalSupport))
}

// storeReason keeps the reason under the request's signal key, or removes it
// when the reason is empty.
func (s *Server) storeReason(
	ctx context.Context, p Principal, bill data.BillRef, item data.ItemRef, text string,
) error {
	key, err := write.NewSignalKey(ctx, s.ports.Keys, p.Account.ID, item)
	if err != nil {
		return fmt.Errorf("signal key: %w", err)
	}
	if text == "" {
		if err := s.ports.RequestReasons.Delete(ctx, key); err != nil {
			return fmt.Errorf("delete reason: %w", err)
		}
		return nil
	}
	rr := write.RequestReason{Key: key, Bill: bill, Reason: text, CreatedDay: s.now().UTC().Truncate(day)}
	if err := s.ports.RequestReasons.Put(ctx, rr); err != nil {
		return fmt.Errorf("put reason: %w", err)
	}
	return nil
}

// withdrawMarkupRequest withdraws the request and deletes its reason; 204
// whether or not a request existed.
func (s *Server) withdrawMarkupRequest(w http.ResponseWriter, r *http.Request, p Principal) {
	bill, ok := parseBill(r.PathValue("bill"))
	if !ok {
		s.done(w, r, nil)
		return
	}
	item := markupItem(bill)
	err := s.clearSignal(r.Context(), p, item)
	if err == nil {
		var key write.SignalKey
		if key, err = write.NewSignalKey(r.Context(), s.ports.Keys, p.Account.ID, item); err == nil {
			err = s.ports.RequestReasons.Delete(r.Context(), key)
		}
	}
	s.done(w, r, err)
}

// listMySignals returns the caller's own list, decrypted on request.
func (s *Server) listMySignals(w http.ResponseWriter, r *http.Request, p Principal) {
	entries, err := s.ports.MySignals.List(r.Context(), p.Account.ID)
	if err != nil {
		s.log.WarnContext(r.Context(), "my signals failed", "err", err)
		problemFor(w, err)
		return
	}
	out := apiv1.MySignalPage{Items: make([]apiv1.MySignalEntry, 0, len(entries))}
	for _, e := range entries {
		out.Items = append(out.Items, apiv1.MySignalEntry{
			Item:  apiv1.ItemRef{Kind: apiv1.ItemKind(e.Item.Kind), Id: e.Item.ID},
			Value: apiv1.MySignalEntryValue(e.Value),
		})
	}
	writeJSON(w, http.StatusOK, out)
}
