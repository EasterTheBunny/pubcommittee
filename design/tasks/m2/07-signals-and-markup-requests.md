# M2-07 — Support, Bill-level Signals, and Markup Requests

**Phase:** local, then cloud phase in `dev`.

## Goal

Testers support suggested edits, give a bill-level support-or-oppose signal, and request markup of eligible catalog bills; each signal is private, one per person per item, withdrawable, and countable only in batches.

## Read first

- [03 § Bill-level signal](../../03-review-features-and-support.md#bill-level-signal), [§ Support rules](../../03-review-features-and-support.md#support-rules)
- [01 § Markup requests](../../01-bill-ingestion-and-display.md#markup-requests) and [architecture § Markup requests](../../../architecture/README.md#markup-requests)
- [architecture § SQL](../../../architecture/README.md#sql-private-small) (`signals`, `my_signals`, `request_reasons`)
- [11 § Inferring private signals](../../11-ai-security.md#inferring-private-signals)

## Scope

**In**
- Support on a suggested edit; support or oppose on a bill; markup request on a catalog bill whose markup status is *eligible*, with an optional private reason.
- Withdraw any of them while the bill is in review; signals frozen when the bill closes.
- A person's own list from `my_signals` (decrypted on request) to view and withdraw.
- Rider tags ([03 § Rider tags](../../03-review-features-and-support.md#rider-tags)): a reviewer tags a section as unrelated to the bill's purpose; one tag per person per section, withdrawable, counted in batches like other signals (in M2, decided in [M2-00](00-decisions-and-prerequisites.md)).

**Out**
- Publishing counts ([M2-08](08-batcher-and-published-counts.md)). Steward review of requests and decisions (M3).

## Requirements

- **Local run:** adds what it builds to `compose.yaml` and `scripts/local.sh` under resource limits, so `scripts/local.sh up` shows it ([environments § Local run](environments.md#local-run)).
- `signal_key = HMAC(k_signal, account_id ‖ item_id)`; no account id in `signals` or `request_reasons`.
- Suggested edits have no opposition, majority, or pass/fail (03 rule 5).
- No change to any public count at signal time; nothing in a write's response reveals a current total.
- Markup request reasons are never published; shown to stewards without names (M3).
- An empty reason is allowed: a markup request without a reason is valid (operator, 2026-11-27). `RequestReasons.Put` accepts an empty reason, as M2-01's port and M2-02's adapter already do; whether to store a row for an empty reason is this task's choice.

## Acceptance criteria

- A second support by the same tester on one item is refused; a withdrawal removes it from the next batch.
- A markup request on a bill that is not *eligible* is refused.
- A copy of the SQL tables without the keys cannot link any signal to an account (test).
- A tester sees and withdraws their own signals; no other tester can.

## Notes from M2-04 (API contract)

- Signal routes are `/v1/signals/{kind}/{id}` (`support`, `bill_signal`, `rider_tag`); confirm the `rider_tag` id format `<bill>:<section>`.
- Idempotency is in architecture § Resources: same value 200, different value on a bill replaces, `DELETE` 204 always. Changing support to oppose directly is allowed (operator, 2026-11-27; design 03 rule 3).

## Superseded

- Rider tags as a standalone signal route are replaced by [M2-23](23-oppose-reasons-and-riders.md): rider picks and reason tags ride on an Oppose.

## Decisions recorded (M2-07 local run)

- "A second support by the same tester is refused" is met as an idempotent `200`: the ledger holds one signal and its aggregate stays 1, as the M2-04 contract requires.
- `rider_tag` ids are `<bill id>:<section id>`; the section must exist in the bill's latest stored version.
- Repeated markup `PUT`: an omitted body keeps the earlier reason; a body with `reason` (even `""`) sets or clears it. Reasons are capped at 1000 characters. Withdrawal deletes the reason.
- Signals freeze with `409` when the bill closes. A removed or withdrawn suggestion answers `PUT` support with `404`; withdrawing one's own support on it still works.
- `GET /v1/me/signals` returns one page with no cursor.
- The ledger privacy test runs on `memwrite`; the same property on Postgres is M2-02's `SignalPrivacy` conformance suite.

## Open questions

- Rider threshold before the brief calls out a section ([03 § Open questions](../../03-review-features-and-support.md#open-questions)); M2 shows the count only.
