#!/bin/sh
# M2-12 acceptance (local phase): share links and preview cards, read from the rendered HTML.
# Needs app/ with its dependencies installed, a Playwright container, and the app running on
# tests/stub-api.mjs with ORIGIN set to its own address (see app/AGENTS.md): set PLAYWRIGHT=1, BASE_URL, and
# STUB_URL. Without them, or without app/package.json, it prints skip: and exits 0.
# Checks (app/tests/share.spec.ts, scripts off): a suggested-edit link opens the suggestion at its anchor;
# its card shows the bill, the lines, and the platform-written label; a seeded injection comment, suggestion
# title, replacement, and reason appear in no card field (og:, twitter:, description, image); a removed item
# gets a generic noindex card; line, section, and bill cards quote official text only; a share link carries no
# sharer identifier or tracking parameter.
# Not run here (cloud phase): a social platform's card validator renders a card from dev; the SVG card image
# may need a raster form there (see the task report).
set -eu
cd "$(dirname "$0")/../../.."
[ -f app/package.json ] || {
	echo "skip: app/package.json not present; this script runs with the app and a Playwright container"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m212-test.log

if [ -n "${PLAYWRIGHT:-}" ] && [ -n "${BASE_URL:-}" ] && [ -n "${STUB_URL:-}" ]; then
	(cd app && npx playwright test tests/share.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) \
		|| { cat "$LOG"; fail "share links and cards"; }
	ok "share links and cards: card fields hold no user text, no sharer, no tracking"
else
	echo "skip: PLAYWRIGHT, BASE_URL, or STUB_URL is not set; the card checks did not run"
fi
