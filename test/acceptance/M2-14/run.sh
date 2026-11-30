#!/bin/sh
# M2-14 acceptance (local phase): review items in bulk exports and the change feed.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted); without go.mod it prints skip: and exits 0. No database or network is needed: the checks are
# named Go tests over the real export builder, feed writer, and notification join on the memory adapter.
# Checks: exports include every non-removed review item of a test bill with per-bill pseudonyms that differ
# between two bills for the same tester, under CC-BY-4.0, with counts from published snapshots
# (published or fewer_than) and no author key; a removal produces a feed event and drops the text from the
# next export; every review item (unsupported suggestions, replies) has feed events with stable ids and no
# text; replies and removals reach thread participants and authors.
# Not run here: the cloud phase (a run in dev against the deployed stores).
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m214-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/exports/ 'TestReviewItemsExportPerBillPseudonymsAndHeader' \
	"export of review items: per-bill pseudonyms, CC-BY-4.0 header, counts from snapshots, no author key"
run memory ./internal/exports/ 'TestRemovalDropsTextAndEmitsFeedEvent' \
	"a removal emits a feed event and drops the text from the next export"
run memory ./internal/exports/ 'TestEveryReviewItemHasFeedEventsWithoutUserText' \
	"every review item has stable feed events with no user text, and a rerun adds none"
run memory ./internal/notify/ 'TestRepliesReachThreadParticipants|TestRemovalOfAReplyReachesItsAuthorOnly|TestSuggestionEventsCover' \
	"replies and removals reach thread participants and authors; events cover unsupported items"
run memory ./internal/notify/ 'TestInboxListsEventsOnItemsTheyTookPartIn|TestEmitFindsRevisionStaleAndRemovedOnce|TestRunEmitsEventsThenNotifies' \
	"job-notify's own emission still works"

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
