# AGENTS.md — internal/adapters/

Purpose: one package per storage or source technology, each implementing ports from `internal/data`.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: adapter packages. Does not own: port definitions or suites (`internal/data`), wiring (`cmd/`).

## Rules
- An adapter implements ports and returns domain types only; vendor types, errors, and timestamps never cross the port. Wrap failures in `data.ErrNotFound`, `ErrConflict`, `ErrUnavailable`, `ErrRateLimited`, `ErrInvalid`.
- The constructor takes a typed config and fails fast on missing values without network calls. Credentials come from workload identity, never config files.
- Every adapter's tests call the conformance suites for the ports it implements. An adapter that fails a suite cannot be wired.
- `kmsgcp` is linked by `write-api`, `job-notify`, and `job-rekey` only (gcp target); never by `read-api` or `job-batcher` (M2-03).
- Local-only adapters (`fsobject`, `fsdocs`, `fsflags`, `localkeys`, `localauth`, `localidp`, `memwrite`) and their helper `fsutil` are never imported from `wiring_gcp.go`.
- Vendor SDKs are imported only inside the adapter package that needs them.
- Adapters do not instrument themselves; `internal/telemetry` wraps ports.

- `memwrite` is the memory stand-in for the private SQL and key ports (`internal/data/write`); one small type per port, not one `Store`, because method names collide. `memory` never imports `internal/data/write`: `read-api` links `memory`.
- `socialidp` is the Google (`openid` only) and Facebook (`public_profile` only) sign-in provider; `gcpsecret` reads client secrets and the SQL DSN from Secret Manager by reference. Both are wired only by `cmd/write-api/wiring_cloud.go`; tests use an in-process fake provider and never reach a real one. Secrets, codes, and tokens never go in an error or log.
- `webpush` (RFC 8030, 8291, 8292) is wired only by `job-notify`, the only holder of the VAPID private key; it sends `write.PushPayload` and nothing else, refuses redirects and non-public addresses, and its tests send only to a local test server. `fakenotify` records messages and sends none.

## Commands
- `docker exec pc-<id>-dev go test -tags memory ./internal/adapters/...`
- `docker exec pc-<id>-dev go tool golangci-lint run ./internal/adapters/...`

## Gotchas
- `memory` is one `Store` behind every port, so text written through `Publisher` reads back through `BillText`; other adapters must keep that same visibility.
- `gcs` and `firestore` tests need the emulators (`docker compose --profile emulator up -d`, then `STORAGE_EMULATOR_HOST`, `FIRESTORE_EMULATOR_HOST`); without them tests skip, and `PC_REQUIRE_EMULATORS=1` turns the skip into a failure (CI sets it). Real-bucket tests run only with `PC_GCS_TEST_BUCKET`, real-KMS tests only with `PC_KMS_TEST_RING_A` and `PC_KMS_TEST_RING_B`.
- Never assert stand-in ETag values; the adapters' ETag is the content SHA-256. Under heavy contention the Firestore emulator aborts some transactions ("Transaction lock timeout"); `ApplyLogged` then returns `ErrConflict` and applies nothing, so tests assert that, not that every writer succeeds.
