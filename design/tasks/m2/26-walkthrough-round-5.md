# M2-26 — Operator Walkthrough, Round 5

**Phase:** local. Follow-up to [M2-24](24-walkthrough-round-4.md) and [M2-25](25-steward-history-and-notes.md), from the round 5 notes (operator, 2026-11-29, `testing/m2/operator-walkthrough.md`).

## Goal

Steward work on one suggested edit is clear when several stewards act, the author's decision on a wording fix is part of the public steward history, and no moderator action happens on one click.

## Read first

- The Round 5 notes (quoted in the launch prompt)
- [05 § Steward activities](../../05-roles-and-stewardship.md#steward-activities), [03 § Suggested edits](../../03-review-features-and-support.md#suggested-edits), [09 § Moderation](../../09-integrity-moderation-and-privacy.md#moderation)
- [M2-24](24-walkthrough-round-4.md) and [M2-25](25-steward-history-and-notes.md) task files, "Decisions recorded"

## Decisions (2026-11-29)

1. **Several stewards on one suggested edit.** Any steward may act on a suggested edit; each action is its own entry in the steward history, with its own note. One rule stays: while a wording fix waits for the author's decision, no other steward action is taken on that edit (the fix would change the words the other action is about). The refusal says so plainly, in the in-page dialog and on the form page: "A steward's wording fix is waiting for the author's decision. Steward actions on this suggested edit resume once the author accepts or rejects it." The steward panel shows the same sentence instead of the actions while a fix is pending. Every steward refusal shows its own reason (no generic 409 text).
2. **The author's decision is in the steward history.** Accepting or rejecting a wording fix adds an entry ("the author accepted the wording fix" / "the author rejected the wording fix"), dated, attributed to "the author" (no account, no pseudonym needed). The offered wording of a rejected fix stays private (M2-24); an accepted fix is the new revision. A later wording fix offered after a rejection is its own entry. Find and fix why the walkthrough saw no history change after a rejection and a new offer.
3. **Confirm every moderator action.** Remove (comment, thread, suggested edit, steward note), suspend, dismiss a flag, and undo each open a confirmation popup naming the action, the item, and the rule, with "Confirm" and "Cancel", and that it is logged publicly. Built with the HTML `popover` attribute and `popovertarget`, so it works without scripts, both in the app's dialogs and on `write-api`'s form pages and `/account/moderation`. Nothing is sent until "Confirm".

## Requirements

- **Local run:** `scripts/local.sh test` and the M2-19, M2-23 gates still pass; update their specs where a confirmation step now sits before a moderator write.
- Pages complete without scripts; strict lint on all four build tags; contract changes through `api/openapi.yaml` with regenerated types.

## Acceptance criteria

- With a wording fix pending, a second steward sees the plain sentence instead of the actions, and a direct API call is refused with the same reason; after the author decides, the second steward's action succeeds and both appear in the history.
- Two stewards each mark the same edit well formed with their own notes; both entries show.
- Accepting and rejecting a wording fix each add a dated "the author …" entry to the history, with and without scripts; a fix offered after a rejection adds its own entry.
- Every moderator action, in the app and on the form pages, with and without scripts, needs "Confirm" in a popup; "Cancel" sends nothing.

## Decisions recorded (M2-26 local run)

- Local-phase criteria pass (merged fb85a47). Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres, all M2 acceptance, app checks, stub specs (same 18 need fixture data), fixture-data specs 40 pass.
- Root cause of both walkthrough reports: a steward log entry id hashed action, target, day, text, and note but not the actor, so a second steward (or the same steward again) doing the same action the same day replayed the first entry: a generic 409, or no new history entry. The id now includes the actor role id and the number of earlier steward actions, so a retried request after a full success makes a new entry rather than a replay.
- The pending-fix check covers every steward action (`writeapi.StewardFixPendingMessage`); both clients show steward and moderator refusals verbatim.
- The author's accept or reject is a public log entry of kind `steward` with no role id; `StewardHistoryEntry.actor_role` is optional and `by_author` marks these.
- Confirmation popups: on the no-script by-reference forms the popup cannot name an item or rule typed after load, so it says "the item you chose"; pre-filled links and scripts name them. A popup over a refused form stays open until Escape or a click outside.
- Bug fixed: every remove control shared one popup id, so the wrong popup opened; ids are now per control.
- `scripts/local.sh test` not run on a full stack for this change (the operator's stack holds the ports).
