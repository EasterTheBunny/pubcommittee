#!/bin/sh
# M2-26 acceptance (local phase): walkthrough round 5 (design/tasks/m2/26-walkthrough-round-5.md): several stewards on
# one suggested edit, the author's decision in the steward history, and a confirmation popup on every moderator action.
# Source checks always run. The rest is skipped without its environment, and a failed check fails:
#   GO=1                 the Go tests: two stewards acting on one day each have an entry; every steward action is refused
#                        with one plain sentence while a wording fix is pending, for either steward; the author's
#                        accept and reject are dated entries with no role id and never the offered words; a fix offered
#                        again after a rejection is its own entry; the form pages and the queue ask first (popover);
#                        read-api serves the author's entries in the history; run in the dev container
#   PLAYWRIGHT=1 STUB_URL=<app on app/tests/stub-api.mjs>
#                        app/tests/steward-history.spec.ts on the stub: the author's decisions in the history
#   PLAYWRIGHT=1 FLOW_URL=<app on the local stack> [WRITE_URL] [READ_URL]
#                        app/tests/round5.spec.ts on the local stack: two stewards, the pending sentence in the panel, the
#                        API, and the form page, the author's decisions, and the popup on remove, suspend, dismiss, and
#                        undo, in the app and on the form pages, with and without scripts
# Not run here (cloud phase): the same checks in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

# Source checks: the author's decision is in the contract and the log; the refusal has one sentence in both clients;
# every moderator action in the app and on the form pages is built with the popover attribute.
grep -q 'by_author' api/openapi.yaml || fail "the history entry cannot say it is the author's"
grep -q 'StewardFixPendingMessage' internal/writeapi/steward.go || fail "no plain refusal while a fix is pending"
grep -q 'logAuthorDecision' internal/writeapi/steward.go || fail "the author's decision is not logged"
grep -q "waiting for the author's decision" app/src/lib/problems.ts || fail "the app does not say why a steward action is refused"
grep -q 'popovertarget' internal/writeapi/pages.html.tmpl || fail "the form pages have no confirmation popup"
grep -q 'popovertarget' app/src/lib/components/WriteLink.svelte || fail "the app dialogs have no confirmation popup"
for op in remove suspend dismiss-flag; do
	awk "/^\t'?$op'?: \{/,/^\t\},?\$/" app/src/lib/writeOps.ts | grep -q 'confirm:' || fail "$op does not ask first in the app"
done
ok "the author's entry, the plain refusal, and the confirmation popups are in the contract, the handlers, and both clients (source)"

if [ -n "${GO:-}" ]; then
	go test -race -tags memory -count=1 -run 'Several|Pending|AuthorDecision|ModeratorFormsAskToConfirm|WordingFix|Steward' ./internal/writeapi/ ||
		fail "Go tests of the steward refusals, the author's entries, and the confirmation"
	go test -race -tags memory -count=1 ./internal/readapi/ ./internal/review/ || fail "Go tests of the history"
	ok "write-api and read-api tests (several stewards, one reason, the author's entries, the popups)"
	ran=1
else
	echo "skip: GO is not set; the Go tests did not run"
fi

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	LOG=${TMPDIR:-/tmp}/m226-test.log
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && BASE_URL="$STUB_URL" STUB_URL="$STUB_URL" npx playwright test tests/steward-history.spec.ts --reporter=line --workers=1 --output "${TMPDIR:-/tmp}/m226-pw" >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "history checks on the stub"; }
		ok "stub: the author's decisions are dated entries of the history, with no role id, scripts on and off"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
	if [ -n "${FLOW_URL:-}" ]; then
		export WRITE_URL="${WRITE_URL:-http://localhost:8082}"
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/round5.spec.ts --reporter=line --workers=1 --output "${TMPDIR:-/tmp}/m226-pw" >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "round 5 checks on the local stack"; }
		ok "local stack: two stewards, one reason while a fix is pending, the author's entries, a popup on every moderator action"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the local stack checks did not run"
	fi
else
	echo "skip: PLAYWRIGHT is not set or app/ is absent; the browser checks did not run"
fi
[ -n "$ran" ] || echo "skip: nothing ran beyond the source checks"
exit 0
