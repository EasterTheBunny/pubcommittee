# job-rekey: move stored rows to a new key version

Part of a key rotation ([M2-03](../../design/tasks/m2/03-cloud-keys.md)). The whole procedure, with the order of the steps, is in [internal/adapters/kmsgcp/AGENTS.md](../../internal/adapters/kmsgcp/AGENTS.md). Run it by hand, only after every `write-api` instance uses the new version. It has no schedule, and nothing to do while there is one key version.

`job-rekey --dry-run` counts the rows left and changes nothing. `job-rekey` moves them.

## What a run does

1. Counts the rows that are not at the current version.
2. Moves `signals`, with the request reasons under the same keys. For each account it decrypts the person's own list, computes the old and new key of each item, and moves the row. It then tries every account on the items that still have an old active signal.
3. Moves `reviewers`, trying every account on every bill that has an old row.
4. Encrypts `my_signals` and `push_subscriptions` again with the current primary key version.
5. Counts again and prints one JSON report of counts (`before`, `after`, `done`).

It can be repeated and can run while `write-api` serves. It exits non-zero while rows it should have moved are left. Logs and the report never name an account or an item, and the link between an account and its rows is never stored.

Two counts do not hold up `done`:

- `withdrawn_signals`: a withdrawn signal is not on the person's list and counts nowhere, so it needs no new key.
- `identities`: an identity moves when the person signs in. The old `k-identity` version must stay enabled until this is 0.

It makes two key calls for each account and listed item, and two for each account and bill, one at a time. That suits the invited test group; at a larger scale it needs parallel calls.

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `KMS_KEY_VERSION` | `1` | The version to move rows to; the same value as `write-api` |
| `KMS_OLDEST_KEY_VERSION` | `1` | The lowest version to look for |
| `KMS_KEY_RING`, `POSTGRES_DSN_SECRET_REF` | | Required by the `gcp` target |
| `POSTGRES_DSN`, `LOCAL_KEYS_SECRET` | | Required by the `local` target |

There is no emulator target. The local stack runs on version 1 and does not include this job.
