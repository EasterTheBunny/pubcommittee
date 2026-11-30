package writeapi

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/notify"
)

const (
	defaultInboxLimit = 50
	maxInboxLimit     = 200
	maxDevices        = 10
	p256dhLen         = 65 // an uncompressed P-256 point
	authSecretLen     = 16
	maxCursorLen      = 1024
	beyondFeed        = 1 << 30 // a feed position after the newest entry: the read returns only the head
)

// NotifyPorts are what the inbox and the push routes need besides the
// private ports: the public change feed, and the VAPID public key. The
// private key is never here; only job-notify holds it.
type NotifyPorts struct {
	Feed data.FeedReader
	// PublicKey is the VAPID public key, base64url, served to browsers.
	PublicKey string
}

// setNotify checks the ports and registers the inbox and push routes. They
// also need the review reader (to find a bill or an author) and the private
// ports of a person's list, subscriptions, and cursors.
func (s *Server) setNotify(np *NotifyPorts) error {
	if np == nil {
		return nil
	}
	p := s.ports
	if np.Feed == nil || np.PublicKey == "" || s.review.Reader == nil ||
		p.MySignals == nil || p.PushSubscriptions == nil || p.NotifyStates == nil {
		return fmt.Errorf("writeapi: notification ports missing: %w", data.ErrInvalid)
	}
	s.notifyPorts = *np
	s.HandleSession("GET /v1/me/notifications", s.listNotifications)
	s.HandleWrite("POST /v1/me/notifications/read", s.markNotificationsRead)
	s.HandleWrite("PUT /v1/me/push-subscriptions", s.putPushSubscription)
	s.HandleWrite("DELETE /v1/me/push-subscriptions/{id}", s.deletePushSubscription)
	s.mux.HandleFunc("GET /v1/push/public-key", s.getPushPublicKey)
	return nil
}

// getPushPublicKey serves the VAPID public key to anyone; it holds nothing
// private, so it needs no session, only the auth-class rate limit.
func (s *Server) getPushPublicKey(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, classAuth, s.clientID(r)) {
		return
	}
	writeJSON(w, http.StatusOK, apiv1.PushPublicKey{PublicKey: s.notifyPorts.PublicKey})
}

// listNotifications joins the person's own list and items with the feed
// entries after their read cursor, in memory, newest first. Nothing joined is
// stored.
func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request, p Principal) {
	ctx := r.Context()
	limit, before, ok := inboxPage(w, r)
	if !ok {
		return
	}
	st, err := s.ports.NotifyStates.Get(ctx, p.Account.ID)
	if err != nil {
		s.log.WarnContext(ctx, "notify state failed", "err", err)
		problemFor(w, err)
		return
	}
	after, err := notify.ParseCursor(st.LastReadCursor)
	if err != nil {
		after = 0
	}
	feed, err := notify.ReadFeed(ctx, s.notifyPorts.Feed, after)
	if err != nil {
		s.log.WarnContext(ctx, "feed failed", "err", err)
		problemFor(w, err)
		return
	}
	hits, err := s.join(ctx, p.Account.ID, feed.Entries)
	if err != nil {
		s.log.WarnContext(ctx, "notification join failed", "err", err)
		problemFor(w, err)
		return
	}
	var out apiv1.NotificationPage
	if st.LastReadCursor != "" {
		out.LastReadCursor = &st.LastReadCursor
	}
	out.Items, out.Next = pageOf(hits, before, limit, s.now().UTC())
	writeJSON(w, http.StatusOK, out)
}

// pageOf takes up to limit notifications with a feed position before the
// cursor (all when before is 0) and the cursor of the next page.
func pageOf(hits []notify.Notification, before, limit int, now time.Time) ([]apiv1.Notification, *string) {
	items := make([]apiv1.Notification, 0, limit)
	for _, n := range hits {
		seq, _ := strconv.Atoi(n.Cursor)
		if before > 0 && seq >= before {
			continue
		}
		if len(items) == limit {
			next := items[len(items)-1].Cursor
			return items, &next
		}
		items = append(items, apiv1.Notification{
			Version: 1, AsOf: now, Provenance: apiv1.ProvenanceAuto, ContentClass: apiv1.TrustedContentClassPlatform,
			Id: n.ID, Cursor: n.Cursor, Kind: apiv1.NotificationKind(n.Kind),
			Day: openapi_types.Date{Time: n.Day}, Address: n.Address, Title: n.Title,
		})
	}
	return items, nil
}

// join matches the feed entries with the person's own list and items, in memory.
func (s *Server) join(
	ctx context.Context, acct write.AccountID, entries []data.FeedEntry,
) ([]notify.Notification, error) {
	mine, err := notify.Interests(ctx, s.ports.MySignals, s.ports.Keys, acct)
	if err != nil {
		return nil, fmt.Errorf("interests: %w", err)
	}
	hits, err := notify.Match(ctx, s.review.Reader, mine, entries)
	if err != nil {
		return nil, fmt.Errorf("match: %w", err)
	}
	return hits, nil
}

// inboxPage reads limit and cursor; a cursor is the feed position of the
// last entry of the previous page. It answers 400 itself.
func inboxPage(w http.ResponseWriter, r *http.Request) (limit, before int, ok bool) {
	limit = defaultInboxLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxInboxLimit {
			writeProblem(w, http.StatusBadRequest, typeInvalid, "limit must be 1 to 200", "")
			return 0, 0, false
		}
		limit = n
	}
	if c := r.URL.Query().Get("cursor"); c != "" {
		n, err := notify.ParseCursor(c)
		if err != nil || len(c) > maxCursorLen {
			writeProblem(w, http.StatusBadRequest, typeInvalid, "the cursor is not one this service gave", "")
			return 0, 0, false
		}
		before = n
	}
	return limit, before, true
}

