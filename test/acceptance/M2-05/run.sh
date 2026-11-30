#!/bin/sh
# M2-05 acceptance (local phase): write-api sign-in, sessions, and write barriers.
# Needs the Go toolchain and the module at the repository root (the dev container with the
# repository mounted) and PostgreSQL from the postgres profile of compose.yaml:
#   PC_POSTGRES_DSN    for example postgres://pc:pc-local-only@postgres:5432/pc
# Optional, against a running write-api (docker compose --profile app up -d write-api):
#   WRITE_API_URL      its base URL as this script reaches it, for example http://write-api:8080
#   WRITE_API_ORIGIN   the Origin it allows (its WEB_ORIGIN), for example http://localhost:3000
# Checks, each a named Go test: sign-in, session, and sign-out end to end with the stand-in provider
# (also on PostgreSQL, where no table holds the provider subject, an address, or the cookie value, and
# the logs hold none); a wrong Origin, a missing or stale anti-forgery token, and a bearer token are
# refused with a problem response; a burst over the per-account limit gets 429 with Retry-After;
# an uninvited account and a suspended one are refused; every response matches api/openapi.yaml.
# Not run here (cloud phase): Google and Facebook sign-in in dev on api.<domain>.
set -eu
cd "$(dirname "$0")/../../.."
# The compose acceptance runner mounts only ./test: nothing to build there.
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

if [ -z "${PC_POSTGRES_DSN:-}" ]; then
	fail "PC_POSTGRES_DSN is not set; start the postgres profile (docker compose --profile postgres up -d)"
fi
export PC_REQUIRE_POSTGRES=1

run() { # run <test regexp> <message>
	if go test -tags memory -race -count=1 -v -run "$1" ./internal/writeapi/ >/tmp/m205-test.log 2>&1 \
		&& grep -q -- '^--- PASS' /tmp/m205-test.log && ! grep -q -- '^--- FAIL' /tmp/m205-test.log; then
		ok "$2"
	else
		cat /tmp/m205-test.log
		fail "$2"
	fi
}

go test -tags memory -race -count=1 ./internal/writeapi/... ./internal/adapters/localidp/... >/tmp/m205-all.log 2>&1 \
	|| { cat /tmp/m205-all.log; fail "write-api and stand-in provider tests"; }
ok "write-api and stand-in provider tests pass (race detector on)"

run 'TestSignInSessionSignOut|TestCookieAttributes' "sign-in, session, and sign-out work end to end; cookie is HttpOnly, Secure, SameSite=Lax, host-only"
run 'TestPostgresHoldsNoSubjectOrAddress|TestNoProviderSubjectOrAddressInLogs' "no provider subject, address, or cookie value in SQL or logs"
run 'TestWriteBarriers|TestStaleTokenAfterNewSignIn|TestBearerAndAnonymous|TestCORSAllowedOrigin|TestCORSOtherOrigins' "wrong Origin, missing or stale token, and bearer token are refused with a problem response"
run 'TestRateLimitPerAccount' "a burst over the per-account limit gets 429 with Retry-After"
run 'TestUninvitedAndSuspendedAreRefused' "an uninvited or suspended account is refused"
run 'TestMeMatchesTheContract' "real handlers match api/openapi.yaml"

if [ -n "${WRITE_API_URL:-}" ]; then
	WRITE_API_ORIGIN=${WRITE_API_ORIGIN:?WRITE_API_ORIGIN is required with WRITE_API_URL}
	export WRITE_API_URL WRITE_API_ORIGIN
	run 'TestLiveSignInAndBarriers' "running write-api: stand-in sign-in, barriers, burst limit, sign-out"
else
	echo "skip: running write-api (set WRITE_API_URL and WRITE_API_ORIGIN to check it)"
fi

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules: read-api links no write-api code; a gcp write-api links no stand-in provider, local keys, or memory adapter"
sh test/ci/tags.sh >/dev/null || fail "build tags"
ok "no-tag build fails; every target tag builds"
