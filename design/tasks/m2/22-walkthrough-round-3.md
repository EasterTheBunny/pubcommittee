# M2-22 — Operator Walkthrough, Round 3

**Phase:** local. Follow-up to [M2-19](19-walkthrough-fixes.md) and [M2-20](20-bill-view-round-2.md), from the operator's walkthrough round 3 notes (2026-11-28, `testing/m2/operator-walkthrough.md` § Free-Form Notes, Round 3).

## Goal

Fix what the round 3 retest found: writes give feedback where the person acts, ownership rules hold on every page, comment ranges are exact, and the bill text reads well on a phone.

## Read first

- The Round 3 notes (quoted in the launch prompt; the operator's words win where this file is unclear)
- [03 § Line comments, § Suggested edits](../../03-review-features-and-support.md) (round 3 decisions)
- [M2-19](19-walkthrough-fixes.md) and [M2-20](20-bill-view-round-2.md) task files, "Decisions recorded"; `app/AGENTS.md`, `internal/writeapi/AGENTS.md`

## Decisions (operator, 2026-11-28, round 3)

1. **New comment thread stays on the page.** With scripts, a new thread appears in line under its last line at once, with no redirect. Without scripts, the form still redirects to the new thread page.
2. **Withdrawn comment with no replies:** its thread is hidden from the bill view and the section header counts. Its direct link (`/threads/<id>`) shows it as withdrawn. A withdrawn comment with replies keeps its placeholder.
3. **Exact comment ranges.** A comment keeps exactly the selected range, even part of a block (lines 13–17 of the block 13–25 stay 13–17). The bug is in `write-api`: `resolveAnchor` widens every anchor over nested lines; only suggested edits widen (design 03). Shift-click selection in the app also stays exact.
4. **Share at the top** on the single line view (direct line or range link) and on `/suggestions/<id>`: the share control sits above the bill-text block, floated right of the section and line details.
5. **Pre-filled replacement.** The suggested-edit form (dialog and no-script form page) starts with the official text of the target lines (after nested-line widening) in "Replacement words".
6. **Support state on a suggested edit.** After supporting, only "Support" shows selected; "Withdraw my support" is never shown selected.
7. **Author withdraw of a suggested edit** is allowed only while every support and every comment on it is the author's own. Otherwise `write-api` refuses (409 with a clear message) and the page hides the withdraw control. Supports are private signals: the check reads them inside `write-api` and reveals no count or identity.
8. **Return after sign-in** to the page the sign-in started from (for example the same `/suggestions/<id>`), with and without scripts. The return address passes the existing `next` origin check.
9. **No flag for the owner** of a suggested edit or a comment, on every page that shows one (bill view in-line threads, section suggestions page, `/suggestions/<id>`, `/threads/<id>`). M2-19 meant to do this; find why it still shows.
10. **Phone indentation.** Tighten nesting indentation at phone width, and take back the space between the container edge and the first line number, in every view that shows bill lines.
11. **Version drop-down** shows the version name and code only. The version's date moves to the facts line with the status and "Review open".
12. **No page-top notice for writes.** Remove the information notice at the top of the page; every result shows at the control or input the person used (M2-19 decision 8).
13. **Collapsible sections list.** The "Sections" list is a collapsible container with a caret next to "Sections" (CSS states, `<details>`; M2-20 decision 9).

## Out

- Collapsing comment chains (M2-21). Cloud phase.

## Requirements

- **Local run:** works on `scripts/local.sh up`; `scripts/local.sh test` and the M2-19 and M2-20 gates still pass, updated where the pages changed.
- Pages stay complete without scripts; reshaping uses CSS states.
- Any API change goes through `api/openapi.yaml` with regenerated types. Strict lint on all four build tags.

## Acceptance criteria

- One test per decision above, in Go where the rule is in `write-api` (3, 7, 8) and in Playwright where it is on a page, with scripts on and off and at phone width for 10.
- A comment on lines 13–17 of `us-119-hr-4313` is stored as 13–17.
- An author cannot withdraw a suggested edit that another account supports or commented on; can withdraw one with only their own support and comments.
- The owner sees no flag control on their own suggested edit or comment, on every page listed in decision 9.

## Decisions recorded (M2-22 local run)

- Local-phase criteria pass (merged c8c34ac).
- Why M2-19's owner flag and feedback failed on the real stack: identity-dependent controls were drawn visible and hidden only after `GET /v1/me` and `POST /v1/me/owned` returned, so the owner saw a flash; M2-19's test waited for the control to go and missed it. Fix: `data-pending` with an inline rule in `app.html` keeps them hidden until scripts know. The page-top notice was still drawn beside the control status; it is removed, and target ops carry the item id in the return marker so the no-script path shows the result at the control too.
- `POST /v1/me/owned` also answers `withdrawable`; `DELETE /v1/suggestions/{id}` answers 409 while another person's support or comment exists, with no count or identity; `GET /account?next=<web address>` returns there after sign-in (a foreign `next` is dropped); `POST /v1/threads` keeps the exact range.
- Phone indentation: 10px a level, first line number within 16px of the container edge (desktop 20px and 24px).
- Sections list: open when the version has 10 sections or fewer, closed otherwise (agent's choice; operator to confirm).

## Open questions

- ~~Sections list default~~ Decided (operator, 2026-11-28): keep open for 10 sections or fewer, closed otherwise.
- ~~Review page caching~~ Decided (operator, 2026-11-28): review pages cache 20 s, set by a server-side setting of the app; built in [M2-23](23-oppose-reasons-and-riders.md).
- ~~Flag on one's own item~~ Decided (operator, 2026-11-28): `write-api` refuses it; built in [M2-23](23-oppose-reasons-and-riders.md).
