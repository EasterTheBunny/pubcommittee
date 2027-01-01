#!/bin/sh
# M2-06 acceptance (local phase): line comments and suggested edits.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). No services: every check is a named Go test over the real handlers and adapters.
# Checks: threads, replies, suggested edits, revisions, and withdrawals through write-api (barriers on
# every route, own-item-only withdrawal and revision, per-bill pseudonym, no account id stored); items
# written onto the local document store are served after a restart by a new read-api, labelled user, at
# their anchor; an item on a line a newer version changed is stale and keeps its original version; no
# route lists an author's items; a supported suggestion revises freely (M2-24); fsdocs and memory pass
# the same review conformance suite.
# Not run here (cloud phase): writing in dev against Firestore, and the UI warning (M2-15).
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m206-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/writeapi/ 'TestThreadsAndComments|TestSuggestionsReviseAndWithdraw|TestPseudonymIsPerBill|TestReviewWritesNeedTheBarriers' \
	"comments, suggestions, revisions, withdrawals: own items only, per-bill pseudonym, barriers, contract-valid"
run memory ./internal/writeapi/ 'TestWrittenItemsSurviveRestartAndAppearAtTheirAnchor' \
	"items survive a restart and are served at their anchor, labelled user"
run memory ./internal/readapi/ 'TestReviewThreadsLabelledUserAndStale|TestReviewSuggestionsLabelledUserAndStale|TestReviewSingleRoutes' \
	"an item on a changed line is stale and keeps its original version"
run memory ./internal/readapi/ 'TestNoRouteListsAnAuthorsItems' "no route returns an author's items as a list"
run memory ./internal/writeapi/ 'TestSupportedSuggestionRevisesFreely' \
	"a supported suggestion revises freely (M2-24); the revision is marked for its supporters and the edit reads as edited"
run memory ./internal/review/ 'TestStale' "stale rule"
run memory ./internal/adapters/memory/ 'TestReview' "memory passes the review conformance suite"
run local ./internal/adapters/fsdocs/ 'TestReview' "fsdocs passes the review conformance suite and survives a restart"

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules: read-api links no write-api code, fsdocs links no SQL or key adapter"
