# M2-28 — Cloud Stores and Wiring for Review Data

**Phase:** cloud (code and tests against emulators and Postgres; no cloud account). Runs before [M2-16](16-infrastructure.md) (operator, 2026-11-29). Found while merging the M2-05 cloud code: the `gcp` target has no store for review items, published counts, flags, or moderator history, so a `dev` deploy could only sign people in.

## Goal

Every M2 feature that runs on `scripts/local.sh up` can run on the `gcp` target: each review port has a cloud adapter that passes the same conformance suite as the local one, and every M2 binary's `gcp` wiring opens it.

## Read first

- [architecture § Ports](../../../architecture/README.md) (`ReviewItems`, `Flags`, `SnapshotStore`, `ModActions`, the M2-10 and M2-24 notes), [§ SQL](../../../architecture/README.md#sql-private-small), and the `read-api` dependency rule
- `internal/data/write/conformance/` (review, flags, modactions, reviewers) and `internal/data/conformance/docs.go`
- `internal/adapters/fsdocs` (review, snapshots) and `internal/adapters/fsflags` (flags, actions): the local behaviour to match
- [M1-03b](../m1/03b-cloud-storage-adapters.md) (Firestore adapter, emulator tests), [M2-02](02-postgres-adapter.md), [M2-03](03-cloud-keys.md), [M2-05](05-write-api-sign-in-sessions.md) "Decisions recorded"

## Decisions (orchestrator, 2026-11-29; confirmed by the operator, 2026-11-29)

1. **Public review documents in Firestore:** threads, comments, suggestions and their revisions and steward history, and published snapshots (counts and the brief) implement `write.ReviewItems`, `data.ReviewReader`, `write.SnapshotStore` (public copy) and `data.Snapshots` in `adapters/firestore`. `read-api` reads them there, as it reads `fsdocs` locally.
2. **Private moderation data in Postgres:** `write.Flags` and `write.ModActions` go in `adapters/postgres`, beside the other private ports. Flags carry reporter keys and are seen only by moderators, and a moderator's history is keyed by their actor key; neither belongs in the store `read-api` can read. This reverses the architecture note that the cloud `Flags` adapter is Firestore.
3. **No account id** in any Firestore document (pseudonym and author key only, as today).

## Scope

**Part A: adapters (start now)**
- `adapters/firestore`: the four ports above, passing `internal/data/write/conformance` (review) and the snapshot and review-reader suites against the Firestore emulator; an equivalent of `AllSuggestions` so `job-notify` can find steward events (architecture M2-24 note); `GetLogEntry` and `SetNoteRemoved` tested against the emulator (untested since M2-25).
- Composite indexes for every new query in `internal/adapters/firestore/indexes/firestore.indexes.json` (the deployment copies this file).
- `adapters/postgres`: `Flags` and `ModActions` with a migration, passing their conformance suites against Postgres 17.

**Part B: wiring (after the M2-05 cloud code merges, since it owns `cmd/write-api/wiring_cloud.go`)**
- `internal/cloudports`: `Reviews` and `Snapshots` for `read-api` and `job-exports` (the M2-14 cloud note).
- `cmd/write-api` gcp: turn on the review, moderation, and notification routes with the new stores.
- `cmd/job-batcher` and `cmd/job-notify` gcp wiring in place of `errCloudPhase`: Postgres DSN and the VAPID private key from Secret Manager by reference (`gcpsecret`), keys from `kmsgcp` (`job-notify` decrypt, and sign with `k-author` only; `job-batcher` no keys), `adapters/webpush`.
- List every env var and secret reference each unit reads, for M2-16.

**Out**
- Infrastructure, IAM, and deploys (M2-16). Real cloud calls.

## Requirements

- `read-api` links no Postgres or KMS (`test/ci/deps.sh`); local-only adapters stay out of `gcp` builds (`test/ci/tags.sh`).
- Firestore tests run against the emulator in a resource-limited container, as in M1-03b; skipped without `FIRESTORE_EMULATOR_HOST` unless a `PC_REQUIRE_FIRESTORE=1` style switch is set by the acceptance script.
- Local and memory behaviour unchanged: every M2 acceptance script still passes.
- Strict lint on all four build tags.

## Acceptance criteria

- Each new adapter passes the same conformance suite as its local counterpart (Firestore against the emulator, Postgres against Postgres 17).
- With the `gcp` build, `write-api`, `job-batcher`, `job-notify`, `read-api`, and `job-exports` start from configuration alone (fake references) up to the first network call, and refuse missing or malformed references with a clear message.
- A test on the `emulator` target runs the review cycle (comment, suggestion, support, batch, read back counts) through the cloud adapters against the Firestore emulator and Postgres.
- **Cloud phase:** the same cycle in `dev` after M2-16.

## Decisions recorded (M2-28 part A)

- Part A merged 4e1914a. Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres and the Firestore emulator, all M2 acceptance, `test/acceptance/M2-28/run.sh` (review, review-reader, snapshot suites, notify scan, log note, indexes on the emulator; Flags and ModActions suites and migration 0004 on Postgres 17; the review cycle through the cloud adapters).
- Decisions 1 to 3 held. `firestore.New` satisfies `ReviewReader`, `ReviewItems`, `Snapshots`, `SnapshotStore`, plus `AllSuggestions` and `AllComments`; the firestore package imports no `write` package, so `read-api` links none. `postgres.NewFlags` and `postgres.NewModActions` are not yet in `write.PrivatePorts` (part B).
- `firestore.indexes.json` gains 9 composite indexes and 5 `body` exemptions; the emulator does not enforce composite indexes, so they are checked in `dev`.
- The orchestrator's emulator run uses `compose.yaml`'s `firestore-emulator` service under its own project with no host ports (project settings deny `docker run` of the cloud-sdk image).

## Decisions recorded (M2-28 part B)

- Merged c81abff (after M2-27, no conflicts). Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres and the Firestore emulator, all M2 acceptance including M2-28 (configuration checks on the gcp and emulator tags, `write-api` and `job-batcher` wiring on the emulators), app checks.
- `cloudports.Public()` carries `Reviews` and `Snapshots` from Firestore, for `read-api` and `job-exports`; `OpenDocs` gives `job-batcher` Firestore without a bucket.
- `write-api` gcp turns on the review, moderation, and notification routes: Flags and ModActions from Postgres in `writeapi.ModerationPorts` (not `write.PrivatePorts`), `VAPID_PUBLIC_KEY` required so notification routes cannot be silently off.
- `job-batcher` and `job-notify` gcp wiring replaces `errCloudPhase`; neither has an emulator target (Secret Manager and KMS have no emulator). `job-notify` checks that the public VAPID key matches the private one at start. `job-batcher` links no key adapter (`test/ci/deps.sh`, depguard rule `job-batcher-no-keys`).
- Per-unit configuration and access: [M2-16 § Unit configuration and access](16-infrastructure.md#unit-configuration-and-access-from-m2-05-m2-27-m2-28).
- Still open (cloud phase): the review cycle in `dev` after M2-16.

