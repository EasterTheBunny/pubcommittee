package writeapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// replaceSpy counts the ledger calls a switch makes.
type replaceSpy struct {
	write.Signals

	replaces, withdraws int
	applies             []write.Change
}

func (s *replaceSpy) Apply(ctx context.Context, c write.Change) error {
	s.applies = append(s.applies, c)
	return s.Signals.Apply(ctx, c) //nolint:wrapcheck // a test double passing the call through
}

func (s *replaceSpy) Replace(ctx context.Context, sig write.Signal) error {
	s.replaces++
	return s.Signals.Replace(ctx, sig) //nolint:wrapcheck // a test double passing the call through
}

func (s *replaceSpy) Withdraw(ctx context.Context, key write.SignalKey) error {
	s.withdraws++
	return s.Signals.Withdraw(ctx, key) //nolint:wrapcheck // a test double passing the call through
}

// TestSwitchingABillSignalIsOneAtomicReplace: a batch taken during a switch
// must not miss the person, so a switch is one atomic change that sets the new value
// (and, with an Oppose's reason tags, withdraws them in the same change), never a
// Withdraw and a Create.
func TestSwitchingABillSignalIsOneAtomicReplace(t *testing.T) {
	t.Parallel()
	ports := memwrite.NewPrivatePorts(newKeys(t))
	spy := &replaceSpy{Signals: ports.Signals}
	ports.Signals = spy
	store := memory.New()
	if err := seed.Apply(t.Context(), store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
	e := newEnv(t, envOpts{ports: ports, review: rp})
	c := newClient(t, e, subjTester)
	path := "/v1/signals/bill_signal/" + billPath
	c.do(http.MethodPut, path, `{"value":"support"}`, http.StatusOK)
	spy.applies = nil
	c.do(http.MethodPut, path, `{"value":"oppose"}`, http.StatusOK)
	if len(spy.applies) != 1 || len(spy.applies[0].Set) != 1 || len(spy.applies[0].Withdraw) != 0 ||
		spy.replaces != 0 || spy.withdraws != 0 {
		t.Fatalf("switch made %+v, %d replaces and %d withdraws; want one change that sets one signal",
			spy.applies, spy.replaces, spy.withdraws)
	}
	item := data.ItemRef{Kind: data.ItemBillSignal, ID: billPath}
	if tot := totals(t, e, item); tot.Support != 0 || tot.Oppose != 1 {
		t.Fatalf("after switch: %+v", tot)
	}
}
