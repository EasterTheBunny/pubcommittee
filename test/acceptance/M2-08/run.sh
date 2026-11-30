#!/bin/sh
# M2-08 acceptance (local phase): job-batcher and published counts.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). The checks without Postgres are named Go tests over the real batcher, handlers, and adapters.
# The checks on Postgres need PC_POSTGRES_DSN (for example postgres://pc:pc-local-only@postgres:5432/pc, the
# compose postgres service); without it they print skip: and the script still exits 0.
# Checks: counts below N are "fewer than N" and a bill's support and oppose are suppressed together; one
# account adding and withdrawing a signal inside one batch window changes no published count, and a rerun of
# a window keeps what was published; snapshot rows (audit) match every public snapshot; read-api serves
# only the latest batch, with batch id, threshold, and no exact total under N; a switch of a bill signal is
# one atomic Replace; the snapshot and signal ports pass the shared conformance suites (memory, fsdocs,
# Postgres); the job runs end to end on Postgres and the data directory.
# Not run here (cloud phase): the job on its schedule in dev.
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m208-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/batcher/ 'TestSmallCountsAreSuppressed|TestBillSignalPairIsSuppressedTogether' \
	"counts below N are suppressed; a bill's support and oppose are suppressed together"
run memory ./internal/batcher/ 'TestAddAndWithdrawInOneWindowChangesNothing|TestRerunOfABatchKeepsWhatWasPublished' \
	"an add and a withdrawal inside one window change no published count; a rerun keeps the batch"
run memory ./internal/batcher/ 'TestSnapshotsMatchPublishedCounts|TestSuggestionCountsCarryTheirBillAndBriefFlag' \
	"snapshot rows match every published count and carry the bill and the brief flag"
run memory ./internal/batcher/ 'TestDryRunWritesNothing|TestWindowBehindThePublishedBatchIsRefused|TestRerunRepublishesWhatThePublicStoreMissed' \
	"dry run writes nothing; an old window is refused; a rerun completes a half-written batch"
run memory ./internal/readapi/ 'TestBillSnapshotListsTheLatestBatch|TestItemSnapshotIsTheLatestBatch|TestSnapshotsOfNothingAreNotFound' \
	"read-api serves the latest batch, fewer than N, and no total under N, matching the contract"
run memory ./internal/writeapi/ 'TestSwitchingABillSignalIsOneAtomicReplace|TestBillSignalSwitchesDirectly' \
	"a switch of a bill signal is one atomic Replace"
run memory ./internal/adapters/memory/ 'TestSnapshots' "memory passes the snapshots conformance suite"
run memory ./internal/adapters/memwrite/ 'TestSignals' "memwrite passes the signals conformance suite (Replace, ListItems)"
run local ./internal/adapters/fsdocs/ 'TestSnapshots' "fsdocs passes the snapshots conformance suite"

if [ -z "${PC_POSTGRES_DSN:-}" ]; then
	echo "skip: PC_POSTGRES_DSN is not set; the Postgres checks (snapshots and signals conformance, the job end to end) did not run"
else
	export PC_REQUIRE_POSTGRES=1
	run memory ./internal/adapters/postgres/ 'TestSnapshots|TestSignals|TestMigrateUpDownUp' \
		"Postgres passes the snapshots and signals conformance suites and the migrations"
	run local ./cmd/job-batcher/ 'TestJobWritesAuditAndPublicSnapshotsAndHidesOneSignalChanges' \
		"the job on Postgres and the data directory: audit rows match public snapshots, one account's add and withdrawal moves nothing"
fi

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
