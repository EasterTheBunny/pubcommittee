#!/bin/sh
# M2-11 acceptance (local phase): the brief page from live data.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). The Go checks run the real read-api handlers on the memory adapter with seeded signals' counts.
# The page check needs app/ with its dependencies installed and a Playwright container: set PLAYWRIGHT=1 and
# BASE_URL and STUB_URL (the app on tests/stub-api.mjs, see app/AGENTS.md); without them it prints skip:.
# Checks: the brief lists only the latest batch's brief-eligible suggestions, totals, and rider sections (suppressed
# ones too, as "fewer than N"), each
# count equal to its snapshot row, a suppressed count says only "fewer than N"; no user text in any summary
# field and no author key; a bill with no batch has no brief; the page renders without scripts.
# Not run here (cloud phase): the brief of a dev bill from the batcher's real batch.
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m211-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/readapi/ 'TestBriefIsTheLatestBatch' \
	"the brief lists the brief-eligible suggestions and totals of the latest batch, matching the contract"
run memory ./internal/readapi/ 'TestBriefSummaryFieldsCarryNoUserText' \
	"no user text in a summary field, no author key; user text is labelled user"
run memory ./internal/readapi/ 'TestBriefWithoutABatchIsNotFound|TestBillSnapshotListsTheLatestBatch' \
	"a bill with no batch has no brief; a count under N says only fewer than N"

if [ -n "${PLAYWRIGHT:-}" ] && [ -n "${BASE_URL:-}" ] && [ -n "${STUB_URL:-}" ] && [ -f app/package.json ]; then
	(cd app && npx playwright test tests/brief.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) \
		|| { cat "$LOG"; fail "the brief page renders without scripts"; }
	ok "the brief page renders without scripts"
else
	echo "skip: PLAYWRIGHT, BASE_URL, or STUB_URL is not set, or app/ is absent; the page check did not run"
fi

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
