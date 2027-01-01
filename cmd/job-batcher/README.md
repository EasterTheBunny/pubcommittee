# job-batcher: published counts

Writes one batch of counts ([M2-08](../../design/tasks/m2/08-batcher-and-published-counts.md)). It is the only way a count reaches the public: nothing serves a live total, and a write response carries none.

```sh
scripts/local.sh job job-batcher                    # one batch, the one the clock is in
scripts/local.sh job job-batcher --dry-run          # compute and report; write nothing
scripts/local.sh job job-batcher --window 2026-11-21T14:00:00Z   # a named batch (its start)
```

`scripts/local.sh up` also runs the `batcher` service, which repeats the job every minute with a 5-minute local batch interval (`LOCAL_BATCH_INTERVAL`). The batch rules are the same.

## What a run does

1. Lists every item with a signal (`signals`, private Postgres) and totals the active signals of each.
2. Applies the small-count threshold N: an exact count below N is not published, the snapshot says `suppressed` and the API says `fewer_than` N. The count of support and the count of oppose on one bill are suppressed together.
3. Writes one snapshot per item and batch: first the audit record (`snapshots` in Postgres), then the public document read-api serves (`snapshots` in the data directory). Each is write-once.
4. Prints one JSON report (`batch`, `threshold`, `items`, `published`, `suppressed`, `brief_eligible`, `existing`, `skipped`).

Rerunning a window keeps what an earlier run wrote and writes it again unchanged, so a run that stopped half way completes without moving a published count. A window older than a published batch is refused. A bill signal's oppose count is the item `<bill id>:oppose`; its support count is the item `<bill id>`.

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `BATCH_INTERVAL` | `1h` | Batch length; a batch id is its start, UTC. Prototype value ([M2-00](../../design/tasks/m2/00-decisions-and-prerequisites.md)); the final value is an M2 exit decision. |
| `BATCH_THRESHOLD` | `5` | N. Starts at 5 and grows with the user base. |
| `BRIEF_MINIMUM` | `25` | Support a suggested edit needs to be brief-eligible (the example of design/03 rule 6). A placeholder until a decision is recorded. |
| `POSTGRES_DSN`, `DATA_DIR` | | Required by the `local` target. |

## Not done here

Noise (not chosen), spike disclosure (M3), the reviewer denominator and the share of reviewers (its definition is an open question in design/03), adding a bill to `markup_queue` when its requests reach a threshold.

## gcp target

Reads `GCP_PROJECT` (and optionally `FIRESTORE_DATABASE`) and `POSTGRES_DSN_SECRET_REF` (a Secret Manager version name, `projects/<project>/secrets/<name>/versions/<n|latest>`); the DSN value is read at start and never logged. It refuses `POSTGRES_DSN`, an emulator host, a missing project, and a reference that is not a version name before any call. Audit snapshots go to Postgres, public snapshots to Firestore. It holds no key. There is no emulator target (the DSN comes from Secret Manager); tests build it on the Firestore emulator and a test Postgres.
