#!/bin/sh
# M2-07 acceptance (local phase): support, bill-level signals, rider tags, markup requests.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). No services: every check is a named Go test over the real handlers and the memory ports,
# with every request and response checked against api/openapi.yaml.
# Checks: a second support by one person is the same single signal and a withdrawal leaves the next
# aggregation; a bill signal switches directly between support and oppose; signals freeze when the bill
# closes; rider tags only with an Oppose that has the reason unrelated-riders (M2-23); a markup request needs an eligible bill, takes an optional (empty
# allowed) private reason, and withdrawal deletes the reason; a person lists and withdraws only their own
# signals; the ledger and the reasons hold no account link without the signal key; barriers on every route.
# Not run here (cloud phase): signalling in dev against the managed Postgres.
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m207-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/writeapi/ 'TestSupportOncePerPersonAndWithdraw' \
	"a second support is one signal; a withdrawal leaves the next aggregation"
run memory ./internal/writeapi/ 'TestBillSignalSwitchesDirectly|TestSignalsFreezeWhenTheBillCloses' \
	"bill signal switches support and oppose directly; signals freeze when the bill closes"
run memory ./internal/writeapi/ 'TestOpposeWithReasonsAndRidersIsOneWrite|TestSwitchingOrWithdrawingClearsReasonsAndRiders|TestRefusedTagWritesChangeNothing' \
	"rider tags are section picks on an Oppose (M2-23): one write, cleared by a Support or a withdrawal, refused without the reason"
run memory ./internal/writeapi/ 'TestMarkupRequests|TestMarkupReasonIsBounded' \
	"markup request needs an eligible bill; reason optional, empty allowed, deleted with the request"
run memory ./internal/writeapi/ 'TestOwnSignalsArePrivate' "a person lists and withdraws only their own signals"
run memory ./internal/writeapi/ 'TestLedgerHoldsNoAccountLink' \
	"stored signals and reasons hold no account link; only the signal key recomputes it"
run memory ./internal/writeapi/ 'TestSignalWritesNeedTheBarriers' "signal routes need a session, Origin, and anti-forgery token"

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
