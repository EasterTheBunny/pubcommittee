# M2-21 — Collapse Long Comment Chains in the Bill Text

**Deferred to M3 (operator, 2026-11-29).** The collapse rule is still the operator's pick.

**Phase:** local. Follow-up to [M2-20](20-bill-view-round-2.md) (operator, 2026-11-28, walkthrough round 2).

## Goal

Line comment threads show in line under the lines they target (M2-20), but long chains clutter the bill text. Find a way to collapse them so the bill stays readable, on phones first.

## Scope

**In**
- Options for collapsing a thread in the bill text (for example: show the first comment and a "N more replies" control; a fixed number of replies; collapse all threads in a section by default), each tried on real bills with real threads at phone and desktop widths.
- A recommendation for the operator, then the chosen option built in `app/`, working without scripts (`<details>` or links to `/threads/<id>`).

**Out**
- Comment threads on suggested edits (they never show in the bill text).

## Open questions

- Which collapse rule, and its numbers (operator decision, ideally from the M2-17 tester sessions).

## Acceptance criteria

- The chosen rule keeps every line of a section readable with its threads collapsed; the whole thread is one action away and on `/threads/<id>`.
- Works without scripts; browser tests at phone and desktop widths.
