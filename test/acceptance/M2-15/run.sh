#!/bin/sh
# M2-15 acceptance (local phase): the interactive web UI. Writes are forms that write-api serves (it holds the
# person's anti-forgery token); the app links to them, so every write works with scripts off.
# Needs app/ with its dependencies and a Playwright container. Set PLAYWRIGHT=1 and:
#   STUB_URL  the app on tests/stub-api.mjs, started with PUBLIC_WRITE_API_URL=$WRITE_URL
#   FLOW_URL  the app on the local stack (read-api and write-api on the stand-in provider, Postgres)
#   WRITE_URL write-api as browsers reach it (default http://localhost:8082)
# Without app/package.json or PLAYWRIGHT, it prints skip: and exits 0; with them, a failed check fails.
# Scripts on (write-fetch.spec.ts): signed in, links open an in-page form that posts by fetch with credentialed CORS; a failed call falls back to the form page.
# Checks (app/tests): write-forms.spec.ts (scripts off, stub): review items beside the text, every write link
# points at a write-api form with the page to return to, no count outside a published batch, the written
# notice holds no number; write-flow.spec.ts (scripts off and on, real stack): sign in at the stand-in provider,
# comment, suggest, support, switch a bill signal, a rewriting revision accepted (M2-24), an
# further one accepted, withdraw support and the suggested edit, open the inbox; cards.spec.ts: a stale card
# says so in platform text.
# Not run here (cloud phase): the same flow in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
[ -f app/package.json ] || {
	echo "skip: app/package.json not present; this script runs with the app and a Playwright container"
	exit 0
}
[ -n "${PLAYWRIGHT:-}" ] || {
	echo "skip: PLAYWRIGHT is not set; the Playwright checks did not run"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m215-test.log
export WRITE_URL="${WRITE_URL:-http://localhost:8082}"

[ -n "${STUB_URL:-}" ] || fail "STUB_URL is not set"
(cd app && BASE_URL="$STUB_URL" npx playwright test tests/write-forms.spec.ts tests/cards.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) ||
	{ cat "$LOG"; fail "write links and stale cards (stub, scripts off)"; }
ok "write links point at write-api forms; stale card says so"

[ -n "${FLOW_URL:-}" ] || fail "FLOW_URL is not set"
(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/write-flow.spec.ts tests/write-fetch.spec.ts --project=desktop --reporter=line --workers=1 >"$LOG" 2>&1) ||
	{ cat "$LOG"; fail "write flow on the local stack"; }
ok "sign in, comment, suggest, support, signal, refusal, withdraw, inbox: forms with scripts off, fetch with CORS and form fallback with scripts on"
