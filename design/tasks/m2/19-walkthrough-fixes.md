# M2-19 — Operator Walkthrough Fixes

**Phase:** local. Follow-up to [M2-15](15-web-ui-interactive.md) and [M2-17](17-testers-and-charter.md), from the operator's local walkthrough (2026-11-28, `testing/m2/operator-walkthrough.md`).

## Goal

Every feature in the walkthrough can be used by the seeded accounts on `scripts/local.sh up`: each role can sign in, every write has a visible control and visible feedback, people see only the controls they may use, and suggested edits follow the decisions below.

## Read first

- [03 § Line comments, § Suggested edits](../../03-review-features-and-support.md#suggested-edits) (decisions of 2026-11-28)
- [architecture § Web tier](../../../architecture/README.md) ("Signed-in features"), § Ports, M2 notes
- [M2-06](06-review-items.md), [M2-07](07-signals-and-markup-requests.md), [M2-10](10-moderation-and-steward-actions.md), [M2-15](15-web-ui-interactive.md) task files, "Decisions recorded"
- `charter/CHARTER.md` § Moderation rules (the rule ids)

## Decisions (operator, 2026-11-28)

Decisions 1 (suggested edits in line) and 3 (comments out of the bill text) are replaced by [M2-20](20-bill-view-round-2.md) (round 2).

1. **Suggested edits are in line.** The bill view links each suggested edit at the lines it targets. The section-level "Suggest an edit" button goes; a suggestion starts only from a line selection.
2. **Three-line limit.** Without the steward role, a suggested edit targets at most 3 lines, counted after nested lines are added (design 03). `write-api` enforces it on create and on any anchor change; the UI stops a longer selection before the form. Stewards have no limit; the steward forms (and a steward's own suggestion form) warn that more than 3 lines reads poorly on a phone. The limit is provisional: one `write-api` setting (default 3), which the app reads from the API rather than hard-coding; [M2-17](17-testers-and-charter.md) sets the final value from tester sessions on real phones.
3. **Comment threads stay out of the bill text.** Line comments keep their current place (beside the text and on `/threads/<id>`), not drawn at the lines.
4. **A suggested edit has its own comment thread**, open to every invited reviewer. Its comments show on `/suggestions/<id>` and `/threads/<id>`, never in the bill view. Commenting on a suggestion is a review action on its bill (M2-08b reviewer record).
5. **The reason on a suggested edit stays required.**
6. **Ownership call.** A new `write-api` call tells the signed-in person which of a given set of items on the page are theirs (for example `POST /v1/me/owned` with item refs, answering the subset). It answers only for the session's account, `Cache-Control: no-store`, stores nothing, and never reveals another person's items. Add it to `api/openapi.yaml` and regenerate.
7. **Show only the controls a person may use** (with scripts, after `GET /v1/me`):
   - signed out: write controls lead to sign-in, as now;
   - author only: withdraw, revise, accept or reject a wording fix;
   - not the author: flag, support (if the API refuses support on one's own suggestion);
   - steward role: steward actions; moderator role: remove, suspend, dismiss flag;
   - permission-scoped controls (signals, markup requests, comment, suggest) for any invited, active account.

   Server-rendered pages stay the signed-out view (architecture § Web tier). Without scripts the links stay, and the `write-api` form page refuses what the person may not do, with a clear message.
8. **Visible feedback on every control.** Every button has a pressed and busy state in CSS (`:active`, `aria-busy`), and the result shows at the control (an `aria-live` status next to it), not only at the top of the page. Toggles a person owns show the selected state with `aria-pressed` and CSS: bill support or oppose, support on a suggested edit, a markup request. With scripts, the state comes from `/v1/me/signals` (or the ownership call); without scripts, from the `written` marker on the return address. No script-driven animation.

## Fixes from the walkthrough

| Step | Problem | Fix |
| --- | --- | --- |
| 11 | Steward and Moderator are invited only on the Google option (`cmd/write-api/wiring_sources.go`); Facebook gives 403 "this account is not an invited tester" | Invite every seeded role account on both stand-in options |
| 14 | No control withdraws a markup request; the catalog card never shows one's request | Withdraw control and the request's selected state on the catalog card and the bill page |
| 19, 20, 21 | Rule id is free text; valid ids are not listed | A select of the charter's rule ids on flag, remove, and suspend (forms and in-page dialogs); the API check is unchanged, so a made-up id is still refused |
| 12 | Signal saved, but feedback only at the page top and no current state | Decision 8 |
| notes | Every control shows to everyone | Decision 7 |

## Out

- Charter text, batch interval and N, the walkthrough file itself (`testing/m2/operator-walkthrough.md` is the operator's; the orchestrator updates it after merge).
- Cloud phase.

## Requirements

- **Local run:** works on `scripts/local.sh up`; `scripts/local.sh test` still passes, extended for the new checks.
- Pages stay complete without scripts; every new write has a `formtable.go` row and an `app/src/lib/write.ts` entry.
- No stored item gains an account id; the ownership call reads the author key the item already holds.
- Strict lint on all four build tags.

## Acceptance criteria

- Steward and Moderator sign in with either stand-in option.
- A non-steward cannot create or re-anchor a suggestion over 3 lines (API 4xx with a clear message; UI blocks the selection); a steward can, and sees the phone-readability warning.
- The bill view shows suggested edits at their lines and shows no comment threads in the text; a comment on a suggestion appears on its suggestion and thread pages only.
- Browser tests per role: each sees exactly the controls in decision 7; the author sees withdraw and no flag; a tester sees no moderator or steward controls.
- Every control shows pressed or busy state on click and a result next to it; support, oppose, suggestion support, and markup request show selected after the write, with and without scripts.
- Flag, remove, and suspend offer the charter rule ids; a markup request can be withdrawn from the page.
- The ownership call answers only the caller's items, with `no-store`, and a test shows it says nothing about another account's items.

## Decisions recorded (M2-19 local run)

- Local-phase criteria pass (merged 49daaa7). Setting `SUGGESTION_MAX_LINES` (default 3, 0 = no limit; a bad value fails start), published as `suggestion_max_lines` on `GET /v1/me` signed in or out.
- New routes: `POST /v1/suggestions/{id}/comments` (thread `ts-<suggestion id>`, `Thread.suggestion_id`) and `POST /v1/me/owned`. Suggestion threads are in `review-items` exports, carrying `suggestion_id`.
- Only stewards re-anchor, and they have no limit, so the limit applies at create.
- Authors may support their own suggested edit (design 03); the control stays.
- The form return address carries `?item=<id>&written=<op>`.
- `scripts/local.sh test` now also runs `test/acceptance/M2-19/gate.sh`; not yet run on a full stack.
