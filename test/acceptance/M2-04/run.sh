#!/bin/sh
# M2-04 acceptance: the spec (read-api and write-api routes) is valid OpenAPI 3.1, generated Go and
# TypeScript code is current and compiles, every new operation has a contract example that validates
# against the spec, and the spec rules hold: content_class on every text field, no user text in summary
# or preview fields, no author or account filter, write-api never cacheable.
# Run from the repository root inside the dev container, after `npm ci` in app/.
set -eu

if [ ! -f api/openapi.yaml ] || [ ! -f app/package.json ]; then
	echo "skip: M2-04 needs api/openapi.yaml and app/package.json (run it inside the dev container with the repository mounted)"
	exit 0
fi

step() { printf 'ok: %s\n' "$1"; }

sh api/check.sh
step "spec lints as OpenAPI 3.1 and generated code is current"

go build -tags memory ./api/... ./internal/contract/... ./internal/readapi/...
step "generated Go compiles; read-api implements its server interface"

(cd app && npx --no-install tsc --noEmit --ignoreConfig --skipLibCheck --strict src/lib/api/schema.d.ts)
step "generated TypeScript compiles"

go test -count=1 -tags memory ./internal/contract/... ./internal/readapi/...
step "spec rules, per-operation examples for every new route, and the read-api walk"

grep -q "write-api" api/MACHINE-API.md
step "machine API page describes the write routes"
