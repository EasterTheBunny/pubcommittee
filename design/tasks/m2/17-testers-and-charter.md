# M2-17 — Tester Sessions and Draft Charter

**Phase:** local (materials, charter, operator walkthrough), then cloud (sessions with invited testers in `staging`).

## Goal

The M2 exit evidence that only people can give: testers complete the review cycle on real bills without guidance, their suggested edits are judged for usability, and a draft public charter exists for support and moderation.

## Read first

- [MILESTONES § M2](../../MILESTONES.md#m2--interactive-prototype) (exit criteria)
- [03](../../03-review-features-and-support.md), [09 § Moderation](../../09-integrity-moderation-and-privacy.md#moderation), [10 § Write barriers](../../10-machine-access.md#write-barriers), [11](../../11-ai-security.md)

## Scope

**In (agents prepare; the operator runs)**
- Session plan: tasks per tester on the three M1 exit bills, observation notes, and a short questionnaire, with no personal data beyond what testers volunteer.
- Rubric for "usable suggested edit" (reads as legislative text, right defined terms, no broken cross-references), used by the operator or a volunteer drafter.
- Draft public charter: support rules, moderation rules with numbered rules that removals cite, the rule against automated submission, injection text treated as spam, and AI-assisted drafting allowed with no label (decided in [M2-00](00-decisions-and-prerequisites.md)).
- A findings report: completion without guidance, suggested-edit usability rate, issues found, and the proposed batch interval and N.
- The suggested-edit line limit ([M2-19](19-walkthrough-fixes.md), provisional 3): testers on their own phones suggest edits on real bills; record readability and what edits the limit blocked, and propose the value.

**Out**
- Recruiting offices or stewards (M3).

## Acceptance criteria

- **Local phase:** the operator walks through the session plan on `scripts/local.sh up` with the seeded accounts; issues found are fixed or recorded.
- **Cloud phase:** sessions held in `staging` with the testers from [M2-00](00-decisions-and-prerequisites.md); findings report recorded.
- Draft charter published in the repository and linked from the app.
- Batch interval and N decided by the operator from the findings (MILESTONES § M2 exit).
- Suggested-edit line limit decided by the operator from the same sessions (operator, 2026-11-28).

## Notes from M2-13

- Draft rule against automated submission and injection text as spam: `test/acceptance/M2-13/charter-automation-rule.md`. Left for the charter: where criticism of AI summaries becomes manipulation, and whether assistive software counts as automation.

## Decisions recorded (M2-17 local run)

- Merged (local materials only). `testing/m2/`: session plan on the three exit bills, observation sheet, questionnaire, rubric with scoring sheet, findings-report template (current values 1h, N = 5, brief minimum 25; proposal column blank), and `operator-walkthrough.md` for the local acceptance criterion.
- Draft charter at `charter/CHARTER.md`, marked DRAFT: support rules 1 to 10, moderation rules with ids that removals cite, AI-assisted drafting allowed with no label, and four open policy questions (criticism of AI summaries, assistive software, a position-independent manipulation test, detection and disclosure).
- The app's footer links the charter at its repository path (`charterHref` in `app/src/lib/links.ts`); the link resolves once the charter is on `main` and the repository is public. No in-app page.
- Not done (operator): the local walkthrough, publishing the charter, the staging sessions, and the batch interval and N decision.

## Open questions

- The manipulation test that does not depend on position ([10 § Open questions](../../10-machine-access.md#open-questions)).
