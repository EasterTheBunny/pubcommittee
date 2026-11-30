package writeapi_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/readapi/seed"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// TestPostgresTagRowsDoNotLinkToTheOpposeOrTheAccount writes an Oppose with reasons and a rider on PostgreSQL, then
// reads every table as text: no row of the ledger holds the account id, and a tag row holds no tier and no key
// shared with the Oppose row, so a copy without the keys cannot tie a tag to the Oppose or to a person. Without
// PC_POSTGRES_DSN it skips; PC_REQUIRE_POSTGRES=1 makes that a failure.
func TestPostgresTagRowsDoNotLinkToTheOpposeOrTheAccount(t *testing.T) {
	t.Parallel()
	dsn := os.Getenv(envDSN)
	if dsn == "" {
		skipOrFailWithoutPostgres(t)
	}
	ctx, cancel := context.WithTimeout(t.Context(), dbTimeout)
	defer cancel()
	admin, schema, db := newSchemaDB(ctx, t, dsn)
	t.Cleanup(db.Close)
	store := memory.New()
	if err := seed.Apply(ctx, store.PlatformPorts()); err != nil {
		t.Fatal(err)
	}
	rp := &writeapi.ReviewPorts{Items: store, Reader: store, Text: store, Docs: store}
	e := newEnv(t, envOpts{ports: postgres.NewPrivatePorts(db, newKeys(t)), review: rp})
	c := newClient(t, e, subjTester)
	c.do(http.MethodPut, opposePath,
		`{"value":"oppose","reasons":["too-complex","unrelated-riders"],"rider_sections":["s4"]}`, http.StatusOK)
	acct := string(accountOf(t, e, c))

	// The account id is in the account tables and as the key of the person's own list, which is encrypted: the
	// list holds no readable tag or item. Nothing else (the ledger, reviewers) holds it.
	checkNoAccount(ctx, t, admin, schema, acct)
	for _, hit := range scanTables(ctx, t, admin, schema, []string{"too-complex", "unrelated-riders"}) {
		// A reason is readable only as an item of the ledger, never beside an account.
		if !strings.HasPrefix(hit, "table signals ") {
			t.Error(hit)
		}
	}
	checkLedgerRows(ctx, t, admin, schema)
	// A switch to Support clears every tag from the database in the same write.
	c.do(http.MethodPut, opposePath, `{"value":"support"}`, http.StatusOK)
	var n int
	q := "SELECT count(*) FROM " + schema + ".signals WHERE NOT withdrawn AND item_kind <> 'bill_signal'"
	if err := admin.QueryRow(ctx, q).Scan(&n); err != nil || n != 0 {
		t.Fatalf("active tag rows after a Support = %d, %v", n, err)
	}
}

// skipOrFailWithoutPostgres skips the test, or fails it when PC_REQUIRE_POSTGRES=1.
func skipOrFailWithoutPostgres(t *testing.T) {
	t.Helper()
	if os.Getenv(envRequire) == "1" {
		t.Fatalf("%s is not set and %s=1", envDSN, envRequire)
	}
	t.Skipf("%s not set", envDSN)
}

// checkNoAccount fails when a table that must not link a person holds the account id or the provider subject.
func checkNoAccount(ctx context.Context, t *testing.T, admin *pgx.Conn, schema, acct string) {
	t.Helper()
	for _, tbl := range []string{"signals", "reviewers", "snapshots", "request_reasons"} {
		for _, text := range tableText(ctx, t, admin, schema, tbl) {
			if strings.Contains(text, acct) || strings.Contains(text, subjTester) {
				t.Errorf("table %s holds the account: %s", tbl, text)
			}
		}
	}
}

// tableText returns every row of a table as text.
func tableText(ctx context.Context, t *testing.T, admin *pgx.Conn, schema, table string) []string {
	t.Helper()
	rs, err := admin.Query(ctx, "SELECT x::text FROM "+schema+"."+table+" x")
	if err != nil {
		t.Fatal(err)
	}
	texts, err := pgx.CollectRows(rs, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

// checkLedgerRows checks the four rows of an Oppose with two reasons and a rider: each has its own key, and a tag
// row holds no tier.
func checkLedgerRows(ctx context.Context, t *testing.T, admin *pgx.Conn, schema string) {
	t.Helper()
	rows, err := admin.Query(ctx, "SELECT item_kind, signal_key, tier_at_signal FROM "+schema+".signals")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		kind, key string
		tier      int
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		if err := r.Scan(&x.kind, &x.key, &x.tier); err != nil {
			return x, fmt.Errorf("scan: %w", err)
		}
		return x, nil
	})
	if err != nil || len(got) != 4 {
		t.Fatalf("signal rows = %+v, %v; want the Oppose, two reasons, and one rider", got, err)
	}
	keys := map[string]bool{}
	for _, x := range got {
		if keys[x.key] {
			t.Fatalf("two rows share the key %s", x.key)
		}
		keys[x.key] = true
		if x.kind != "bill_signal" && x.tier != 0 {
			t.Fatalf("a %s row holds tier %d", x.kind, x.tier)
		}
	}
}
