#!/bin/sh
# M2-08b acceptance (local phase): distinct reviewers and share of reviewers.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). The checks without Postgres are named Go tests over the real batcher, handlers, and adapters.
# The checks on Postgres need PC_POSTGRES_DSN (for example postgres://pc:pc-local-only@postgres:5432/pc, the
# compose postgres service); without it they print skip: and the script still exits 0.
# Checks: one account that comments, signals, and supports on a bill counts once there (and once on a second
# bill, with keys that join nothing); a copy of the reviewer table without keys cannot name an account
# (reviewer privacy suite, no account column); the batcher publishes the reviewer total per bill with the
# same threshold and a share of it on every count, suppressed when either side is below N; read-api serves
# the share and the total on the bill snapshot and the brief; the reviewer port passes the shared suite
# (memory, Postgres); the contract is current.
# Not run here (cloud phase): the same in dev after a scheduled batch.
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m208b-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/writeapi/ 'TestOnePersonCountsOnceAsReviewerWhateverTheyDo|TestMarkupRequestCountsOnlyWhenConfiguredAndKeysDoNotJoin' \
	"one account counts once per bill whatever it does; keys on two bills and the signal key join nothing"
run memory ./internal/batcher/ 'TestReviewerTotalAndShareArePublishedTogether|TestReviewersWithoutSignalsStillGetATotal' \
	"the reviewer total is a published count and every count carries its share of it"
run memory ./internal/batcher/ 'TestShareIsSuppressedWhenEitherSideIsBelowN' \
	"a share is suppressed whenever the count or the reviewer total is below N"
run memory ./internal/readapi/ 'TestBillSnapshotListsTheLatestBatch|TestBriefIsTheLatestBatch' \
	"read-api serves the share and the reviewer total on the bill snapshot and the brief"
run memory ./internal/adapters/memwrite/ 'TestReviewers|TestReviewerPrivacy' \
	"memwrite passes the reviewers and reviewer privacy suites"
run memory ./internal/adapters/memory/ 'TestSnapshots' "memory passes the snapshots suite, shares included"
run local ./internal/adapters/fsdocs/ 'TestSnapshots' "fsdocs passes the snapshots suite, shares included"

if [ -z "${PC_POSTGRES_DSN:-}" ]; then
	echo "skip: PC_POSTGRES_DSN is not set; the Postgres checks (reviewers, privacy, snapshots, migrations) did not run"
else
	export PC_REQUIRE_POSTGRES=1
	run memory ./internal/adapters/postgres/ 'TestReviewers|TestReviewerPrivacy|TestSnapshots|TestSchemaHoldsNoUnstoredColumns|TestMigrateUpDownUp' \
		"Postgres passes the reviewers, privacy, and snapshots suites, holds no account id in reviewers, and migrates up and down"
	run local ./cmd/job-batcher/ 'TestJobWritesAuditAndPublicSnapshotsAndHidesOneSignalChanges' \
		"the job on Postgres and the data directory still matches audit rows to public snapshots"
fi

if [ -x app/node_modules/.bin/redocly ]; then
	sh api/check.sh >/dev/null && ok "contract: spec valid, generated code current" || fail "contract check"
else
	echo "skip: app/node_modules is absent; the contract check (sh api/check.sh) did not run"
fi

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
