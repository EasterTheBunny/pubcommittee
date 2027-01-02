package writeports_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/telemetry"
	"github.com/easterthebunny/pubcommittee/internal/telemetry/writeports"
)

const (
	testSecret   = "0123456789abcdef0123456789abcdef" // 32 bytes, the shortest localkeys accepts
	testAdapter  = "memwrite"
	testDuration = "pubcommittee.data.operation.duration"
)

// testDay is UTC midnight of the test day.
func testDay() time.Time { return time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC) }

// testNow is an instant on the test day.
func testNow() time.Time { return testDay().Add(time.Hour) }

func newInstruments(t *testing.T) (*telemetry.Instruments, *sdkmetric.ManualReader) {
	t.Helper()
	r := sdkmetric.NewManualReader()
	tel, err := telemetry.Setup(telemetry.Options{ServiceName: "test", Reader: r})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	return tel.Instruments, r
}

func newKeys(t *testing.T) *localkeys.Keys {
	t.Helper()
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(testSecret)})
	if err != nil {
		t.Fatalf("localkeys: %v", err)
	}
	return keys
}

// recorded reports whether the operation duration histogram has a point for
// the port and operation.
func recorded(t *testing.T, r *sdkmetric.ManualReader, port, op string) bool {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != testDuration {
				continue
			}
			hist, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("unexpected data %T", m.Data)
			}
			for _, dp := range hist.DataPoints {
				p, _ := dp.Attributes.Value(attribute.Key("pubcommittee.port"))
				o, _ := dp.Attributes.Value(attribute.Key("pubcommittee.operation"))
				if p.AsString() == port && o.AsString() == op {
					return true
				}
			}
		}
	}
	return false
}

