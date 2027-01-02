# AGENTS.md — internal/data/

Purpose: domain types, typed errors, port interfaces, and the conformance suites every adapter must pass.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: `internal/data`, `internal/data/conformance`, `internal/data/write` and `internal/data/write/conformance`. Does not own: any storage technology, SDK, or adapter.

## Rules
- The eight interface rules in [architecture § Interface rules](../../architecture/README.md#interface-rules) apply to every port: domain types only, domain operations, typed errors, `context.Context` first, opaque cursors.
- Record types that carry text have a `Meta` (`version`, `as_of`, `provenance`, `content_class`). Names follow [design/README.md § Shared vocabulary](../../design/README.md#shared-vocabulary).
- Never import a vendor SDK here (`depguard` enforces it).
- A new port needs: interface, group entry in `groups.go`, a conformance suite, a `memory` implementation, and a wrapper in `internal/telemetry`.
- Suites are exported functions taking a factory (`conformance.Docs(t, factory)`); they test behavior any adapter can show, and list what they cannot check.
- Write-once paths: identical content is a no-op, different content is `ErrConflict`.

- Write-side and private ports (accounts, sessions, roles, signals, push, notify state, review-item writes, flags, snapshot writes, `Keys`) live in `internal/data/write`, never in `internal/data`, so `read-api` never links them (`test/ci/deps.sh`, `depguard`). Types `read-api` serves (threads, suggestions, count snapshots) and their readers stay in `internal/data`.
- No port method takes an account id together with an item id except `write.MySignals`; the signal ledger holds `HMAC(k_signal, account_id ‖ item_id)` only. Every HMAC result is a `data.Keyed` with its key version; `write.Rekeyer` moves rows between versions by key pairs only, never with an account id.
- Suites for `write` ports are in `internal/data/write/conformance`; adapters in `internal/adapters/memwrite` (memory) and, later, `postgres`.

## Commands
- `docker exec pc-<id>-dev go test -tags memory ./internal/data/... ./internal/adapters/memory/...`
- `docker exec pc-<id>-dev go tool golangci-lint run ./internal/data/...`

## Gotchas
- Cursors are opaque to callers and owned by the adapter; suites must not assume their format.
