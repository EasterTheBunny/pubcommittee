# M2-23 — Oppose Reasons and Rider Tags on the Oppose

**Phase:** local. Follow-up to [M2-07](07-signals-and-markup-requests.md), [M2-08](08-batcher-and-published-counts.md), [M2-11](11-brief-page.md), after [M2-22](22-walkthrough-round-3.md) (operator, 2026-11-28).

## Goal

The bill-level signal works as design 03 says: an Oppose may carry reason tags, rider tags are section picks attached to an Oppose, and the brief shows the share of opposition citing each reason and the sections most often tagged as riders. M2-07 built rider tags as a separate signal with no link to an Oppose, no reason tags, and no control on any page (walkthrough step 13 could not be done).

## Read first

- [03 § Bill-level signal, § Rider tags](../../03-review-features-and-support.md#bill-level-signal)
- [07 § Brief structure](../../07-legislator-brief-and-responses.md#brief-structure) (share of opposition by reason; rider sections, "fewer than N")
- [11 § Inferring private signals](../../11-ai-security.md#inferring-private-signals)
- [architecture § SQL](../../../architecture/README.md#sql-private-small) (`signals`, `snapshots`) and § Ports, M2 notes (Signals, `Replace`, Reviewers)
- [M2-07](07-signals-and-markup-requests.md), [M2-08](08-batcher-and-published-counts.md), [M2-08b](08b-distinct-reviewers.md), [M2-11](11-brief-page.md), [M2-19](19-walkthrough-fixes.md), [M2-22](22-walkthrough-round-3.md) task files, "Decisions recorded"

## Decisions (operator, 2026-11-28)

1. **Reason tags on an Oppose:** `too-complex`, `unrelated-riders`, `disagree-with-policy`; any number, all optional. Support carries none.
2. **Rider tags only with an active Oppose that has `unrelated-riders`.** The reviewer picks sections of the bill's latest version.
3. **Switching or withdrawing clears them.** Switching to Support, or withdrawing the bill signal, removes the person's reason tags and rider picks in the same write. Dropping `unrelated-riders` removes the rider picks.
4. **Published in batches:** counts per reason tag, and per rider section, each with a share of opposers (the published oppose count of the same batch). "Fewer than N" suppression on the count or the share whenever either side is below N, as M2-08b's shares.
5. **Brief:** share of opposition citing each reason, and rider sections most tagged first with their share of opposers; a suppressed one is listed as "fewer than N" (design 07).

## Also in this run (operator, 2026-11-28, from M2-22's open questions)

6. **Review page cache: 20 s, as server-side configuration** of the app (for example `REVIEW_PAGE_MAX_AGE` in seconds, default 20, read by the SvelteKit server, documented in `compose.yaml` and `app/AGENTS.md`). Review pages are those that show review items: the bill and version pages, section and line pages, the section suggestions page, `/suggestions/<id>`, and `/threads/<id>`. Other pages keep their current caching. The service worker's copy of a review page must not outlive the same age.
7. **`write-api` refuses a flag on one's own item** (comment, thread, or suggested edit), 4xx with a clear message that names no one, on the JSON route and the no-script form page. The check uses the author key the item already holds.

## Scope

**In**
- `write-api` and `api/openapi.yaml`: the bill signal write takes the reason tags and rider sections with an Oppose (or a separate route, as long as the Oppose and its tags change in one write and atomically). Refuse rider picks without `unrelated-riders`, sections not in the latest version, and tags on a Support. Every new or changed route has a `formtable.go` row and an `app/src/lib/write.ts` entry. `GET /v1/me/signals` returns the person's reasons and picks.
- Privacy: signal keys stay `HMAC(k_signal, account ‖ item)`; nothing stored links a tag to the person's Oppose or to another of their tags. The link is enforced only at write time in `write-api`, which knows the account and can compute the person's keys for each reason and section of the bill to clear them.
- `job-batcher`: snapshot items per reason (for example `<bill>:reason:<tag>`) and per rider section, with `share_bp` against the oppose count; `read-api` and the contract carry them.
- App: choosing Oppose opens the reason choice (checkboxes) and, with `unrelated-riders`, the section picks from the latest version; works without scripts through the `write-api` form page; selected state and feedback at the control (M2-19, M2-22); reshaping with CSS states (M2-20).
- Brief page: the reason shares and the rider sections with shares.
- Reviewer record (M2-08b): tagging stays a review action on the bill.

**Out**
- The optional private comment on a bill signal and anonymous excerpts (design 03, [11](../../11-ai-security.md)); the rider threshold and steward context notes (open questions in design 03).

## Requirements

- **Local run:** works on `scripts/local.sh up` with `job-batcher`; `scripts/local.sh test` and the M2-19, M2-20, M2-22 gates still pass.
- Rider tags written by M2-07's standalone route before this task are local test data only: existing local data may be reset; no migration of orphan tags is needed, but the batcher must not fail on them.
- Strict lint on all four build tags.

## Acceptance criteria

- An Oppose with `too-complex` and `unrelated-riders` plus two sections stores all of it in one write; `GET /v1/me/signals` shows it; switching to Support clears the reasons and picks, and so does withdrawing.
- A rider pick without `unrelated-riders`, on a Support, or on a section not in the latest version is refused with a clear message.
- A copy of the SQL tables without keys cannot link a reason tag or rider pick to the person's Oppose or to an account.
- After a batch: snapshot rows for each reason and rider section match the published counts and shares; any count or share with either side below N reads "fewer than N".
- The bill page's Oppose offers the reasons and section picks with and without scripts, at desktop and phone widths; the brief shows reason shares and rider sections.
- Walkthrough step 13 can be done on the local stack.

## Decisions recorded (M2-23 local run)

- Local-phase criteria and items 6 and 7 pass (merged 4efbd23).
- An Oppose write carries `reasons` and `rider_sections` as the person's whole set; an Oppose without them clears earlier ones. `rider_tag` is no longer a signal route; it stays an item kind for snapshots and the own list.
- A reason is item kind `oppose_reason`, id `<bill>:<reason>`; a rider pick is `rider_tag`, id `<bill>:<section>`. One atomic `Signals.Apply(Change)` writes the Oppose, the new tags, and the withdrawals.
- The oppose count is suppressed together with support (the pair rule, M2-08), so a bill with fewer than N supporters shows no reason or rider shares, even with many opposers.
- Brief: `oppose_reasons` (three rows, fixed order) beside `rider_sections`.
- A rider section left checked under an unchecked *unrelated riders* is dropped by the form and dialog; the API refuses it.
- Without scripts, Oppose opens the write-api form page (reasons optional); a signed-out person returns to that form after sign-in.
- Item 6: `REVIEW_PAGE_MAX_AGE` (default 20) on the review pages; other pages stay 60 s. Item 7: `POST /v1/flags` answers 403 "you cannot flag your own comment, thread, or suggested edit".
- `scripts/local.sh test` runs `test/acceptance/M2-23/gate.sh` after the M2-19 checks (added after merge, operator 2026-11-29), without the batch checks, which would publish N=1 and N=2 snapshots into the stack's data; the M2-18 batch and read phases and the end-to-end run were not run in this task.
