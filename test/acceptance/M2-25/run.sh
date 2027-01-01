#!/bin/sh
# M2-25 acceptance (local phase): steward history and steward notes on suggested edits
# (design/tasks/m2/25-steward-history-and-notes.md).
# Source checks always run. The rest is skipped without its environment, and a failed check fails:
#   GO=1                 the Go tests: a note is optional, trimmed, and at most 500 characters (over-long is refused),
#                        rides with the public log entry under the role id, and a wording fix's note is public while the
#                        offered words are not; another account flags a note, the steward cannot flag their own, a
#                        moderator removes it (the action stands, the flag is upheld) and undoes the removal; a
#                        suggested edit serves its steward history oldest first with the note labelled user and a
#                        removed note as a mark; the log port's note removal on every adapter; an inbox link goes to the
#                        page of the item; run in the dev container
#   PLAYWRIGHT=1 STUB_URL=<app on app/tests/stub-api.mjs>
#                        app/tests/steward-history.spec.ts on the stub: the history on /suggestions/<id>, the latest
#                        action on the section suggestions page, the note and the placeholder on /log; scripts on and
#                        off, desktop and phone
#   PLAYWRIGHT=1 FLOW_URL=<app on the local stack> [WRITE_URL] [READ_URL] [INBOX_AFTER_JOB=1]
#                        the same spec on the local stack: real steward actions with notes, flag and removal, and
#                        (after `scripts/local.sh job job-notify`, with INBOX_AFTER_JOB=1) the inbox link
# Not run here (cloud phase): the same checks in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

# Source checks: the note is in the contract, on the log entry, and in the forms; the history is a server-rendered
# component; a note is a target of flags and removals.
grep -q 'StewardNote:' api/openapi.yaml || fail "no StewardNote schema in the contract"
grep -q 'steward_actions:' api/openapi.yaml || fail "a suggested edit does not carry its steward history"
grep -q 'steward-note' api/openapi.yaml || fail "a note is not a target in the contract"
grep -q 'NoteRemoved' internal/data/types.go || fail "the log entry cannot mark a note removed"
grep -q 'SetNoteRemoved' internal/data/ports.go || fail "no port to remove a note"
grep -q 'kindStewardNote' internal/writeapi/moderation.go || fail "write-api takes no steward-note target"
grep -q 'StewardHistory' 'app/src/routes/suggestions/[id]/+page.svelte' || fail "the suggested edit page has no history"
grep -q 'StewardHistory' 'app/src/routes/bills/[bill]/v/[version]/sec/[section]/+page.svelte' ||
	fail "the section suggestions page shows no latest action"
grep -q 'log-note' app/src/routes/log/+page.svelte || fail "/log shows no note"
ok "the note is in the contract, the log entry, the port, the forms, the pages, and the flag and removal targets (source)"

if [ -n "${GO:-}" ]; then
	go test -race -tags memory -count=1 ./internal/writeapi/ ./internal/readapi/ ./internal/review/ ./internal/contract/ \
		./internal/adapters/memory/ ./internal/adapters/fsdocs/ ./internal/adapters/memwrite/ ./internal/telemetry/ \
		./internal/data/... ||
		fail "Go tests of steward notes and history"
	go test -race -tags local -count=1 ./internal/adapters/fsflags/ ./cmd/write-api/ ||
		fail "Go tests of the local adapters"
	ok "write-api, read-api, contract, and adapter tests (note rules, flag and removal, history, log port)"
	ran=1
else
	echo "skip: GO is not set; the Go tests did not run"
fi

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	LOG=${TMPDIR:-/tmp}/m225-test.log
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && BASE_URL="$STUB_URL" STUB_URL="$STUB_URL" npx playwright test tests/steward-history.spec.ts tests/bill-view.spec.ts --reporter=line --workers=1 --output "${TMPDIR:-/tmp}/m225-pw" >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "steward history checks on the stub"; }
		ok "stub: history oldest first, note labelled user, removed-note mark, latest action on the section page, note on /log"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
	if [ -n "${FLOW_URL:-}" ]; then
		export WRITE_URL="${WRITE_URL:-http://localhost:8082}"
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/steward-history.spec.ts --reporter=line --workers=1 --output "${TMPDIR:-/tmp}/m225-pw" >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "steward history checks on the local stack"; }
		ok "local stack: notes on real actions, the wording stays private, flag and removal, latest action, scripts on and off"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the local stack checks did not run"
	fi
else
	echo "skip: PLAYWRIGHT is not set or app/ is absent; the browser checks did not run"
fi
[ -n "$ran" ] || echo "skip: nothing ran beyond the source checks"
exit 0
