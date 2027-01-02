package writeapi_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/rekey"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// rotatedEnv is a write-api before and after a key rotation, on the same
// stores. The re-keying job has not run.
type rotatedEnv struct {
	keys  *conformance.RotatingKeys
	ports write.PrivatePorts
	rp    *writeapi.ReviewPorts
}

func newRotatedEnv(t *testing.T) *rotatedEnv {
	t.Helper()
	keys := conformance.NewRotatingKeys(func(version int) write.Keys {
		k, err := localkeys.New(localkeys.Config{Secret: []byte(secret), Version: version})
		if err != nil {
			t.Error(err)
		}
		return k
	})
	store := memory.New()
	if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	addEligibleBill(t, store)
	return &rotatedEnv{
		keys: keys, ports: memwrite.NewPrivatePorts(keys),
		rp: &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store},
	}
}

// start returns a service started now, with the keys at their current version.
func (r *rotatedEnv) start(t *testing.T) *env {
	t.Helper()
	return newEnv(t, envOpts{ports: r.ports, review: r.rp})
}

func (r *rotatedEnv) left(t *testing.T) write.KeysLeft {
	t.Helper()
	l, err := r.ports.Rekeyer.Left(t.Context(), write.StoredVersions{HMAC: 2, MySignals: 2, Push: 2})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestRotationKeepsPeopleAndSignalsBeforeTheJobRuns: after the key version
// changes and before the re-keying job runs, a person signs in to the account
// they had, cannot be counted twice, can withdraw what they signalled before,
// and keeps their name in a bill.
func TestRotationKeepsPeopleAndSignalsBeforeTheJobRuns(t *testing.T) {
	t.Parallel()
	r := newRotatedEnv(t)
	e := r.start(t)
	c := newClient(t, e, subjTester)
	before := accountOf(t, e, c)
	billSignal := "/v1/signals/bill_signal/" + billPath
	markup := "/v1/markup-requests/" + eligibleBil
	c.do(http.MethodPut, billSignal, `{"value":"support"}`, http.StatusOK)
	c.do(http.MethodPut, markup, `{"reason":"why"}`, http.StatusOK)
	comment := `{"anchor":` + anchorAt("1", "1") + `,"body":"Why this wording?"}`
	name := func(th map[string]any) string { return str(th["root"].(map[string]any), "author_pseudonym") }
	oldThread := c.do(http.MethodPost, "/v1/threads", comment, http.StatusCreated)

	r.keys.Use(2)
	e = r.start(t)
	c = newClient(t, e, subjTester)
	if got := accountOf(t, e, c); got != before {
		t.Fatal("the person signed in to another account after the rotation")
	}
	item := data.ItemRef{Kind: data.ItemBillSignal, ID: billPath}
	c.do(http.MethodPut, billSignal, `{"value":"support"}`, http.StatusOK)
	if tot := totals(t, e, item); tot != (write.Totals{Support: 1}) {
		t.Fatalf("after signalling again: %+v, want one support", tot)
	}
	c.do(http.MethodPut, billSignal, `{"value":"oppose"}`, http.StatusOK)
	if tot := totals(t, e, item); tot != (write.Totals{Oppose: 1}) {
		t.Fatalf("after switching: %+v, want one oppose", tot)
	}
	if n := reviewerCount(t, e, billPath); n != 1 {
		t.Fatalf("reviewers = %d, want 1", n)
	}
	c.do(http.MethodDelete, markup, "", http.StatusNoContent)
	if tot := totals(t, e, data.ItemRef{Kind: data.ItemMarkupRequest, ID: eligibleBil}); tot != (write.Totals{}) {
		t.Fatalf("after withdrawing the request: %+v, want none", tot)
	}
	if got := name(c.do(http.MethodPost, "/v1/threads", comment, http.StatusCreated)); got != name(oldThread) {
		t.Fatalf("name in the bill changed from %q to %q", name(oldThread), got)
	}
	// The author of a comment from before the rotation still owns it.
	c.do(http.MethodDelete, "/v1/comments/"+str(oldThread["root"].(map[string]any), "id"), "", http.StatusNoContent)

	// What the person touched has moved; the job has no signal left to move.
	if l := r.left(t); l.Signals+l.RequestReasons+l.Reviewers+l.Identities != 0 {
		t.Fatalf("rows left = %+v", l)
	}
}

// TestJobAndServiceTogether: the job moves what people have not touched, and
// the service then finds it under the new version alone.
func TestJobAndServiceTogether(t *testing.T) {
	t.Parallel()
	r := newRotatedEnv(t)
	c := newClient(t, r.start(t), subjTester)
	billSignal := "/v1/signals/bill_signal/" + billPath
	c.do(http.MethodPut, billSignal, `{"value":"oppose","reasons":["too-complex"]}`, http.StatusOK)

	r.keys.Use(2)
	rep, err := rekey.Run(t.Context(), r.ports, rekey.Options{Versions: write.KeyRange{Oldest: 1, Current: 2}})
	if err != nil || !rep.Done || rep.SignalsMoved != 2 || rep.After.Identities != 1 {
		t.Fatalf("report = %+v, %v", rep, err)
	}
	e := r.start(t)
	c = newClient(t, e, subjTester)
	c.do(http.MethodDelete, billSignal, "", http.StatusNoContent)
	for _, item := range []data.ItemRef{
		{Kind: data.ItemBillSignal, ID: billPath}, data.ReasonItem(billPath, data.ReasonTooComplex),
	} {
		if tot := totals(t, e, item); tot != (write.Totals{}) {
			t.Fatalf("%s after the withdrawal: %+v, want none", item, tot)
		}
	}
}

// errKeyDisabled is what a disabled key version answers.
var errKeyDisabled = errors.New("key version is disabled")

// disabledOldKeys refuses the first version of every HMAC key.
type disabledOldKeys struct{ write.Keys }

func (d disabledOldKeys) HMAC(ctx context.Context, n write.KeyName, version int, msg []byte) (data.Keyed, error) {
	if version == write.InitialKeyVer {
		return data.Keyed{}, fmt.Errorf("%w: %w", errKeyDisabled, data.ErrUnavailable)
	}
	return d.Keys.HMAC(ctx, n, version, msg) //nolint:wrapcheck // a test double passing the call through
}

// TestSignInFailsWhenAnOlderVersionCannotBeRead: the service cannot tell
// whether the person has an account, so it must not make a second one.
func TestSignInFailsWhenAnOlderVersionCannotBeRead(t *testing.T) {
	t.Parallel()
	r := newRotatedEnv(t)
	newClient(t, r.start(t), subjTester)
	r.keys.Use(2)
	r.ports.Keys = disabledOldKeys{r.keys}
	b := r.start(t).browser()
	if resp := b.signIn(subjTester); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("sign-in: status %d, want 503", resp.StatusCode)
	}
	accounts, err := r.ports.Accounts.List(t.Context(), data.Page{})
	if err != nil || len(accounts.Items) != 1 {
		t.Fatalf("accounts = %d, %v; want the one from before", len(accounts.Items), err)
	}
}
