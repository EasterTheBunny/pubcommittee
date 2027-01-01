#!/bin/sh
# M2-09 acceptance (local phase L0-L1): inbox and content-free device notifications.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). The checks without Postgres are named Go tests over the real join, handlers, and adapters.
# The check on Postgres needs PC_POSTGRES_DSN (for example postgres://pc:pc-local-only@postgres:5432/pc, the
# compose postgres service); without it the script prints skip: and still exits 0.
# Never sends to a real push service: the Web Push adapter is tested against a local test server only.
# Checks: the inbox lists an event on an item the person supported (or wrote) and not on others; a new
# version reaches bill signals and supporters of the bill's suggestions; review events are added to the
# feed once; the push payload is only {"kind":"updates"}, encrypted to RFC 8291 (key schedule matches the
# RFC's test values) and signed with VAPID; a gone subscription is deleted and a failed device keeps the
# cursor; subscriptions are validated, per device, and removable; a database dump shows which accounts have
# devices and holds no item id or plain endpoint; the development key pair is usable and its private key
# is mode 0600.
# Not run here: L2 (a browser on localhost, subscribed through the app, shows the notification after
# `scripts/local.sh job job-notify`; operator) and the cloud phase (an installed app in dev).
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m209-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/notify/ 'TestInboxListsEventsOnItemsTheyTookPartIn|TestAuthorsHearAboutTheirOwnSuggestions|TestNewVersionReaches' \
	"an event reaches the person who supported or wrote the item, and not others"
run memory ./internal/notify/ 'TestEmitFindsRevisionStaleAndRemovedOnce|TestRunEmitsEventsThenNotifies' \
	"review events are added to the feed once, with no text and no account"
run memory ./internal/notify/ 'TestRunSendsOneContentFreePush|TestTransientFailureKeepsTheCursor' \
	"one content-free push per device; a gone subscription is deleted; a failed device keeps the cursor"
run memory ./internal/adapters/webpush/ 'TestRFC8291Keys|TestPayloadIsContentFreeAndSigned|TestGoneAndTransientAnswers|TestEndpointValidation' \
	"Web Push: RFC 8291 key schedule, payload only {\"kind\":\"updates\"}, VAPID signature, gone answers, no private addresses"
run memory ./internal/writeapi/ 'TestInboxJoinsOwnListAndOwnItemsWithTheFeed|TestPushSubscriptionsAreStoredPerDeviceAndRemoved' \
	"write-api inbox, read cursor, public key, and subscription routes match the contract"

if [ -z "${PC_POSTGRES_DSN:-}" ]; then
	echo "skip: PC_POSTGRES_DSN is not set; the Postgres check (a dump holds devices, not items) did not run"
else
	export PC_REQUIRE_POSTGRES=1
	run local ./cmd/job-notify/ 'TestJobOnPostgresSendsContentFreePushAndStoresNoItemList|TestInitVAPID' \
		"on Postgres: a dump shows which accounts have devices, not which items; the development key pair"
fi

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
