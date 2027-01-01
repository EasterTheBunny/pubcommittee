#!/bin/sh
# M2-22 acceptance (local phase): the operator's walkthrough, round 3 (design/tasks/m2/22-walkthrough-round-3.md).
# Source checks always run. The rest is skipped without its environment, and a failed check fails:
#   GO=1                 the Go tests of the rules in write-api (exact comment ranges, author withdraw limit,
#                        official words in the suggested-edit form, sign-in return); run in the dev container
#   PLAYWRIGHT=1 FLOW_URL=<app on the local stack> [WRITE_URL=<write-api as browsers reach it>] [READ_URL=<read-api>]
#                        app/tests/round3.spec.ts, desktop and phone, scripts on and off: one test per decision
#                        (in-line new thread, hidden withdrawn comment, exact lines 13-17 of us-119-hr-4313, share
#                        at the top, official words in the replacement, support state, withdraw limit, return after
#                        sign-in, no flag for the owner even while the page loads, phone indentation, version
#                        drop-down, no page-top notice, folding sections), then the specs of earlier tasks that
#                        the pages touch (walkthrough, write-flow, write-fetch, bill-view-stack)
#   PLAYWRIGHT=1 STUB_URL=<app on app/tests/stub-api.mjs>   write-forms.spec.ts and bill-view.spec.ts (scripts off and on)
# Not run here (cloud phase): the same checks in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

# Source checks: the top notice is gone, a comment is not widened, the author's withdraw is limited.
[ ! -e app/src/lib/components/WrittenNotice.svelte ] || fail "the page-top notice component still exists"
if grep -rq 'data-testid="written-notice"' app/src; then fail "a page-top notice is still rendered"; fi
grep -q 'resolveAnchor(ctx, in.Anchor)' internal/writeapi/review.go || fail "a comment's anchor is widened"
grep -q 'requireOnlyOwnActivity' internal/writeapi/review.go || fail "the author's withdraw is not limited"
grep -q "data-pending" app/src/app.html || fail "controls that depend on who the person is are not held back while scripts ask"
ok "no page-top notice; a comment keeps its range; the author's withdraw is limited; controls wait for who the person is (source)"

if [ -n "${GO:-}" ]; then
	go test -race -tags memory -count=1 -run 'CommentKeepsExactRange|AuthorWithdraws|AuthorCannotWithdraw|SuggestFormStartsFromTheOfficialWords|SignInFromAPageReturnsToIt|OwnedSaysWhenTheAuthorMayWithdraw|ThreadsAndComments|SuggestionComments' ./internal/writeapi/ ||
		fail "Go tests of the write-api rules"
	ok "write-api: exact comment range (13-17 stays 13-17 on a block), withdraw limit (409, no count), official words, sign-in return, ownership answer"
	ran=1
else
	echo "skip: GO is not set; the Go tests did not run"
fi

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	export WRITE_URL="${WRITE_URL:-http://localhost:8082}"
	LOG=${TMPDIR:-/tmp}/m222-test.log
	if [ -n "${FLOW_URL:-}" ]; then
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/round3.spec.ts --reporter=line --workers=2 >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "round 3 browser checks on the local stack"; }
		ok "round 3 on the local stack: every decision, scripts on and off, desktop and phone"
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/walkthrough.spec.ts tests/write-flow.spec.ts tests/write-fetch.spec.ts tests/bill-view-stack.spec.ts --project=desktop --reporter=line --workers=1 >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "earlier browser checks on the local stack, updated for round 3"; }
		ok "walkthrough, write-flow, write-fetch, and bill-view-stack still pass on the local stack"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the browser checks on the stack did not run"
	fi
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && BASE_URL="$STUB_URL" STUB_URL="$STUB_URL" npx playwright test tests/write-forms.spec.ts tests/bill-view.spec.ts --reporter=line >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "stub checks"; }
		ok "stub: the return address marks a control, the sign-in link names its page, the header facts and drop-down"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
else
	echo "skip: PLAYWRIGHT is not set or app/ is absent; the browser checks did not run"
fi
[ -n "$ran" ] || echo "skip: nothing ran beyond the source checks"
exit 0