// checkSame fails when the wrapped and base results differ.
func checkSame[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

// checkAccountsAndSessions runs account and session operations through the
// wrapper and the base, and compares the results.
func checkAccountsAndSessions(t *testing.T, wrapped, base write.PrivatePorts) {
	t.Helper()
	ctx := context.Background()
	acct := write.Account{
		ID: "acct-1", CreatedOn: testDay(), Tier: 0, DisplayName: "Example Person",
		USAtSignup: true, Status: write.AccountActive,
	}
	if err := wrapped.Accounts.Create(ctx, acct); err != nil {
		t.Fatalf("wrapped Accounts.Create: %v", err)
	}
	gotAcct, err := wrapped.Accounts.Get(ctx, acct.ID)
	if err != nil {
		t.Fatalf("wrapped Accounts.Get: %v", err)
	}
	wantAcct, err := base.Accounts.Get(ctx, acct.ID)
	if err != nil {
		t.Fatalf("base Accounts.Get: %v", err)
	}
	checkSame(t, "Accounts.Get", gotAcct, wantAcct)

	sess := write.Session{
		ID: "sess-1", AccountID: acct.ID, CSRFToken: "csrf-1",
		CreatedAt: testNow(), ExpiresAt: testNow().Add(time.Hour),
	}
	if err := wrapped.Sessions.Create(ctx, sess); err != nil {
		t.Fatalf("wrapped Sessions.Create: %v", err)
	}
	gotSess, err := wrapped.Sessions.Get(ctx, sess.ID, testNow())
	if err != nil {
		t.Fatalf("wrapped Sessions.Get: %v", err)
	}
	wantSess, err := base.Sessions.Get(ctx, sess.ID, testNow())
	if err != nil {
		t.Fatalf("base Sessions.Get: %v", err)
	}
	checkSame(t, "Sessions.Get", gotSess, wantSess)
}

// checkSignals derives a signal key through the wrapped Keys port, then stores
// and reads one signal through the wrapped Signals port.
func checkSignals(t *testing.T, wrapped, base write.PrivatePorts) {
	t.Helper()
	ctx := context.Background()
	const acct = write.AccountID("acct-1")
	item := data.ItemRef{Kind: data.ItemBillSignal, ID: "us/119/hr/1"}

	gotKey, err := write.NewSignalKey(ctx, wrapped.Keys, acct, item)
	if err != nil {
		t.Fatalf("wrapped Keys.HMAC via NewSignalKey: %v", err)
	}
	wantKey, err := write.NewSignalKey(ctx, base.Keys, acct, item)
	if err != nil {
		t.Fatalf("base Keys.HMAC via NewSignalKey: %v", err)
	}
	checkSame(t, "Keys.HMAC", gotKey, wantKey)

	sig := write.Signal{Key: gotKey, Item: item, Value: write.SignalSupport, CreatedDay: testDay()}
	if err := wrapped.Signals.Create(ctx, sig); err != nil {
		t.Fatalf("wrapped Signals.Create: %v", err)
	}
	gotSig, err := wrapped.Signals.Get(ctx, sig.Key)
	if err != nil {
		t.Fatalf("wrapped Signals.Get: %v", err)
	}
	wantSig, err := base.Signals.Get(ctx, sig.Key)
	if err != nil {
		t.Fatalf("base Signals.Get: %v", err)
	}
	checkSame(t, "Signals.Get", gotSig, wantSig)
}

// TestWrapPrivateMatchesBase runs the same operations through the wrapper and
// the base ports: results must be equal, and each operation must be recorded.
func TestWrapPrivateMatchesBase(t *testing.T) {
	t.Parallel()
	ins, r := newInstruments(t)
	base := memwrite.NewPrivatePorts(newKeys(t))
	wrapped := writeports.WrapPrivate(ins, testAdapter, base)

	checkAccountsAndSessions(t, wrapped, base)
	checkSignals(t, wrapped, base)

	recordedOps := []struct{ port, op string }{
		{"Accounts", "Create"},
		{"Accounts", "Get"},
		{"Sessions", "Create"},
		{"Sessions", "Get"},
		{"Signals", "Create"},
		{"Signals", "Get"},
		{"Keys", "HMAC"},
	}
	for _, op := range recordedOps {
		if !recorded(t, r, op.port, op.op) {
			t.Errorf("no %s.%s recorded", op.port, op.op)
		}
	}
}

// TestWrapPrivateKeepsErrors: a missing record still answers an error that
// matches the typed error through the wrapper.
func TestWrapPrivateKeepsErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ins, _ := newInstruments(t)
	wrapped := writeports.WrapPrivate(ins, testAdapter, memwrite.NewPrivatePorts(newKeys(t)))

	missing := map[string]func() error{
		"Accounts": func() error {
			_, err := wrapped.Accounts.Get(ctx, "missing")
			return fmt.Errorf("missing account: %w", err)
		},
		"Sessions": func() error {
			_, err := wrapped.Sessions.Get(ctx, "missing", testNow())
			return fmt.Errorf("missing session: %w", err)
		},
		"Signals": func() error {
			_, err := wrapped.Signals.Get(ctx, write.SignalKey{Version: 1, Hex: "00"})
			return fmt.Errorf("missing signal: %w", err)
		},
	}
	for name, call := range missing {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := call(); !errors.Is(err, data.ErrNotFound) {
				t.Errorf("want ErrNotFound, got %v", err)
			}
		})
	}
}

// TestWrapPrivateKeepsNilPortsNil: a port the adapter does not store stays nil.
func TestWrapPrivateKeepsNilPortsNil(t *testing.T) {
	t.Parallel()
	ins, _ := newInstruments(t)
	got := writeports.WrapPrivate(ins, testAdapter, write.PrivatePorts{})
	nilPorts := map[string]bool{
		"Accounts":          got.Accounts == nil,
		"Identities":        got.Identities == nil,
		"Sessions":          got.Sessions == nil,
		"SignIns":           got.SignIns == nil,
		"Roles":             got.Roles == nil,
		"Signals":           got.Signals == nil,
		"MySignals":         got.MySignals == nil,
		"RequestReasons":    got.RequestReasons == nil,
		"PushSubscriptions": got.PushSubscriptions == nil,
		"NotifyStates":      got.NotifyStates == nil,
		"Rekeyer":           got.Rekeyer == nil,
		"Keys":              got.Keys == nil,
	}
	for name, isNil := range nilPorts {
		if !isNil {
			t.Errorf("%s: nil base port wrapped to non-nil", name)
		}
	}
}
