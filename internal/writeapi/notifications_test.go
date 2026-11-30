package writeapi_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/notify"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

const testVAPIDPublic = "BPlaceholderPublicKeyForTestsOnlyPlaceholderPublicKeyForTestsOnlyPlaceholderPublicKey"

func notifyEnv(t *testing.T) (*env, *memory.Store) {
	t.Helper()
	store := memory.New()
	if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
	np := &writeapi.NotifyPorts{Feed: store, PublicKey: testVAPIDPublic}
	return newEnv(t, envOpts{review: rp, notify: np}), store
}

func feedEvent(t *testing.T, store *memory.Store, id, kind, sugg string) {
	t.Helper()
	d := data.FeedEntry{
		ID: id, Updated: testDay(), Title: "t", Kind: kind, Address: notify.SuggestionAddress(sugg),
		Meta: data.Meta{Version: 1, AsOf: testDay(), Provenance: data.ProvenanceAuto, ContentClass: data.ContentPlatform},
	}
	if _, err := store.AppendFeed(t.Context(), []data.FeedEntry{d}); err != nil {
		t.Fatal(err)
	}
}

func testDay() time.Time { return time.Date(2026, time.November, 28, 0, 0, 0, 0, time.UTC) }

// TestInboxJoinsOwnListAndOwnItemsWithTheFeed: the supporter and the author
// see the event; an event on an item they did not take part in is absent; the
// read cursor hides what was read.
func TestInboxJoinsOwnListAndOwnItemsWithTheFeed(t *testing.T) {
	t.Parallel()
	e, store := notifyEnv(t)
	author := newClient(t, e, subjTester)
	backer := newClient(t, e, subjSteward)
	mine := newSuggestion(t, author)
	other := newSuggestion(t, author)
	backer.do(http.MethodPut, "/v1/signals/support/"+mine, `{"value":"support"}`, http.StatusOK)

	feedEvent(t, store, "revision:"+mine+":r2", data.FeedRevision, mine)
	feedEvent(t, store, "stale:"+other+":r1", data.FeedStale, other)

	got := backer.do(http.MethodGet, "/v1/me/notifications", "", http.StatusOK)
	items, _ := got["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("supporter sees %v", got)
	}
	first, _ := items[0].(map[string]any)
	if first["kind"] != "revision" || first["address"] != notify.SuggestionAddress(mine) || first["cursor"] != "1" {
		t.Fatalf("notification %v", first)
	}
	if strings.Contains(str(first, "title"), mine) {
		t.Errorf("title repeats an item id: %v", first["title"])
	}
	if own, _ := author.do(http.MethodGet, "/v1/me/notifications", "", http.StatusOK)["items"].([]any); len(own) != 2 {
		t.Fatalf("the author sees both of their items: %v", own)
	}
	backer.do(http.MethodPost, "/v1/me/notifications/read", `{"cursor":"1"}`, http.StatusNoContent)
	again := backer.do(http.MethodGet, "/v1/me/notifications", "", http.StatusOK)
	if items, _ := again["items"].([]any); len(items) != 0 || again["last_read_cursor"] != "1" {
		t.Fatalf("after read: %v", again)
	}
	backer.do(http.MethodPost, "/v1/me/notifications/read", `{"cursor":"99"}`, http.StatusBadRequest)
	backer.do(http.MethodPost, "/v1/me/notifications/read", `{"cursor":"abc"}`, http.StatusBadRequest)
}

func subscriptionBody(t *testing.T, endpoint string) string {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	return `{"endpoint":"` + endpoint + `","keys":{"p256dh":"` + enc.EncodeToString(k.PublicKey().Bytes()) +
		`","auth":"` + enc.EncodeToString(auth) + `"}}`
}

func TestPushSubscriptionsAreStoredPerDeviceAndRemoved(t *testing.T) {
	t.Parallel()
	e, store := notifyEnv(t)
	feedEvent(t, store, "revision:x:r2", data.FeedRevision, "x")
	c := newClient(t, e, subjTester)
	acct := accountOf(t, e, c)

	key := c.do(http.MethodGet, "/v1/push/public-key", "", http.StatusOK)
	if key["public_key"] != testVAPIDPublic {
		t.Fatalf("public key %v", key)
	}
	body := subscriptionBody(t, "https://push.example.com/send/abc")
	id := str(c.do(http.MethodPut, "/v1/me/push-subscriptions", body, http.StatusOK), "id")
	if again := c.do(http.MethodPut, "/v1/me/push-subscriptions", body, http.StatusOK); str(again, "id") != id || id == "" {
		t.Fatalf("same endpoint, other id: %v", again)
	}
	subs, err := e.ports.PushSubscriptions.ListForAccount(t.Context(), acct)
	if err != nil || len(subs) != 1 || subs[0].Endpoint != "https://push.example.com/send/abc" {
		t.Fatalf("stored %+v, %v", subs, err)
	}
	st, err := e.ports.NotifyStates.Get(t.Context(), acct)
	if err != nil || st.LastEventCursor != "1" {
		t.Fatalf("event cursor starts at the feed head: %+v, %v", st, err)
	}
	refusedSubscriptions(t, c)
	removeOnlyOwn(t, e, c, id)
}

// refusedSubscriptions checks that an unsafe endpoint and malformed keys are 400.
func refusedSubscriptions(t *testing.T, c *client) {
	t.Helper()
	for _, bad := range []string{"http://push.example.com/x", "https://127.0.0.1/x", "https://localhost/x"} {
		c.do(http.MethodPut, "/v1/me/push-subscriptions", subscriptionBody(t, bad), http.StatusBadRequest)
	}
	c.do(http.MethodPut, "/v1/me/push-subscriptions",
		`{"endpoint":"https://push.example.com/y","keys":{"p256dh":"AAAA","auth":"AAAA"}}`, http.StatusBadRequest)
}

// removeOnlyOwn checks that another person's delete changes nothing and the owner's removes the device.
func removeOnlyOwn(t *testing.T, e *env, c *client, id string) {
	t.Helper()
	other := newClient(t, e, subjSteward)
	acct := accountOf(t, e, c)
	other.do(http.MethodDelete, "/v1/me/push-subscriptions/"+id, "", http.StatusNoContent)
	if subs, _ := e.ports.PushSubscriptions.ListForAccount(t.Context(), acct); len(subs) != 1 {
		t.Fatalf("another person removed my device")
	}
	c.do(http.MethodDelete, "/v1/me/push-subscriptions/"+id, "", http.StatusNoContent)
	if subs, _ := e.ports.PushSubscriptions.ListForAccount(t.Context(), acct); len(subs) != 0 {
		t.Fatalf("not removed: %+v", subs)
	}
}
