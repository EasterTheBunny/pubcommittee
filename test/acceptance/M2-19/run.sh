#!/bin/sh
# M2-19 acceptance (local phase): the operator's walkthrough fixes (design/tasks/m2/19-walkthrough-fixes.md).
# HTTP part (needs the running stack; set WRITE_API_URL, READ_API_URL, WEB_ORIGIN, WRITE_API_PUBLIC_URL):
#   both stand-in options sign in every seeded role; the three-line limit; a suggested edit's own comment
#   thread; the ownership call (caller only, no-store, nothing about others); the rule ids the forms offer.
# Browser part (needs PLAYWRIGHT=1, app/ with its dependencies, and a Playwright container):
#   STUB_URL  the app on tests/stub-api.mjs: write-forms.spec.ts (scripts off): the section header links the
#             suggestions page (M2-20), comments out of the bill text, the lines page and its three-line message, the return
#             address marking a toggle selected;
#   FLOW_URL  the app on the local stack: walkthrough.spec.ts (each role's controls, limit, busy and selected
#             states, markup request withdrawn, rule selects), then write-flow.spec.ts and write-fetch.spec.ts.
#   WRITE_URL write-api as browsers reach it (default http://localhost:8082).
# Without the pieces it prints skip: and exits 0; with them, a failed check fails.
# Not run here (cloud phase): the same checks in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

if [ -n "${WRITE_API_URL:-}" ] && [ -n "${READ_API_URL:-}" ]; then
	node test/acceptance/M2-19/check.mjs || fail "HTTP checks against the running stack"
	ok "roles sign in on both options; three-line limit; suggestion comment thread; ownership call; rule ids"
	ran=1
else
	echo "skip: WRITE_API_URL and READ_API_URL are not set; the HTTP checks did not run (scripts/local.sh test runs them)"
fi

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	export WRITE_URL="${WRITE_URL:-http://localhost:8082}"
	LOG=${TMPDIR:-/tmp}/m219-test.log
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && BASE_URL="$STUB_URL" npx playwright test tests/write-forms.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "links at lines, lines page, selected return address (stub, scripts off)"; }
		ok "section header links the suggestions page (M2-20); suggestion comments not in the bill text; limit message; selected state from the return address"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
	if [ -n "${FLOW_URL:-}" ]; then
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/walkthrough.spec.ts tests/write-flow.spec.ts tests/write-fetch.spec.ts --project=desktop --reporter=line --workers=1 >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "browser checks on the local stack"; }
		ok "each role sees the controls it may use; limit; busy, selected, and result at the control; markup request withdrawn; rule selects"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the browser checks on the stack did not run"
	fi
fi
[ -n "$ran" ] || echo "skip: nothing ran"
exit 0
