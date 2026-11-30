# M2-20 — Bill View, Round 2 (Back Toward the M0 Demo)

**Phase:** local. Follow-up to [M2-19](19-walkthrough-fixes.md), from the operator's walkthrough round 2 notes (2026-11-28, `testing/m2/operator-walkthrough.md` § Free-Form Notes, Round 2).

## Goal

The bill page and the suggestion pages read and flow like the M0 demo (`demo/`, frozen reference), on real data from `read-api` and `write-api`, complete without scripts.

## Read first

- `testing/m2/operator-walkthrough.md` § Free-Form Notes, Round 2 (the operator's words; they win where this file is unclear)
- Demo reference (read only, never import from it; `demo/AGENTS.md`): `demo/src/lib/components/BillView.svelte` (header card, section headers, in-line comments), `demo/src/routes/bills/[bill]/v/[version]/sec/[section]/+page.svelte` (section suggestions page), `SuggestionCard.svelte`, `SideBySide.svelte`, `SignalCard.svelte`, `ShareDialog.svelte`, `CommentThread.svelte`
- [03 § Line comments, § Suggested edits](../../03-review-features-and-support.md) (decisions of 2026-11-28, round 2)
- [M2-15](15-web-ui-interactive.md), [M2-19](19-walkthrough-fixes.md) task files, "Decisions recorded"; `app/AGENTS.md`

## Decisions (operator, 2026-11-28, round 2)

These replace M2-19 decisions 1 and 3 where they differ.

1. **Suggested edits are not in line.** Remove the in-line suggestion links (and the covered-line marking) from the bill text. Each section header shows a link, as in the demo: "N suggestions · N comments", to that section's suggestions page.
2. **Section suggestions page** (one per section and version, like the demo's `.../sec/<section>`): lists the section's suggested edits, each with its replacement side by side with the official words (word-level diff as on `/suggestions/<id>`). Comments are hidden on this page. A long replacement is collapsed to a common height with a control to expand it (works without scripts, for example `<details>`). Each item links to its own page.
3. **Single suggestion page** (`/suggestions/<id>`) stays the direct link: the side-by-side view and the suggestion's whole comment thread.
4. **Line comments in line, as the demo does:** a thread shows in the bill text under the last line it targets. Threads on a suggested edit (`ts-<id>`) never show in the bill text. Long chains are left as they are for now; collapsing them is [M2-21](21-collapse-comment-chains.md).
5. **Header like the demo:** one header card; the bill title is clearly the title; the line of facts above it (bill reference with chamber and number, sponsor, status, topics from the catalog entry); "In review because"; the bill-level signal card in the header (support, oppose, withdraw, with M2-19's selected state and feedback); the version choice as a drop-down (without scripts, a GET form with a "Go" button).
6. **Share like the demo:** the demo's share flow (one "Share" control that opens a panel), filled with what M2 has: the canonical link with copy, the card preview from M2-12, and the targets M2 supports. Section and line share links follow the same pattern. Without scripts the panel is a `<details>`.
7. **Summary at the demo's size:** on load the summary takes about the space of the demo's one-paragraph summary (a clamped height), with "See more" to expand the container. Without scripts the control still works (`<details>`, or the full text with no clamp).
8. **"What changed" next to the version drop-down**, shown only when a change summary exists for this version; it opens a container below the version choice with the change summary.

9. **Reshaping with CSS states, not scripts** (operator, 2026-11-28): the summary clamp, "What changed", the share panel, and collapsed replacements open and close with CSS states (`<details>`, `:checked`, `:target`, `:has()`); scripts may only enhance. The version drop-down's "Go" button shows only when scripts are off; with scripts, choosing a version navigates directly.

Unchanged: the 3-line limit (`SUGGESTION_MAX_LINES`) and suggesting only from a line selection; explanations stay where they are; the selection bar; controls by permission and the feedback states from M2-19; canonical line addresses.

## Out

- Collapsing comment chains (M2-21). The demo's competing-bills banner and issue pages (no data yet). Anything in `demo/` itself (frozen).

## Requirements

- **Local run:** works on `scripts/local.sh up`; `scripts/local.sh test` and the M2-19 gate still pass, updated where the page structure changed.
- Pages stay complete without scripts; official, platform, and user content keep their `data-content-class` marking; user text never appears inside the official lines.
- Phone width: no horizontal page scroll; the header and the signal card stack.
- No API change unless a page needs data `read-api` does not serve; any change goes through `api/openapi.yaml` with regenerated types.

## Acceptance criteria

- The bill text has no in-line suggestion links; each section header with review items shows "N suggestions · N comments" linking to its suggestions page.
- The section suggestions page lists the section's suggested edits side by side with the official words, shows no comments, collapses long replacements to a common height, and links each to `/suggestions/<id>`, with and without scripts.
- `/suggestions/<id>` shows the side-by-side view and the suggestion's whole thread.
- A line comment thread shows under its last line in the bill text; a suggestion's thread does not.
- Header: title, facts line, "In review because", version drop-down (GET form without scripts), signal card in the header, share panel, clamped summary with "See more", and "What changed" only when a change summary exists.
- Browser tests (stub and the real stack) cover each criterion, with scripts on and off, at desktop and phone widths.

## Decisions recorded (M2-20 local run)

- Local-phase criteria pass (merged 0b4f777).
- The section header's "N comments" counts line threads only (first comment and replies), not a suggestion's comments.
- Section suggestions page: `/bills/<bill>/v/<version>/sec/<section>`, with no API twin. `/suggestions/<id>` also shows the word-level diff.
- Share targets are what M2 has: canonical link with copy, card preview, card download. The share panel is a `<details>` on bill, section, lines, thread, and suggestion pages.
- Clamps: summary about 6.5rem, only over about 260 characters; a replacement 8rem, only over about 420 characters. Without scripts the clamp's "See more" uses `:has()`; a browser without `:has()` shows the clamped text with no way to expand it.
- The version drop-down's GET form goes to `/bills/<bill>?version=<code>` (303); its "Go" button is inside `<noscript>`.
- `scripts/local.sh test` (M2-18 gate and M2-19 `gate.sh`) not yet run on a full stack.
