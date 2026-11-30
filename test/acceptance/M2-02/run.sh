#!/bin/sh
# M2-02 acceptance: the Postgres adapter (internal/adapters/postgres).
# Needs the Go toolchain and the module at $PWD, and PostgreSQL from the postgres
# profile of compose.yaml (docker compose --profile postgres up -d --wait postgres):
#   PC_POSTGRES_DSN   for example postgres://pc:pc-local-only@postgres:5432/pc
# Checks: every conformance suite of its ports against the database, one row and
# one ErrConflict for a concurrent double signal, the schema test for columns the
# personal data inventory says are not stored, migration up/down/up, and that
# read-api links neither the adapter nor the driver.
# Not run here (cloud phase): the same suites against the managed database in dev.
set -eu
cd "$(dirname "$0")/../../.."
# The compose acceptance runner mounts only ./test: nothing to build there.
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}

if [ -z "${PC_POSTGRES_DSN:-}" ]; then
	echo "FAIL: PC_POSTGRES_DSN is not set; start the postgres profile (docker compose --profile postgres up -d)" >&2
	exit 1
fi
export PC_REQUIRE_POSTGRES=1

go test -tags memory -race -count=1 ./internal/adapters/postgres/...
echo "ok: conformance suites pass against PostgreSQL"

go test -tags memory -count=1 -v -run 'TestConcurrentDoubleSignal' ./internal/adapters/postgres/ | grep -E '^--- PASS'
echo "ok: a concurrent double signal gives one row and one ErrConflict"

go test -tags memory -count=1 -v -run 'TestSchemaHoldsNoUnstoredColumns' ./internal/adapters/postgres/ | grep -E '^--- PASS'
echo "ok: no column the inventory marks not stored"

go test -tags memory -count=1 -v -run 'TestMigrateUpDownUp' ./internal/adapters/postgres/ | grep -E '^--- PASS'
echo "ok: migrations apply, revert, and apply again"

sh test/ci/deps.sh
