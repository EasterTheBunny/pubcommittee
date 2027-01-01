package postgres_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// notStoredColumns are column names the personal data inventory (architecture
// § Personal data inventory) says are never stored: raw provider subject,
// email, IP address, provider name or profile data.
func notStoredColumns() []string {
	return []string{
		"subject", "provider_subject", "raw_subject", "email", "email_address",
		"ip", "ip_address", "remote_addr", "client_ip", "user_agent",
		"name", "full_name", "first_name", "last_name", "provider_name", "avatar", "picture",
		"phone", "address", "street",
	}
}

// noAccountTables hold no account id column: a copy of them shows totals, not people.
func noAccountTables() []string {
	return []string{"signals", "request_reasons", "snapshots", "reviewers", "flags", "mod_actions", "sign_ins"}
}

// schemaColumns returns table -> column names of the test schema.
func schemaColumns(t *testing.T) map[string][]string {
	t.Helper()
	dsn := testDSN(t)
	ctx := context.Background()
	_, schema := newSchemaDB(t)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	rows, err := conn.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = $1 AND table_name <> 'schema_migrations'`, schema)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var tbl, col string
		if err := rows.Scan(&tbl, &col); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(out[tbl], col) {
			out[tbl] = append(out[tbl], col)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSchemaHoldsNoUnstoredColumns fails if any column the inventory marks
// "not stored" appears, if a table that must hold no account id has one, and
// if an HMAC column has no key-version column beside it.
func TestSchemaHoldsNoUnstoredColumns(t *testing.T) {
	t.Parallel()
	cols := schemaColumns(t)
	if len(cols) == 0 {
		t.Fatal("no tables found")
	}
	checkNotStored(t, cols)
	checkNoAccountID(t, cols)
	checkKeyVersions(t, cols)
}

// checkNotStored fails for any column the inventory marks "not stored".
func checkNotStored(t *testing.T, cols map[string][]string) {
	t.Helper()
	for tbl, list := range cols {
		for _, c := range list {
			if slices.Contains(notStoredColumns(), c) {
				t.Errorf("%s.%s: the inventory says this is not stored", tbl, c)
			}
		}
	}
}

// checkNoAccountID fails if a table that must not link to a person has an account id.
func checkNoAccountID(t *testing.T, cols map[string][]string) {
	t.Helper()
	for _, tbl := range noAccountTables() {
		if slices.Contains(cols[tbl], "account_id") {
			t.Errorf("%s has an account_id column", tbl)
		}
	}
}

// checkKeyVersions fails if an HMAC column has no key-version column beside it.
func checkKeyVersions(t *testing.T, cols map[string][]string) {
	t.Helper()
	for tbl, list := range cols {
		for _, c := range list {
			base, ok := strings.CutSuffix(c, "_hmac")
			if !ok && c != "signal_key" {
				continue
			}
			if !ok {
				base = "signal_key"
			}
			if !slices.Contains(list, base+"_key_ver") && !slices.Contains(list, base+"_ver") {
				t.Errorf("%s.%s has no key-version column", tbl, c)
			}
		}
	}
}
