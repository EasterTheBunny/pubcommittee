#!/bin/sh
# M2-01 acceptance (local phase): write ports and domain types.
# Run inside the dev container with the repository mounted at /src (cwd = repository root or below).
# 1. Memory adapters and localkeys pass every conformance suite (incl. the signal privacy suite).
# 2. read-api (every target tag) links no write port, SQL, or key package.
set -eu
cd "$(dirname "$0")/../../.."
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

go test -count=1 -tags memory ./internal/data/... ./internal/adapters/memwrite/ ./internal/adapters/memory/ \
	./internal/adapters/localkeys/ ./internal/telemetry/... >/tmp/m201-test.log 2>&1 \
	|| { cat /tmp/m201-test.log; fail "conformance suites"; }
ok "memory adapters and localkeys pass the conformance suites"

go test -count=1 -tags memory -run 'TestSignalPrivacy' -v ./internal/adapters/memwrite/ 2>&1 | grep -q -- '--- PASS: TestSignalPrivacy' \
	|| fail "signal privacy test did not pass"
ok "signals store cannot answer which items an account signalled without MySignals and the key"

sh test/ci/deps.sh >/dev/null && sh test/ci/deps_test.sh >/dev/null || fail "dependency rules"
ok "dependency rules"

for tag in memory local gcp emulator; do
	if go list -deps -tags "$tag" ./cmd/read-api | grep -E '/internal/data/write|/adapters/(memwrite|localkeys|postgres|kmsgcp)|jackc/pgx|cloud\.google\.com/go/kms'; then
		fail "read-api ($tag) links a write port, SQL, or key package"
	fi
done
ok "go list -deps ./cmd/read-api has no write port, SQL, or key package (all tags)"
