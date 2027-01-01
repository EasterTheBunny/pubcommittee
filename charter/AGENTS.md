# AGENTS.md — charter

Purpose: the draft public charter (support rules, moderation rules, rule against automated submission).
Skills: none (Markdown only).
Owns: `charter/CHARTER.md`. Does not own: design docs, the moderation code, or the app link (`app/src/lib/links.ts`).

## Rules
- The charter stays marked DRAFT until the operator publishes it; agents never remove the marker or answer an open policy question (design/09 § Moderation, design/10 § Open questions).
- Every moderation rule has a heading of the form ``### `rule-id` — Title``. The id matches `^[a-z0-9][a-z0-9-]*$`, at most 64 characters, because a removal cites it (M2-10) and the public log shows it.
- Never rename or reuse a published rule id; add a new one and mark the old one retired.
- Rules are position-independent: no rule removes content for the position it takes (design/09).
- Placeholders only; no names, contacts, or private deployment details.

## Commands
- `sh test/acceptance/M2-17/run.sh` checks rule ids, deliverable files, and the app link.

## Gotchas
- The app links to this file's repository path (`charterHref` in `app/src/lib/links.ts`); moving the file breaks the link. The acceptance script and `app/tests/charter-link.spec.ts` check it.
