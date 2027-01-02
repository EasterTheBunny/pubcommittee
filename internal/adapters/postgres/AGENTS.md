# AGENTS.md — internal/adapters/postgres/

Purpose: the private SQL ports of `internal/data/write` on PostgreSQL through pgx, with the schema as migrations.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: the adapter, `migrations/`. Does not own: the ports and conformance suites (`internal/data/write`), wiring (`cmd/`), the managed database (M2-16).

## Rules
- Only `write-api`, `job-batcher`, `job-notify`, and `job-rekey` link this package; `read-api` never does (`test/ci/deps.sh`).
- No column holds a raw provider subject, email, IP address, or provider name (architecture § Personal data inventory). `schema_test.go` fails if one appears. `signals`, `reviewers` (M2-08b, keyed by a separate `reviewer` HMAC key), `request_reasons`, `snapshots`, `flags`, and `mod_actions` (M2-28: the reporter and actor are keyed hashes beside a key version, so moderation data stays out of the store read-api reads) hold no account id.
- Every HMAC value sits beside a key-version column. Days are `date`, not timestamps.
- Sessions are stored by SHA-256 of the cookie value.
- Migrations: `migrations/<version>_<name>.up.sql` and `.down.sql`, both required, embedded. They are applied by `DB.Migrate` (advisory lock, one transaction per run, safe at every start); the service that links the adapter calls it at start. `DB.MigrateDown(n)` reverts. Never edit a shipped migration; add one.
- Errors map in `mapErr` only: unique violation is `ErrConflict`, foreign key `ErrNotFound`, check `ErrInvalid`, connection loss `ErrUnavailable`.
- One-per-person is the primary key on `signal_key`; `Signals.Create` is one `INSERT ... ON CONFLICT` with no read first, and `Signals.Replace` (a switch of a bill signal) is one upsert, so a batch never sees a person without a signal in between. `Signals.Apply` (M2-23) does a bill signal's switch together with its reason tags and rider picks in one transaction; tag rows hold no tier.
- Lists page by key (`encodeCursor`), never by offset.

## Commands
- `docker compose --profile postgres up -d --wait postgres`, then
  `docker exec -e PC_REQUIRE_POSTGRES=1 -e PC_POSTGRES_DSN=postgres://pc:pc-local-only@postgres:5432/pc <dev> go test -count=1 ./internal/adapters/postgres/...` (the dev container joins the compose network).
- `docker exec <dev> go tool golangci-lint run ./internal/adapters/postgres/...`

## Gotchas
- Tests skip without `PC_POSTGRES_DSN`; `PC_REQUIRE_POSTGRES=1` (CI) makes that a failure. Each test case gets its own schema (search_path), so cases run in parallel.
- `my_signals`, `push_subscriptions`, `notify_state`, and `sessions` have no foreign key to `accounts`, so deleting an account does not remove them; the service deletes them (the memory adapter behaves the same).
