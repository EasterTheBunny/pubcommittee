# M2-08b — Distinct Reviewers and Share of Reviewers

**Phase:** local, then cloud phase in `dev`. Follow-up to [M2-08](08-batcher-and-published-counts.md), after [M2-11](11-brief-page.md) and [M2-14](14-exports-and-feed.md).

## Goal

Every published count can also be read as a share of the bill's reviewers, as [03 § Count display](../../03-review-features-and-support.md#count-display) requires. A reviewer of a bill is a person who took a review action on it (operator, 2026-11-28). The count of distinct reviewers is published per batch like every other count, and nothing stored links an action, or a bill, to an account.

## Read first

- [03 § Count display](../../03-review-features-and-support.md#count-display) (the reviewer definition)
- [07 § Brief structure](../../07-legislator-brief-and-responses.md#brief-structure) (header "total reviewers"; support and opposition "raw and as share of reviewers")
- [11 § Inferring private signals](../../11-ai-security.md#inferring-private-signals) and [09 § Inference threats](../../09-integrity-moderation-and-privacy.md#inference-threats)
- [architecture § SQL](../../../architecture/README.md#sql-private-small) (`signals`, `snapshots`) and § Ports, M2 notes (M2-06 to M2-09)
- [M2-08](08-batcher-and-published-counts.md) and [M2-11](11-brief-page.md) task files, "Decisions recorded"

## Scope

**In**
- A private record of "this person took a review action on this bill" that holds no account id, keyed like signals: for example `reviewer_key = HMAC(k_reviewer, account_id ‖ bill_id)` with the day of first action, one row per person per bill, in SQL (`adapters/postgres`, `memwrite`, conformance suite).
- Recording it from every review action on the bill in `write-api`: a line comment or reply, a suggested edit or revision, a bill signal, support on a suggested edit, a rider tag. A withdrawal does not remove the record: the person still took part.
- `job-batcher` publishes a distinct-reviewer count per bill per batch (for example item `<bill>:reviewers`), with the same threshold and "fewer than N", in `snapshots` and the public count documents.
- A share field on published counts, computed only from published numbers of the same batch, and suppressed whenever the count or the reviewer total is suppressed.
- `read-api` and the contract: the share on count values and the reviewer total on the bill snapshot; the brief header's total reviewers and the shares in its bill-level signal ([M2-11](11-brief-page.md)). Exports follow M2-14's rule (published snapshots only).

**Out**
- Reading or opening a bill (not a review action, design 03).
- Share of opposition by reason (no data yet).
- Markup requests: whether one counts as a review action on a bill that is not yet in review is an open question below.

## Requirements

- **Local run:** works on `scripts/local.sh up` with `job-batcher`.
- No stored item links a reviewer key to an account, and no write response exposes the total.
- The share never reveals a suppressed count: if either side of the share is below N, the share is suppressed too.
- One person's single action inside one batch window does not move a published total in a way that identifies them (same rule as M2-08).

## Acceptance criteria

- A test account that comments, signals, and supports on one bill counts once in that bill's reviewer total; on a second bill, once there too, and nothing stored joins the two.
- A copy of the SQL tables without keys cannot link a reviewer row to an account (as M2-07's ledger test).
- Shares appear on `read-api` counts and on the brief, and are suppressed with "fewer than N" whenever either side is below N.
- Snapshot rows match every published total and share.
- **Cloud phase:** the same in `dev` after a scheduled batch.

## Decisions recorded (M2-08b local run)

- Local-phase criteria pass (merged 19aae86). Built as in architecture § Ports, M2 notes ("Reviewers"): key `reviewer`, table `reviewers` (migration 0003), item `<bill>:reviewers`, `share_bp` on counts, `Brief.reviewers` and `BillSnapshot.reviewers` in the contract, a "Total reviewers" row and shares on the brief page.
- Markup requests do not count (decided, operator 2026-11-28; `MARKUP_REQUESTS_COUNT` stays off). The denominator is all distinct reviewers up to the batch day (decided, operator 2026-11-28).
- Exports carry no share yet.

## Open questions

- ~~Does a markup request on a catalog bill count as a review action on it?~~ Decided (operator, 2026-11-28; design 03 § Count display): no.
- ~~Is the share's denominator the distinct reviewers up to the batch, or within the reporting period of the brief?~~ Decided (operator, 2026-11-28; design 07 § Brief structure): up to the batch.
