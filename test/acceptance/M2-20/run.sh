#!/bin/sh
# M2-20 acceptance (local phase): the bill view, round 2 (design/tasks/m2/20-bill-view-round-2.md).
# Browser checks only (no service of its own); each part is skipped without its environment, and a failed
# check fails:
#   PLAYWRIGHT=1 STUB_URL=<app on app/tests/stub-api.mjs>   bill-view.spec.ts, scripts on and off, desktop and
#       phone: no in-line suggestion links, "N suggestions · N comments" in the section header, the section
#       suggestions page (side by side, no comments, long replacements collapsed and expandable), the single
#       suggestion page with its whole thread, line comments in line under their last line (a suggestion's
#       thread never), the header (title, facts, signal, drop-down GET form, share panel, clamped summary
#       with "See more", "What changed" only when a change summary exists), no horizontal scroll;
#   FLOW_URL=<app on the local stack>   the same header and section checks on real data
#       (bill-view-stack.spec.ts), then the stack specs of earlier tasks that touch the bill page.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

[ -f app/src/lib/components/BillHeader.svelte ] || fail "app/src/lib/components/BillHeader.svelte is missing"
grep -q 'sec/\[section\]' app/src/lib/links.ts || fail "links.ts lacks the section suggestions address"
if grep -rq 'data-suggestion-link' app/src; then fail "an in-line suggestion link is still rendered"; fi
ok "header component, section suggestions address, no in-line suggestion links (source)"

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	LOG=${TMPDIR:-/tmp}/m220-test.log
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && STUB_URL="$STUB_URL" BASE_URL="$STUB_URL" npx playwright test tests/bill-view.spec.ts --reporter=line >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "bill view checks on the stub (scripts on and off, desktop and phone)"; }
		ok "bill view on the stub: header, section suggestions page, suggestion page, in-line threads, clamps"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
	if [ -n "${FLOW_URL:-}" ]; then
		(cd app && FLOW_URL="$FLOW_URL" BASE_URL="$FLOW_URL" npx playwright test tests/bill-view-stack.spec.ts --reporter=line >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "bill view checks on the local stack"; }
		ok "bill view on the local stack: header facts, topics, in review because, version drop-down"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the stack checks did not run"
	fi
else
	echo "skip: PLAYWRIGHT is not set or app/ is absent; the browser checks did not run"
fi
[ -n "$ran" ] || echo "skip: nothing ran beyond the source checks"
exit 0