// markNotificationsRead moves the read cursor forward to a feed position the
// feed has reached. It never moves back.
func (s *Server) markNotificationsRead(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.ReadCursorInput
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	pos, err := notify.ParseCursor(in.Cursor)
	if err != nil || pos == 0 || len(in.Cursor) > maxCursorLen {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the cursor is not one this service gave", "")
		return
	}
	head, err := notify.ReadFeed(ctx, s.notifyPorts.Feed, pos)
	if err != nil {
		problemFor(w, err)
		return
	}
	if pos > head.Head {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the cursor is not one this service gave", "")
		return
	}
	st, err := s.ports.NotifyStates.Get(ctx, p.Account.ID)
	if err != nil {
		problemFor(w, err)
		return
	}
	if old, _ := notify.ParseCursor(st.LastReadCursor); pos > old {
		st.AccountID, st.LastReadCursor = p.Account.ID, strconv.Itoa(pos)
		if err := s.ports.NotifyStates.Put(ctx, st); err != nil {
			problemFor(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// putPushSubscription stores this device's subscription, encrypted by the
// adapter. The same endpoint gives the same id. A new subscription starts its
// event cursor at the head of the feed, so a device is told about what
// happens after it opted in, not about the past.
func (s *Server) putPushSubscription(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.PushSubscriptionInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if !validSubscription(in) {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the subscription is not valid", "")
		return
	}
	ctx := r.Context()
	subs, err := s.ports.PushSubscriptions.ListForAccount(ctx, p.Account.ID)
	if err != nil {
		s.log.WarnContext(ctx, "list subscriptions failed", "err", err)
		problemFor(w, err)
		return
	}
	id := deviceID(subs, in.Endpoint)
	if id == "" {
		if len(subs) >= maxDevices {
			writeProblem(w, http.StatusConflict, typeConflict, "too many devices; remove one first", "")
			return
		}
		if id, err = itemID("p"); err != nil {
			problemFor(w, err)
			return
		}
	}
	today := s.now().UTC().Truncate(day)
	err = s.ports.PushSubscriptions.Put(ctx, write.PushSubscription{
		ID: id, AccountID: p.Account.ID, Endpoint: in.Endpoint,
		P256DH: strings.TrimRight(in.Keys.P256dh, "="), Auth: strings.TrimRight(in.Keys.Auth, "="),
		CreatedDay: today, LastOKDay: today,
	})
	if err != nil {
		s.log.WarnContext(ctx, "store subscription failed", "err", err)
		problemFor(w, err)
		return
	}
	if err := s.startEventCursor(r, p.Account.ID); err != nil {
		s.log.WarnContext(ctx, "start event cursor failed", "err", err)
		problemFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apiv1.PushSubscription{Id: id})
}

// deviceID returns the id of the subscription with the endpoint, or "".
func deviceID(subs []write.PushSubscription, endpoint string) string {
	for _, sub := range subs {
		if sub.Endpoint == endpoint {
			return sub.ID
		}
	}
	return ""
}

// startEventCursor sets an empty event cursor to the head of the feed.
func (s *Server) startEventCursor(r *http.Request, acct write.AccountID) error {
	ctx := r.Context()
	st, err := s.ports.NotifyStates.Get(ctx, acct)
	if err != nil {
		return fmt.Errorf("notify state: %w", err)
	}
	if st.LastEventCursor != "" {
		return nil
	}
	feed, err := notify.ReadFeed(ctx, s.notifyPorts.Feed, beyondFeed)
	if err != nil {
		return fmt.Errorf("feed head: %w", err)
	}
	st.AccountID, st.LastEventCursor = acct, strconv.Itoa(feed.Head)
	if feed.Head == 0 {
		st.LastEventCursor = ""
	}
	if err := s.ports.NotifyStates.Put(ctx, st); err != nil {
		return fmt.Errorf("save notify state: %w", err)
	}
	return nil
}

// deletePushSubscription removes one of the person's own devices. An id that
// is not theirs is the same answer as one that does not exist.
func (s *Server) deletePushSubscription(w http.ResponseWriter, r *http.Request, p Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	subs, err := s.ports.PushSubscriptions.ListForAccount(ctx, p.Account.ID)
	if err != nil {
		s.log.WarnContext(ctx, "list subscriptions failed", "err", err)
		problemFor(w, err)
		return
	}
	for _, sub := range subs {
		if sub.ID != id {
			continue
		}
		if err := s.ports.PushSubscriptions.Delete(ctx, id); err != nil && !errors.Is(err, data.ErrNotFound) {
			s.log.WarnContext(ctx, "delete subscription failed", "err", err)
			problemFor(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// validSubscription checks the endpoint and both keys: p256dh is an
// uncompressed P-256 point and auth is 16 bytes, base64url.
func validSubscription(in apiv1.PushSubscriptionInput) bool {
	if write.ValidatePushEndpoint(in.Endpoint) != nil {
		return false
	}
	k, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(in.Keys.P256dh, "="))
	if err != nil || len(k) != p256dhLen || k[0] != 4 {
		return false
	}
	a, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(in.Keys.Auth, "="))
	return err == nil && len(a) == authSecretLen
}
