#!/bin/sh
# M2-24 acceptance (local phase): the operator's walkthrough, round 4 (design/tasks/m2/24-walkthrough-round-4.md).
# Source checks always run. The rest is skipped without its environment, and a failed check fails:
#   GO=1                 the Go tests: exact lines for suggested edits (14, 14-16, 15-17, 15-16 stored as chosen),
#                        free revision (edited, support kept, supporters and commenters told), steward actions
#                        notify the author, the offered wording is served to the author alone, the queue links
#                        flags and a removal resolves them, dismiss from the queue, undo inside and after each
#                        window with a fixed clock, a steward can be suspended and refusals speak for themselves,
#                        the signed-in person's own items page; run in the dev container
#   PLAYWRIGHT=1 FLOW_URL=<app on the local stack> [WRITE_URL=<write-api as browsers reach it>] [READ_URL=<read-api>]
#                        app/tests/round4.spec.ts, desktop and phone: one test per decision, scripts on and off
#   PLAYWRIGHT=1 STUB_URL=<app on app/tests/stub-api.mjs>   counts.spec.ts: counts, shares, bar, "fewer than N",
#                        rider chip (scripts on and off, desktop and phone), then write-forms.spec.ts
# Not run here (cloud phase): the same checks in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

# Source checks: every anchor is exact, a revision is free, the share control is a popover, and owner and
# moderator controls are script-only.
grep -q 'resolveAnchor(ctx, in.Anchor)' internal/writeapi/review.go || fail "an anchor is still widened"
! grep -q 'extendOverBlocks' internal/writeapi/review.go || fail "a suggested edit is still widened over nested lines"
! grep -q 'review.Additive' internal/writeapi/review.go || fail "a revision is still gated on being additive"
grep -q 'popovertarget' app/src/lib/components/ShareBox.svelte || fail "the share control is not a popover"
! grep -q '<details' app/src/lib/components/ShareBox.svelte || fail "the share control is still a details"
grep -q "who === 'author' || who === 'steward' || who === 'moderator'" app/src/lib/session.svelte.ts ||
	fail "owner and staff controls are not script-only"
grep -q 'moderator/actions/{id}/undo' api/openapi.yaml || fail "no undo route in the contract"
grep -q 'getWordingFix' api/openapi.yaml || fail "no route for the author to read the offered wording"
grep -q 'Cache-Control", "private, no-store"' internal/writeapi/formpages.go || fail "write-api pages are cacheable"
ok "exact anchors, free revision, share popover, script-only owner controls, undo and wording-fix routes (source)"

if [ -n "${GO:-}" ]; then
	go test -race -tags memory -count=1 ./internal/writeapi/ ./internal/notify/ ./internal/review/ ./internal/contract/ \
		./internal/adapters/memwrite/ ./internal/adapters/memory/ ./internal/adapters/fsdocs/ ./internal/data/... ||
		fail "Go tests of the round 4 rules"
	go test -race -tags local -count=1 ./internal/adapters/fsflags/ ./cmd/job-notify/ ./cmd/write-api/ ||
		fail "Go tests of the local adapters"
	ok "write-api, notify, contract, and adapter tests (exact lines, free revision, steward events, wording fix, queue, undo windows, items page)"
	ran=1
else
	echo "skip: GO is not set; the Go tests did not run"
fi

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	export WRITE_URL="${WRITE_URL:-http://localhost:8082}"
	LOG=${TMPDIR:-/tmp}/m224-test.log
	if [ -n "${FLOW_URL:-}" ]; then
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/round4.spec.ts --reporter=line --workers=1 >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "round 4 browser checks on the local stack"; }
		ok "round 4 on the local stack: every decision, scripts on and off, desktop and phone"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the browser checks on the stack did not run"
	fi
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && BASE_URL="$STUB_URL" STUB_URL="$STUB_URL" npx playwright test tests/counts.spec.ts tests/write-forms.spec.ts tests/bill-view.spec.ts --reporter=line --workers=1 >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "counts and bill view checks on the stub"; }
		ok "stub: the header card shows counts, shares, and the bar; fewer than N draws none; the rider chip needs a published count"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
else
	echo "skip: PLAYWRIGHT is not set or app/ is absent; the browser checks did not run"
fi
[ -n "$ran" ] || echo "skip: nothing ran beyond the source checks"
exit 0
