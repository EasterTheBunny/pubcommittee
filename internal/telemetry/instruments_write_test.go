package telemetry_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// TestRecordWriteCountsOutcomes: an accepted and a refused write each appear as
// their own series on pubcommittee.write.requests, with the count for that series.
func TestRecordWriteCountsOutcomes(t *testing.T) {
	t.Parallel()
	tel, r := newTelemetry(t)
	ctx := context.Background()
	const route = "POST /v1/example"
	tel.Instruments.RecordWrite(ctx, route, "accepted", "")
	tel.Instruments.RecordWrite(ctx, route, "refused", "origin")

	m := find(collect(t, r), "pubcommittee.write.requests")
	if m == nil {
		t.Fatal("metric missing")
	}
	sum, ok := m.Data.(metricdata.Sum[int64])
	if !ok {
		t.Fatalf("unexpected data %T", m.Data)
	}
	counts := map[string]int64{}
	for _, dp := range sum.DataPoints {
		if v, _ := dp.Attributes.Value("http.route"); v.AsString() != route {
			t.Errorf("route = %q, want %q", v.AsString(), route)
		}
		outcome, _ := dp.Attributes.Value("pubcommittee.outcome")
		counts[outcome.AsString()] += dp.Value
	}
	for outcome, want := range map[string]int64{"accepted": 1, "refused": 1} {
		got, ok := counts[outcome]
		if !ok {
			t.Errorf("series for outcome %q missing", outcome)
			continue
		}
		if got != want {
			t.Errorf("outcome %q count = %d, want %d", outcome, got, want)
		}
	}
}
