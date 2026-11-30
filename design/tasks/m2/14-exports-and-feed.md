# M2-14 — Review Items in Exports and the Feed

**Phase:** local, then cloud phase in `dev`.

## Goal

Bulk exports carry review items keyed by item with per-bill pseudonyms, and the change feed carries review-item and removal events, so machines read the same public record people see.

## Read first

- [10 § Bulk exports](../../10-machine-access.md#bulk-exports), [§ Change feed](../../10-machine-access.md#change-feed), [§ Privacy under bulk access](../../10-machine-access.md#privacy-under-bulk-access)
- M1-11's `job-exports` and feed

## Scope

**In**
- Per-bill export of review items: item id, anchor, version, kind, text (`user`), per-bill pseudonym, day, state, published counts from the latest batch.
- Feed events: item created, revised, stale, re-anchored, removed; removed items leave a tombstone without the text.
- The user-content licence, CC BY 4.0 attributed to the per-bill pseudonym, in every export header (decided in [M2-00](00-decisions-and-prerequisites.md)).

**Out**
- Audit export (M4).

## Requirements

- **Local run:** adds what it builds to `compose.yaml` and `scripts/local.sh` under resource limits, so `scripts/local.sh up` shows it ([environments § Local run](environments.md#local-run)).
- Per-bill pseudonyms in exports: one person's items cannot be joined across bills from exports alone.
- Counts follow the batch and "fewer than N" rules.
- No export or feed entry carries an account id, display name history, or time finer than a day.

## Acceptance criteria

- Exports include every non-removed review item of a test bill, with pseudonyms that differ between two bills for the same tester.
- A removal produces a feed event and drops the item's text from the next export.

## Notes from M2-08

- Any count in an export comes from the published snapshots, never from `Signals.Aggregate`, and applies `suppressed` and `fewer_than` exactly as `read-api` does.

## Notes from M2-09

- `job-notify` already appends `revision`, `stale`, and `removed` feed entries with stable ids (`revision:<id>:r<n>`, `stale:<id>:r<rev>`, `removed:<id>`), but only for suggestions that have a signal. Reuse those kinds and ids, or take the emission over, and cover every review item, including new comments, so authors and thread participants are notified (M2-09 gaps).

## Decisions recorded (M2-14 local run)

- Local-phase criteria pass (merged 6e0451b). The M2-09 gaps are closed: `job-exports` emits feed events for every review item, supported or not, reusing `job-notify`'s kinds and ids; a reply notifies everyone who wrote in the thread except the replier, and a removal notifies only the removed item's author.
- `re-anchored` has no stored marker: it is derived from the steward's public log entry (`reanchored:<log id>`), so it depends on the reason text `internal/writeapi/steward.go` writes.
- Cloud phase: `internal/cloudports` sets no `Reviews` or `Snapshots`, so a `dev` run exports no review items until the cloud stores are wired.

## Open questions

- None.
