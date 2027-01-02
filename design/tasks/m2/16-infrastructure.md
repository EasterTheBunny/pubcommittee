# M2-16 — Infrastructure for Writes (cloud phase)

**Phase:** cloud.

## Goal

`dev`, `staging`, and `prod` gain what M2 needs, from the public modules and the private deployment repository: the domain, `write-api`, serverless Postgres, KMS keys, secrets, and schedules for `job-batcher` and `job-notify`, all scaling to zero.

## Read first

- [architecture § Hosting](../../../architecture/README.md#hosting), [§ Fixed-cost traps to avoid](../../../architecture/README.md#fixed-cost-traps-to-avoid), [§ Environments and delivery](../../../architecture/README.md#environments-and-delivery)
- M1-15 and M1-17 (modules, deployment repository, promotion by signed tags since M1-17b)
- [M2-00](00-decisions-and-prerequisites.md) (domain, Postgres vendor, edge rate limits)

## Scope

**In (public modules, `infra/`)**
- Modules or module changes for: serverless Postgres (vendor from M2-00), KMS key ring and keys (from [M2-03](03-cloud-keys.md): MAC `HMAC_SHA256` keys `k-signal`, `k-reviewer`, `k-identity`, `k-author`, `k-rate` at one shared version, symmetric `k-my-signals` and `k-push`; IAM per key and unit; a second test key ring in `dev` for the conformance suite), Secret Manager secrets (OAuth client secrets, VAPID private key), `write-api` service, `job-batcher` and `job-notify` jobs with Cloud Scheduler, custom domain on the hosting edge for `<domain>` and `api.<domain>`.
- `infra/examples/` plans with fake values and no credentials.

**In (deployment repository, proposed as diffs)**
- Each environment's units, IAM per unit (least privilege, as in [M2-03](03-cloud-keys.md)), schedules, and the domain.
- Per-reader rate limits at the edge, if [M2-00](00-decisions-and-prerequisites.md) brings them into M2.

**Out**
- Agents never run `tofu apply`, `gcloud`, or cloud CLIs; the operator does.

## Requirements

- No fixed-cost resource unless the operator approves it (for example a load balancer for Cloud Armor).
- `read-api` gets no SQL, KMS, or secret access.
- Writes are never cached at the edge; credentialed responses never cache.

## Acceptance criteria

- `infra/examples/` validates and plans in CI with fake values.
- `dev` serves the app at `dev.<domain>`, `read-api` at `api.dev.<domain>`, and `write-api` at `account.dev.<domain>` over TLS, each through its own Firebase Hosting site; Postgres and KMS reachable only from the units that need them.
- With no traffic for a day, billed compute stays near zero.

## Unit configuration and access (from M2-05, M2-27, M2-28)

Every cloud unit refuses emulator hosts and local switches (`COOKIE_INSECURE`, `POSTGRES_DSN`, `LOCAL_KEYS_SECRET`, `VAPID_DIR`) and checks its configuration before any network call. Secret references have the form `projects/<project>/secrets/<name>/versions/<n|latest>`.

| Unit | Plain configuration | Secret references | Access |
| --- | --- | --- | --- |
| `read-api` | `GCP_PROJECT`, `GCS_BUCKET`, `FIRESTORE_DATABASE`, `RATE_LIMITS`, `CLIENT_IP_HEADER`, `PUBLIC_UI_URL` | none | Firestore viewer, bucket object viewer; no SQL, KMS, or secret |
| `job-exports` | `GCP_PROJECT`, `GCS_BUCKET`, `FIRESTORE_DATABASE` | none | Firestore viewer, bucket object admin (writes exports) |
| `write-api` | `WEB_ORIGIN`, `PUBLIC_URL` (one label in front of the web host), `GOOGLE_CLIENT_ID`, `FACEBOOK_APP_ID`, `KMS_KEY_RING`, `KMS_KEY_VERSION`, `KMS_OLDEST_KEY_VERSION`, `KMS_OLDEST_IDENTITY_KEY_VERSION` (both default 1), `VAPID_PUBLIC_KEY`, `GCP_PROJECT`, `GCS_BUCKET`, `FIRESTORE_DATABASE`, `INVITES`, and the shared settings (`SESSION_TTL`, `WRITE_API_LIMITS`, `SUGGESTION_MAX_LINES`, …) | `GOOGLE_CLIENT_SECRET_REF`, `FACEBOOK_APP_SECRET_REF`, `POSTGRES_DSN_SECRET_REF` | Firestore user, bucket object viewer, secret accessor on its three secrets, KMS MAC sign on the five MAC keys and encrypt and decrypt on `k-my-signals` and `k-push`; outbound to Google, Facebook, and Neon |
| `job-batcher` | `GCP_PROJECT`, `FIRESTORE_DATABASE`, `BATCH_INTERVAL`, `BATCH_THRESHOLD`, `BRIEF_MINIMUM` | `POSTGRES_DSN_SECRET_REF` | Firestore user (writes public snapshots), secret accessor on the DSN; no bucket, no KMS (enforced by `test/ci/deps.sh` and depguard) |
| `job-notify` | `GCP_PROJECT`, `GCS_BUCKET`, `FIRESTORE_DATABASE`, `KMS_KEY_RING`, `KMS_KEY_VERSION`, `VAPID_PUBLIC_KEY`, `VAPID_SUBJECT` (`mailto:` or `https://`) | `POSTGRES_DSN_SECRET_REF`, `VAPID_PRIVATE_KEY_SECRET_REF` | Firestore viewer, bucket object viewer, and object user on the one object `feed/entries.json` (each append of review events replaces it), secret accessor on its two secrets, KMS decrypt on `k-my-signals` and `k-push` and MAC sign on `k-author` only (the adapter can encrypt and sign with the other keys; IAM is what stops it); outbound to browser push services and Neon |
| `job-rekey` (no schedule; run by hand in a key rotation) | `KMS_KEY_RING`, `KMS_KEY_VERSION`, `KMS_OLDEST_KEY_VERSION` | `POSTGRES_DSN_SECRET_REF` | Secret accessor on its one secret, KMS MAC sign on `k-signal` and `k-reviewer` only, encrypt and decrypt on `k-my-signals` and `k-push` |

- The Firebase Hosting site for `account.<domain>` must forward `__session` to `write-api` (Hosting forwards no other cookie).
- `job-notify --init-vapid` is local only; the deployed VAPID pair is generated by the operator, private key to Secret Manager, public key as plain configuration of `write-api` and `job-notify`.

## Open questions

- Domain: decided (operator, 2026-11-29); the name is a deployment-repository value, `<domain>` here.
- Deploy the updated `internal/adapters/firestore/indexes/firestore.indexes.json` (copied into the deployment repository's `stack/`): M2-28 adds 9 composite indexes and 5 exemptions.
- Decided (operator, 2026-11-29): hostnames and `__session` as in [M2-00](00-decisions-and-prerequisites.md); `job-batcher` hourly and `job-notify` every 5 minutes on Cloud Scheduler; Neon `aws-us-east-2`, direct endpoint, its URL in Secret Manager readable only by `write-api`, `job-batcher`, `job-notify`.
- Decided (operator, 2026-11-29): Postgres vendor Neon (measure resume latency on the first sign-in after idle); per-reader edge rate limits after M2, so no load balancer or Cloud Armor here.

## Decisions recorded (M2-16 public modules)

- Merged c2f4243. Rechecked by the orchestrator: `test/acceptance/M1-15/run.sh` in the OpenTofu 1.10 image (fmt, validate, plan with fake values and no credentials: 85 to add; no fixed-cost resource; KMS only in `kms_keys`, with `prevent_destroy`, no rotation period, no admin or verify role; no secret version anywhere).
- New modules: `kms_keys` (inputs `project`, `location`, `key_ring_name`, optional `mac_key_ids`, `encryption_key_ids`, `protection_level` default `SOFTWARE`, and `key_access`: key id to `sign`, `encrypt_decrypt`, `decrypt` member sets; outputs `key_ring_id`, the `KMS_KEY_RING` value, and `key_ids`) and `secret` (input `secrets`: id to `accessors`; outputs `version_refs`, `secret_ids`). `bucket` gains `object_creators` (for `job-notify` on the objects bucket, which holds the feed).
- Existing modules cover the rest: `cloud_run_job`'s `schedule` (its `secret_env` is unused, since units read secrets by reference), `cloud_run_service` for `write-api` (public invoker, required by Hosting), `firebase_hosting_edge` with one custom domain per site.
- A second key ring for the `dev` conformance suite is a second `kms_keys` instance.
- Removing `kms_keys` from a stack needs a manual state removal (`prevent_destroy`). Next module tag: `modules/v0.3.0` (operator).
- Still open (cloud phase): every acceptance criterion in `dev`, after the deployment-repository diff is applied.
- Deployment-repository changes (orchestrator, 2026-11-29): two patches and an operator runbook, kept outside both repositories. Step 1 (foundation): modules at `modules/v0.3.0`; unit accounts for `write-api`, `job-batcher`, `job-notify`; KMS ring (plus a test ring in `dev`), four empty secrets, scheduler account; objects-bucket grants; custom domains on the web and API sites; `write-api`, both jobs, and the `account` site created only once their images and hostnames exist; smoke tests for `write-api` and dry runs of both jobs; the M2-28 index file. Step 2: `units.txt` gains the three units. Validated with `tofu validate` and `fmt -check` against the merged modules; not planned (needs the tag and credentials).
- Order: land `main`, tag `modules/v0.3.0`, apply step 1, DNS, sign-in clients, Neon and secret values, step 2 and `deploy-dev`. No promotion to `staging` or `prod` until `dev` runs M2 (until then the `app` has no `write-api` address).
- Corrected (operator, 2027-01-01): `job-notify` needs to replace the feed object, which create-only bucket access refuses (seen in `dev`), and to sign with `k-author` (M2-03; found by reading the code). The smoke tests did not catch either: a dry run skips the feed write, and no account had a device yet.
- Open: Firebase Hosting passes no country header, so `COUNTRY_HEADER` stays unset and invited testers sign up with `us_at_signup` false; the US check needs a source (an edge header or an in-memory lookup) before public sign-up.

