# M2-24 — Operator Walkthrough, Round 4

**Phase:** local. Follow-up to [M2-19](19-walkthrough-fixes.md) to [M2-23](23-oppose-reasons-and-riders.md), from the operator's retest of steps 11–20 and the round 4 notes (2026-11-29, `testing/m2/operator-walkthrough.md`).

## Goal

Steward and moderator work is visible to the people it affects, moderators can see and undo their own actions within set windows, suggested edits target exactly the lines chosen and can be revised freely with notice, and the bill page shows the published counts as the demo does.

## Read first

- The retest results and Round 4 notes (quoted in the launch prompt; the operator's words win where this file is unclear)
- [03 § Suggested edits](../../03-review-features-and-support.md#suggested-edits) (round 4 decisions), [09 § Moderation](../../09-integrity-moderation-and-privacy.md#moderation) (undo row), [05](../../05-roles-and-stewardship.md)
- Demo reference (read only): `demo/src/lib/components/SignalCard.svelte` (counts and two-colour bar), `BillView.svelte` (rider chip on a section header), `ShareDialog.svelte` (share popup)
- [M2-09](09-notifications.md), [M2-10](10-moderation-and-steward-actions.md), [M2-19](19-walkthrough-fixes.md) to [M2-23](23-oppose-reasons-and-riders.md) task files, "Decisions recorded"

## Decisions (operator, 2026-11-29)

1. **Exact lines for suggested edits.** A suggested edit targets exactly the selected lines; `write-api` no longer widens it over nested lines, and the line limit counts exactly the selected lines. Block links stay. Exact line and range links work everywhere a block link does, so a person can link precisely what they mean.
2. **Free revision with notice.** The author may revise a suggested edit at any time; the additive-only rule after support is removed (`review.Additive` is no longer a gate). A revision after the first support marks the suggestion *edited* (shown on its page, the section suggestions page, and its card) with a link to the revision history. Supporters keep their support. Supporters and everyone who commented on the suggestion get a content-free notification of each revision. The round 3 withdraw rule stays.
3. **Steward work is visible.**
   - `/suggestions/<id>` shows the steward status (*not reviewed*, *well formed*, *wording fix pending*).
   - The author sees the pending wording fix (its title, replacement, and reason, side by side with their current text) and the accept or reject control. Nobody else sees the fix's wording before the author accepts. "Decide on an offered wording fix" shows only to the author and only while a fix is pending.
   - The author's inbox gets a notification for each steward action on their suggestion (well formed, wording fix offered, re-anchored, flagged changed).
4. **Moderator queue.** Each flag links to the flagged item. Removing an item from anywhere (its own page or the queue) resolves every open flag on it as upheld. Dismiss works from the queue (find why the walkthrough saw a "later milestone" notice instead, and fix it).
5. **Undo, from the moderator's own action history.** A moderator sees a list of their own actions (removals, suspensions, dismissals) and can undo one with a required reason, logged in the public log like the action:
   - restore a removed comment within 24 hours of the removal;
   - restore a removed suggested edit within 7 days;
   - lift a suspension within 6 months.

   After the window the undo is refused with a clear message. Only the moderator who acted can undo from this list. Restoring an item does not reopen its flags.
6. **Clear refusals.** The form page shows the handler's own message for a 409, as it does for 400 and 403, not the generic "That conflicts with the current state of the item". Reproduce the walkthrough case (a moderator suspending the steward who wrote a flagged comment) and fix whatever refused it. A steward account can be suspended like any other; only one's own account and an already-suspended one are refused, each with its own message.
7. **Share as a popup, without scripts.** The share control opens a dialog like the demo's, using the HTML `popover` attribute and a `popovertarget` button (no script needed), on every page with a share control. On `/threads/<id>` the share control moves to the top right, as on the line and suggestion pages (M2-22).
8. **Signed out, with scripts:** thread controls (Flag, Withdraw, the moderator controls, Reply) are hidden when nobody is signed in. Without scripts, see decision 10.
10. **Owner and moderator controls are script-only on app pages** (operator, 2026-11-29). "Withdraw" and every moderator control start hidden (`data-pending`) and appear only once scripts confirm the author or the moderator role; without scripts they never render on app pages. Flag and Reply are unchanged. The no-script path is `write-api`'s own pages, which know the session:
    - **My items** (from `/account`): the person's own comments and suggested edits, each linking to its page, with a Withdraw form; found by the author key the items hold, nothing new stored; `no-store`.
    - **`/account/moderation`:** the queue with item links, the moderator's own action history with Undo, and a target field that takes `comment/<id>`, `thread/<id>`, or `suggestion/<id>` to remove an item or suspend its author, with the rule select and a reason.
    - Review pages stay the same for everyone (shared cache unchanged); no session or hint cookie reaches the web tier.
    - **Every withdraw control** follows the same rule (operator, 2026-11-29): "Withdraw my request" (markup request), "Withdraw my signal", and "Withdraw my support" appear only with scripts, once `/v1/me/signals` shows something to withdraw; without scripts they are on `write-api`'s `/account/signals` page.
9. **Published counts on the bill page, as in the demo.** The header signal card shows support and oppose counts, each as a share of reviewers, and a two-colour bar sized by those shares, from the latest published batch (`/v1/snapshots/bills/{bill}`), labelled with the batch time. A count below N reads "fewer than N" and draws no bar segment for either side. Each section header shows the demo's rider chip ("Tagged as an unrelated rider by X% of opposers") when its published rider count is not suppressed. Nothing on the page changes on one's own click before a batch.

## Out

- A server-side signed-in render (not needed: decision 10). Collapsing comment chains (M2-21). Cloud phase.

## Requirements

- **Local run:** works on `scripts/local.sh up`; `scripts/local.sh test` and the M2-19, M2-22, M2-23 gates still pass, updated where the rules changed (revision, exact lines, the walkthrough specs).
- Pages stay complete without scripts; reshaping with CSS states or `popover`.
- API changes through `api/openapi.yaml` with regenerated types; strict lint on all four build tags. Any new notification kind stays content-free.
- The pending wording fix is served only to the author, `Cache-Control: no-store`.

## Acceptance criteria

- A suggested edit on line 14 of `us-119-hr-4313` alone, and on 14–16, 15–17, 15–16, is accepted and stored as selected; more than the limit is refused; block links and exact line links both resolve.
- A non-additive revision after support is accepted, marks the suggestion edited, keeps support, and notifies the supporters and commenters.
- After a steward offers a wording fix, the author sees it on `/suggestions/<id>` and in the inbox and can accept or reject it; another account sees only "wording fix pending"; the decide control shows to no one else and to the author only while pending.
- Each steward action notifies the author.
- The queue links each flag to its item; a removal from the item's page resolves its open flags; dismiss works.
- A moderator undoes their own removal and suspension inside the windows and is refused after them (tests with a fixed clock); every undo is logged with its reason.
- Suspending a steward who wrote a flagged comment works; refusals show their own message on the form page.
- Without scripts no Withdraw or moderator control renders on app pages; a signed-in author withdraws from My items; a moderator removes an unflagged item through the target field.
- Share opens as a popup with scripts off; thread share is top right; signed-out visitors with scripts see no thread controls.
- The header card shows counts, shares, and the bar from the latest batch, and "fewer than N" with no bar below N; a section's rider chip shows when its count is published.

## Decisions recorded (M2-24 local run)

- Local-phase criteria pass (merged efc0684). Rechecked by the orchestrator, including the fixture-data browser specs (40 pass, with read-api's rate limit lifted as `scripts/local.sh` does).
- Dismiss "later milestone": a form with only optional fields sent no body, so write-api answered 415; it now sends `{}`.
- The steward suspension refusal could not be reproduced as a rule against stewards; the likely cause was an account already suspended. Every refusal now shows its own message, and undo lifts a suspension.
- Agent judgment calls: a removed thread uses the 24 h comment window; *edited* is set when a revision follows support or any comment on the suggestion's thread; without scripts, Revise and the wording-fix decision live on `/account/items`; steward actions are script-only on app pages (decision 10 named moderators only).
- Moderator history starts at this change; actions taken before it cannot be undone from the list.
- `scripts/local.sh test` (M2-18 write, M2-19 and M2-23 gates, all edited for the new rules) not yet run on a full stack.
