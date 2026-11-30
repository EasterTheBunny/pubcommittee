#!/bin/sh
# M2-10 acceptance (local phase): basic moderation and steward actions.
# Needs the Go toolchain and the module at the repository root (the dev container with the repository
# mounted). No services: every check is a named Go test over the real handlers and adapters.
# Checks: a removal is in the public log with its rule, the moderator's public role id, and without the
# removed text; a wording fix changes the suggestion only after the author accepts, and keeps support;
# a re-anchored suggestion is at its new anchor and keeps its support; a tester without a role cannot
# call a steward or moderator route; a suspended writer cannot write; role grants through admin-api are
# logged without the identity; the log filters by subject and names the actor role; fsdocs, memory, and
# fsflags pass the shared conformance suites.
# Not run here (cloud phase): the same flows in dev against Firestore and Postgres.
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }
LOG=${TMPDIR:-/tmp}/m210-test.log

run() { # run <tags> <package> <test regexp> <message>
	if go test -tags "$1" -race -count=1 -v -run "$3" "$2" >"$LOG" 2>&1 \
		&& grep -q -- '^--- PASS' "$LOG" && ! grep -q -- '^--- FAIL' "$LOG"; then
		ok "$4"
	else
		cat "$LOG"
		fail "$4"
	fi
}

run memory ./internal/writeapi/ 'TestRemovalIsLoggedWithItsRuleAndNotTheText|TestThreadRemovalAndDismissal' \
	"a removal is in the public log with its rule and role id, without the removed text"
run memory ./internal/writeapi/ 'TestWordingFixChangesTheSuggestionOnlyAfterTheAuthorAccepts' \
	"a wording fix changes the suggestion only after the author accepts, and keeps support"
run memory ./internal/writeapi/ 'TestReAnchorKeepsSupportAndFlagChangedMarksStale' \
	"a re-anchored suggestion is at its new anchor and keeps its support"
run memory ./internal/writeapi/ 'TestRolesGateStewardAndModeratorRoutes' \
	"a tester without a role cannot call a steward or moderator route"
run memory ./internal/writeapi/ 'TestSuspensionBlocksTheWriter|TestModeratorCannotSuspendThemself' \
	"a suspended writer cannot write; the log names no account"
run memory ./internal/adminapi/ 'TestRoleGrantsAreLoggedWithoutTheIdentity|TestRolesRoutesNeedARoleStore' \
	"role grants through admin-api are logged without the identity"
run memory ./internal/readapi/ 'TestModerationLogFiltersBySubjectAndNamesTheRole' "the log filters by subject and names the actor role"
run memory ./internal/adapters/memory/ 'TestReview' "memory passes the review conformance suite"
run local ./internal/adapters/fsdocs/ 'TestReview' "fsdocs passes the review conformance suite"
run local ./internal/adapters/fsflags/ 'TestFlag' "fsflags passes the flags conformance suite and survives a restart"
run memory ./internal/adapters/memwrite/ 'TestAccounts|TestFlags' "memwrite passes the accounts and flags suites"

sh test/ci/deps.sh >/dev/null || fail "dependency rules"
ok "dependency rules"
