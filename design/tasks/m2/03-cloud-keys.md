# M2-03 — Cloud Key Adapter

**Phase:** cloud.

## Goal

`adapters/kmsgcp` implements the `Keys` port with Cloud KMS, so HMAC and encryption keys never leave the key service in deployed environments.

## Read first

- [architecture § Components](../../../architecture/README.md#components) (key management) and [§ SQL](../../../architecture/README.md#sql-private-small) (`k_signal`, `my_signals` key, subscription key)
- [M2-01](01-write-ports-and-domain.md) (`Keys` port)

## Scope

**In**
- HMAC (`k_identity`, `k_signal`, `k_rate`) and encrypt/decrypt (`my_signals`, push subscriptions) through KMS calls.
- Key rotation procedure from [M2-00](00-decisions-and-prerequisites.md), with a re-keying job if `k_signal` rotation needs one.
- The same conformance suite as `localkeys`, run against a real `dev` key (C1).

**Out**
- Creating keys and IAM bindings ([M2-16](16-infrastructure.md)).

## Requirements

- No key material in images, environment variables, or logs.
- Each unit holds only the key permissions it needs: `write-api` (identity, signal, my-signals, subscription), `job-notify` (my-signals decrypt, subscription decrypt, author sign), `job-batcher` (none beyond SQL reads).
- `read-api` never links this adapter.

## Acceptance criteria

- `kmsgcp` passes the `Keys` conformance suite against a `dev` key.
- The documented rotation procedure runs once in `dev` on test data and leaves every signal reachable.

## Open questions

- Rotation procedure ([M2-00](00-decisions-and-prerequisites.md)).

## Decisions recorded (M2-03 code run)

- Code and tests done (merged 1e9ee53). Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres, all M2 acceptance, `go test -tags gcp` for kmsgcp, `test/ci/tags.sh` and `deps.sh`; `read-api` links no KMS package. `cloud.google.com/go/kms v1.35.0`.
- The `Keys` conformance suite passes against an in-process fake KMS. Against a real `dev` key it needs two key rings, since the suite's factory takes a seed and checks that a different secret gives a different result.
- Rotation procedure written (architecture § Adapters, `internal/adapters/kmsgcp/AGENTS.md`); the re-keying job itself is not built here and waits for the first real rotation.
- Each HMAC is a KMS call (latency and about $0.03 per 10,000 operations); acceptable for the prototype, measured in `dev`.
- Decided (operator, 2027-01-01): `job-notify` also gets sign access on `k-author`. It recomputes a subscriber's author key to tell whether they wrote an item, which the decrypt-only access first planned did not allow. The cost is that the job can link an account to what it wrote; nothing joined is stored.
- Real-KMS test written (`internal/adapters/kmsgcp/realkms_test.go`): the `Keys` suite over two key rings, plus every key of each ring. It skips unless the operator sets `PC_KMS_TEST_RING_A` and `PC_KMS_TEST_RING_B`. Passed against the two `dev` key rings (operator, 2027-01-01).
- Re-keying job and sign-in fix built (2027-01-01): `cmd/job-rekey`, `write.Rekeyer`, `internal/writeapi/rekey.go`. A whole rotation runs in tests on memory and PostgreSQL, with the local key service. `k-author` is not rotated (pseudonyms and the author keys in public review documents depend on it); `k-identity` version N stays enabled until every person has signed in again.
- Still open (cloud phase): the rotation criterion, one run in `dev` on test data. It needs `job-rekey` deployed there. Until that run passes `KMS_KEY_VERSION` stays at 1 everywhere.

