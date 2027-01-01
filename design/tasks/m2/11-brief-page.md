# M2-11 — Brief Page from Live Data

**Phase:** local, then cloud phase in `dev`.

## Goal

A bill's legislator brief is generated from live data and viewable as a page, so testers and the operator can judge what an office would receive. Nothing is delivered.

## Read first

- [07 § Brief structure](../../07-legislator-brief-and-responses.md#brief-structure) and [§ One suggested-edit item](../../07-legislator-brief-and-responses.md#one-suggested-edit-item)
- [03 § Count display](../../03-review-features-and-support.md#count-display), [M2-08](08-batcher-and-published-counts.md)

## Scope

**In**
- Brief data from published counts, brief-eligible suggestions with their diff and anchors, bill-level signal totals, and the tracked-set disclosure; built from the latest batch only.
- A `read-api` route for brief data and an app page that renders it without scripts.
- Counts follow the batch and "fewer than N" rules.

**Out**
- `job-briefs`, delivery, office responses, responsiveness record (M3).

## Requirements

- **Local run:** adds what it builds to `compose.yaml` and `scripts/local.sh` under resource limits, so `scripts/local.sh up` shows it ([environments § Local run](environments.md#local-run)).
- No individual signal, supporter, or author name beyond what review items already show publicly.
- No user text in any summary field of the brief; user text appears only as quoted, labelled `user` content.

## Acceptance criteria

- For a test bill with seeded signals, the brief page lists the brief-eligible suggestions and totals from the latest batch, and matches the snapshot rows.
- The page renders without scripts.

## Decisions recorded (M2-11 local run)

- Local-phase criteria pass (merged b1c61b5). The no-script page was checked with Playwright against `tests/stub-api.mjs` only; the local seed has no snapshots, so a real stack shows a brief only after `scripts/local.sh job job-batcher` runs over signals.
- Brief data comes only from the bill's latest batch (`ListBillSnapshots`). A missing bill-signal row reads as suppressed with `fewer_than` N. Rider sections: every published `rider_tag` row of the batch, most tagged first; a suppressed one is listed as "fewer than N" (operator, 2026-11-28; design 07), changed in the M2-11 follow-up run. Suggestions are published, brief-eligible, visible and open, ordered by section then support; stale ones show against their own version. `competing` lists overlapping suggestions in the same section and version with a snapshot in the batch.
- `top_concern` (kept by the operator, 2026-11-28; design 07): the root comment of the visible thread with the most comments on the same section, labelled `user`; ties go to the lowest id.
- Disclosure is platform text from catalog counts (`selection.Compute`): tracked count, policy version, sponsor-party counts, administrator-selected count.
- Not built: share of reviewers (needs a published per-bill count of distinct reviewers per batch, under the same suppression, and a brief header field); share of opposition by reason (no data or contract field). `BRIEF_MINIMUM` is 25 (operator, 2026-11-28).

## Open questions

- Support-only blind spot and delivery minimum ([03 § Open questions](../../03-review-features-and-support.md#open-questions)); the prototype uses the documented example values.
