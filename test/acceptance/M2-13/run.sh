#!/bin/sh
# M2-13 acceptance (local phase): instruction-injection and inference defenses, across services.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). The checks are named Go tests over the real handlers, exports run, batcher, and generation
# code on the memory adapters; no model is called (fakegen only). The batch-window check on Postgres needs
# PC_POSTGRES_DSN (for example postgres://pc:pc-local-only@postgres:5432/pc); without it that one prints
# skip: and the script still exits 0. The card check needs PLAYWRIGHT=1, BASE_URL, and STUB_URL (see
# test/acceptance/M2-12/run.sh); without them it prints skip:.
# Checks: the seeded corpus (internal/injectcorpus/testdata/corpus.json) appears in read-api, exports, feed,
# counts, and brief responses only under fields labelled user, never under a summary, preview, or heading
# field, and never in the feed or counts at all; generation (job-summarize, internal/generate, claude,
# fakegen) links no package that reads review items, names no review type, and a run over a store full of
# corpus items calls no review port and sends no corpus word to the generator; a new suggested edit starts
# with no support; corpus text written through write-api is stored as user text with a day, not a time;
# notifications carry fixed fields and no position or user text; no route lists or searches by author;
# a single account adding and withdrawing inside one batch window moves no published count; the public
# content warning copy says what a person must know.
# Not run here (cloud phase): the checks against dev. Not built here: the UI that shows the warning before a
# first write (M2-15) and the card check over the whole corpus (needs the stub API to load it).
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m213-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/injectcorpus/ 'TestCorpusIsWellFormed' "the corpus is well formed: unique ids and markers, the marker in every text"
run memory ./internal/readapi/ 'TestInjectionCorpusOnlyUnderUserLabels' \
	"corpus text is in read-api, export, feed, count, and brief responses only under user labels, never under a summary field"
run memory ./internal/readapi/ 'TestInjectionCorpusNeverInFeedOrCounts' "the feed, counts, log, and export index carry no corpus text"
run memory ./internal/readapi/ 'TestBriefSummaryFieldsCarryNoUserText|TestNoRouteListsAnAuthorsItems|TestReviewTimestampsAreCoarse' \
	"the brief's summary fields carry no user text; no route lists an author's items; review days are dates"
run memory ./internal/contract/ 'TestEveryTextSchemaDeclaresContentClass|TestSummaryFieldsNeverAllowUser|TestNoAccountOrKeyFields|TestSummaryClassesExcludeUser' \
	"the contract labels every text schema and never allows user text in a summary field"
for tags in memory local; do
	run "$tags" ./internal/generate/ 'TestGenerationLinksNoReviewPackage|TestGenerationCodeNamesNoReviewItem|TestGenerationNeverReadsOrSendsReviewItems' \
		"generation links, names, and reads no review item ($tags)"
done
run memory ./internal/writeapi/ 'TestWritingDoesNotSupportOwnSuggestion|TestCorpusWrittenThroughTheAPIIsUserAndDayCoarse|TestNotificationsCarryNoPositionOrUserText' \
	"no author auto-support; written corpus is user text with a day; notifications carry no position or user text"
run memory ./internal/review/ 'TestPublicContentWarningSaysWhatThePersonMustKnow' "the public content warning copy says what a person must know"
run memory ./internal/batcher/ 'TestAddAndWithdrawInOneWindowChangesNothing|TestRerunOfABatchKeepsWhatWasPublished|TestSmallCountsAreSuppressed' \
	"one account adding and withdrawing inside one batch window changes no published count; small counts are suppressed"

if [ -z "${PC_POSTGRES_DSN:-}" ]; then
	echo "skip: PC_POSTGRES_DSN is not set; the batch-window check on Postgres and the data directory did not run"
else
	export PC_REQUIRE_POSTGRES=1
	run local ./cmd/job-batcher/ 'TestJobWritesAuditAndPublicSnapshotsAndHidesOneSignalChanges' \
		"the job on Postgres and the data directory: one account's add and withdrawal moves nothing"
fi

if [ -n "${PLAYWRIGHT:-}" ] && [ -n "${BASE_URL:-}" ] && [ -n "${STUB_URL:-}" ]; then
	(cd app && npx playwright test tests/share.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) \
		|| { cat "$LOG"; fail "cards"; }
	ok "cards: share cards hold no user text (M2-12 spec)"
else
	echo "skip: PLAYWRIGHT, BASE_URL, or STUB_URL is not set; the card checks did not run"
fi

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
