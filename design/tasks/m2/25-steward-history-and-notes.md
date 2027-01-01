# M2-25 — Steward History and Steward Notes on Suggested Edits

**Phase:** local. Follow-up to [M2-10](10-moderation-and-steward-actions.md) and [M2-24](24-walkthrough-round-4.md) (operator, 2026-11-29, walkthrough retest).

## Goal

Readers can see what stewards did on a suggested edit and why. Today only the status line ("well formed", "wording fix pending") and a detail-free public log entry exist; the author's inbox gets a notification but no page shows more.

## Read first

- [05 § Steward activities](../../05-roles-and-stewardship.md#steward-activities) (steward note, 2026-11-29), [03 § Suggested edits](../../03-review-features-and-support.md#suggested-edits) (steward history)
- [09 § Moderation](../../09-integrity-moderation-and-privacy.md#moderation) (public log), [11](../../11-ai-security.md) (user text labelled, never instructions)
- [M2-10](10-moderation-and-steward-actions.md) and [M2-24](24-walkthrough-round-4.md) task files, "Decisions recorded"

## Decisions (operator, 2026-11-29)

1. **Steward history on every suggested edit.** Under the steward status, `/suggestions/<id>` lists the suggestion's public log entries for steward actions, oldest first: action, date, the steward's public role id, and the steward note when given. Shown to everyone, with and without scripts (server-rendered from `read-api`). The section suggestions page shows only the status and the latest action.
2. **Optional public steward note** on each steward action (mark well formed, offer wording fix, re-anchor, flag changed): plain text, short (for example 1 to 500 characters), stored with the public log entry and shown in the history and on `/log`. Empty is allowed.
3. **Wording fix stays private.** The note on a wording fix is public; the offered title, replacement, and reason stay private to the author until accepted (M2-24).
4. **The note is steward speech under the charter.** It is user content for the content-class rules (`data-content-class`, injection labelling as other user text), can be flagged, and a moderator can remove it (the log entry stays with a "note removed" placeholder; the action itself stands).

## Scope

**In**
- `api/openapi.yaml` and regenerated code: `note` on the steward action input; the note on public log entries; a `read-api` route or field that gives a suggestion's steward history (for example `GET /v1/suggestions/{id}/steward-history`, or entries embedded in `Suggestion`), cached like other review data.
- `write-api`: validate and store the note with the log entry; refuse an over-long note with a clear message; the form page and the in-page dialog gain a note field.
- The author's steward notification links to the suggestion page, where the history shows.
- Flag and removal of a note (decision 4) through the existing flag and removal routes (a target such as `steward-note/<log entry id>`), with the M2-24 rules (no flag on one's own, removal upholds open flags, undo window as for a comment).
- App: the history block on `/suggestions/<id>`; latest action on the section suggestions page; `/log` shows the note.

**Out**
- Two-party sign-off actions (combine duplicates, rider context notes) and steward queues (M3).

## Requirements

- **Local run:** works on `scripts/local.sh up`; `scripts/local.sh test` and the M2-19, M2-23 gates still pass.
- Pages stay complete without scripts. Strict lint on all four build tags. No account id in any log entry or note (role id only, as now).

## Acceptance criteria

- A steward marks a suggestion well formed with a note; any visitor, with and without scripts, sees the action, date, role id, and note on `/suggestions/<id>` and on `/log`.
- A steward offers a wording fix with a note; others see the note and "wording fix pending" but not the offered wording; the author sees both.
- An action with no note shows without one; an over-long note is refused with a clear message.
- A note can be flagged by another account and removed by a moderator; the history then shows "note removed" and the action stays.
- The section suggestions page shows the latest steward action.

## Decisions recorded (M2-25 local run)

- Local-phase criteria pass (merged ea87071). Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres, all M2 acceptance, app checks, stub specs (same 18 need fixture data), fixture-data specs 40 pass.
- The history is `Suggestion.steward_actions` (`StewardHistoryEntry`: id, at, action, actor_role, note, note_removed) on `GET /v1/suggestions/{id}` and the section list; no separate route. `/v1/moderation-log` entries carry `note` and `note_removed`.
- A note is flagged and removed through the target `steward-note/<log entry id>`. Removal sets `note_removed` on the log entry; the entry and the action stand; undo inside the 24 h comment window clears it.
- Bug fixed: the inbox linked to `/v1/suggestions/<id>` on the web host; it now links to `/suggestions/<id>`.
- The Firestore adapter's `GetLogEntry` and `SetNoteRemoved` are compiled and linted but untested against the emulator.
