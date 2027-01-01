#!/bin/sh
# M2-23 acceptance (local phase): reason tags and rider picks on the Oppose (design/tasks/m2/23-oppose-reasons-and-riders.md).
# Source checks always run. The rest is skipped without its environment, and a failed check fails:
#   GO=1                 the Go tests over the real handlers and ports: one write for an Oppose with reasons and
#                        sections, Support and withdrawal clear them, refusals, no tier or key link on a tag row, the
#                        form page, the batcher's shares and "fewer than N", the brief; with PC_POSTGRES_DSN set the
#                        same on PostgreSQL (copy of the tables without keys); run in the dev container
#   READ_API_URL WRITE_API_URL WRITE_API_PUBLIC_URL APP_URL WEB_ORIGIN [BATCH_CMD]
#                        check.mjs against a running stack; BATCH_CMD (the batcher binary or a wrapper that sets its
#                        environment) adds the batch checks: snapshot rows equal the published counts and shares, and
#                        N=2 reads "fewer than 2" in the snapshot, the brief, and the brief page
#   PLAYWRIGHT=1 FLOW_URL=<app on the local stack> [WRITE_URL=<write-api as browsers reach it>]
#                        app/tests/oppose-reasons.spec.ts, desktop and phone, scripts on and off
#   PLAYWRIGHT=1 FLOW_URL=<app started without REVIEW_PAGE_MAX_AGE> REVIEW_ALT_URL=<app started with REVIEW_PAGE_MAX_AGE=5> [REVIEW_ALT_AGE=5]
#                        app/tests/review-cache.spec.ts: review pages say max-age=20 by default and the configured age
#                        otherwise, other pages keep 60, and the service worker serves no copy older than its age
#   PLAYWRIGHT=1 STUB_URL=<app on app/tests/stub-api.mjs>   brief.spec.ts: reason shares and rider shares of the opposers
# Not run here (cloud phase): the same checks in dev with Google sign-in.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
ran=""

# Source checks: rider tags have no route of their own; the Oppose form and the dialog offer the reasons; the
# tag rows carry no tier; the ledger change is atomic.
# They need the sources; the compose acceptance container mounts only test/, so there they are skipped (they
# run in CI and in the dev container).
if [ -f api/openapi.yaml ] && [ -d internal ] && [ -d app/src ]; then
	grep -q 'enum: \[support, bill_signal\] }' api/openapi.yaml || fail "the signal route still takes rider_tag"
	grep -q 'oppose_reasons' api/openapi.yaml || fail "the brief has no oppose_reasons"
	grep -q 'Apply(ctx context.Context, c Change) error' internal/data/write/signals.go || fail "no atomic ledger change"
	grep -q 'A tag carries no tier' internal/writeapi/opposetags.go || fail "a tag row may carry a tier"
	grep -q "name: 'reasons'" app/src/lib/writeOps.ts || fail "the in-page Oppose form has no reasons"
	grep -q 'opBillOppose' internal/writeapi/formtable.go || fail "the form table has no Oppose row"
	ok "no rider route of its own; the brief has oppose_reasons; one atomic ledger change; tags hold no tier; the Oppose form has reasons (source)"
else
	echo "skip: the sources (api/, internal/, app/src/) are not mounted; the source checks did not run"
fi

if [ -n "${GO:-}" ]; then
	go test -race -tags memory -count=1 -run 'Oppose|Reason|Rider|TagRows|Switching|Tag|Removal|Dismissal|ModeratorAndSteward' ./internal/writeapi/ ./internal/batcher/ ./internal/readapi/ ./internal/contract/ ||
		fail "Go tests of the reasons and rider picks"
	go test -race -tags memory -count=1 ./internal/data/... ./internal/adapters/memwrite/ ./internal/adapters/postgres/ ./internal/telemetry/... ./internal/notify/ ||
		fail "Go tests of the ledger port and its adapters"
	go test -race -tags local -count=1 ./cmd/job-batcher/ || fail "Go tests of the batch job"
	ok "write-api, batcher, brief, contract, and ledger port tests (PostgreSQL ones run when PC_POSTGRES_DSN is set)"
	ran=1
else
	echo "skip: GO is not set; the Go tests did not run"
fi

if [ -n "${READ_API_URL:-}" ] && [ -n "${WRITE_API_URL:-}" ]; then
	export WRITE_API_PUBLIC_URL="${WRITE_API_PUBLIC_URL:-$WRITE_API_URL}"
	node test/acceptance/M2-23/check.mjs || fail "checks against the running stack"
	ok "one write, cleared by Support and withdrawal, refusals, batch rows and shares, fewer than N, brief and brief page"
	ran=1
else
	echo "skip: READ_API_URL and WRITE_API_URL are not set; the stack checks did not run"
fi

if [ -f app/package.json ] && [ -n "${PLAYWRIGHT:-}" ]; then
	export WRITE_URL="${WRITE_URL:-http://localhost:8082}"
	LOG=${TMPDIR:-/tmp}/m223-test.log
	if [ -n "${FLOW_URL:-}" ]; then
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/oppose-reasons.spec.ts --reporter=line --workers=1 >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "browser checks on the local stack"; }
		ok "the Oppose offers the reasons and the sections of the latest version, with and without scripts, desktop and phone"
		(cd app && BASE_URL="$FLOW_URL" npx playwright test tests/review-cache.spec.ts tests/sw-policy.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "review page cache checks"; }
		ok "review page cache: default 20 s, a configured age (when REVIEW_ALT_URL is set), the service worker's copy never older"
		ran=1
	else
		echo "skip: FLOW_URL is not set; the browser checks on the stack did not run"
	fi
	if [ -n "${STUB_URL:-}" ]; then
		(cd app && BASE_URL="$STUB_URL" STUB_URL="$STUB_URL" npx playwright test tests/brief.spec.ts --project=desktop --reporter=line >"$LOG" 2>&1) ||
			{ cat "$LOG"; fail "brief checks on the stub"; }
		ok "stub: the brief shows each reason and rider section with its share of the opposers, or fewer than N"
		ran=1
	else
		echo "skip: STUB_URL is not set; the stub checks did not run"
	fi
else
	echo "skip: PLAYWRIGHT is not set or app/ is absent; the browser checks did not run"
fi
[ -n "$ran" ] || echo "skip: nothing ran beyond the source checks"
exit 0
