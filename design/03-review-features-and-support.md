# 03 — Review Features and Support

## Purpose

Give reviewers three ways to respond to a bill (comment on lines, suggest exact changes, give an overall verdict) and define how support is counted.

## Scope

**In scope**
- Line comments and threads
- Suggested edits and their side-by-side display
- Bill-level support/oppose with reason tags, including rider tagging
- Support rules, minimum threshold, and how counts are displayed

**Out of scope**
- Who may perform these actions (see [05](05-roles-and-stewardship.md), [08](08-onboarding-and-verification.md))
- How items reach legislators (see [07](07-legislator-brief-and-responses.md))
- Abuse handling (see [09](09-integrity-moderation-and-privacy.md))

## Features at a glance

| Feature | Scope | Author writes | Signal |
| --- | --- | --- | --- |
| Line comment | One line or a range | Questions, concerns, context, local impact | None |
| Suggested edit | One to three lines (stewards: any range) | Exact replacement text or deletion, plus a short plain-language reason (required) | Support only |
| Bill-level signal | Whole bill | Optional comment and reason tags | Support or oppose |

## Line comments

- Any eligible reviewer can comment on any line or line range.
- Selecting a line that has nested lines selects its whole block by default ([01](01-bill-ingestion-and-display.md)). A comment may then narrow it to a custom range (for example lines 5–7 of the block 5–8); a line with nothing nested under it can be selected alone.
- Threaded replies.
- A comment keeps exactly the range selected, even part of a block (for example lines 13–17 of the block 13–25); only suggested edits widen over nested lines (operator, 2026-11-28, round 3).
- A withdrawn comment with no replies hides its thread from the bill view and the section counts; its direct link shows it as withdrawn (operator, 2026-11-28, round 3).
- No count, no reactions that act as a signal. Comments exist for understanding and debate.
- Steward replies may be marked **steward context** (sourced facts) — see [05](05-roles-and-stewardship.md).
- A comment thread shows in the bill text under the last line it targets, as in the M0 demo, and on its own thread page (operator, 2026-11-28, round 2). Collapsing long chains is [M2-21](tasks/m2/21-collapse-comment-chains.md).
- Activity measure per thread (e.g. participants, replies) is used to pick the **top concern** per section for the brief.

## Suggested edits

**Content**
- Target anchor: one line or a contiguous range, in a specific official version.
- **At most three lines** for anyone without the steward role, counting exactly the lines selected (operator, 2026-11-29). Stewards have no limit; their forms warn that more than three lines reads poorly on a phone. Three is provisional: the limit is configuration (`SUGGESTION_MAX_LINES`, 0 = no limit), and the M2 tester sessions on real phones and real bills set it, balancing features against readability on phones (operator, 2026-11-28).
- **The target is exactly the lines selected** (operator, 2026-11-29; replaces the rule that an edit always widens over nested lines). A lead-in line can be edited alone. Block links stay, to link a line with everything nested under it, beside exact line and range links.
- Replacement text (may be empty for a deletion).
- Short plain-language reason, required: the author justifies the edit (operator, 2026-11-28).
- Its own comment thread, open to every reviewer, for public feedback on the suggestion (operator, 2026-11-28). Comments on a suggestion show on its own page and thread page, never in the bill view or the section suggestions page. The thread (`ts-<suggestion id>`) begins with its first comment, whose writer is the thread's author for moderation (M2-19).

**Display**
- In the bill view, suggested edits are not in line: each section header links "N suggestions · N comments" to the section's suggestions page, which lists them side by side with the official words, comments hidden and long replacements collapsed. Each suggested edit has its own page with its whole comment thread (operator, 2026-11-28, round 2).
- Side-by-side (on the section suggestions page and on each suggestion's page): bill lines beside the replacement, deletions struck, insertions marked.
- Multiple suggestions on overlapping lines are shown together, ranked by support.
- Each shows its steward status: *well formed*, *not reviewed*, or a pending wording fix.

**Revision**
- The author may revise their suggestion. Every revision is kept and viewable.
- The author may revise the replacement, title, and reason at any time, with or without support (operator, 2026-11-29; replaces additive-only revision after support). A revision made after the first support is marked *edited* on the suggestion, with a link to its revision history; supporters keep their support.
- Supporters and everyone who commented on the suggestion are notified of every revision, so they can withdraw or respond. Accepting a steward wording fix is applied as a new revision the same way.

**Steward interactions** (performed under [05](05-roles-and-stewardship.md))
- Mark well formed
- Offer a wording fix; the author accepts or rejects. The offered wording is private to the author until accepted; others see only *wording fix pending* (M2-24).
- Each steward action notifies the author (M2-24).
- Each suggested edit shows its steward history: the public log entries for it (action, date, steward role id, and the steward's note when given) under its steward status (operator, 2026-11-29).
- Combine duplicates; supporters keep their support on the combined item

## Bill-level signal

- Each reviewer may mark the bill **Support**, **Oppose**, or leave it unmarked.
- Optional comment explaining the position. A signal comment is **never shown with its author**: it is private to the author and may reach the brief only as an anonymous excerpt, released in batches with other excerpts ([11](11-ai-security.md)).
- An Oppose may carry one or more reason tags:
  - **Too complex** — hard to follow or does too much at once.
  - **Unrelated riders** — the reviewer selects which sections they consider riders.
  - **Disagree with the policy** — opposition to substance.
- Reviewers **cannot** propose splitting or restructuring the bill.

### Rider tags
- Tags are per-section selections attached to an Oppose that carries *unrelated riders*, from the bill's latest version (M2-23).
- Reason tags (`too-complex`, `unrelated-riders`, `disagree-with-policy`) are Oppose only and all optional. Switching to Support or withdrawing clears the reasons and rider picks in the same write; dropping *unrelated riders* clears the picks (operator, 2026-11-28).
- Aggregated per reason and per section: count, and share of the published oppose count of the same batch; "fewer than N" when either side is below N. Nothing stored links a tag to the Oppose or the account; the link is enforced at write time only (M2-23).
- Stewards may attach a factual context note to a heavily tagged section; tags themselves are never removed ([05](05-roles-and-stewardship.md)).

## Support rules

1. One support per reviewer per suggested edit.
2. One support-or-oppose per reviewer per bill.
3. All signals are withdrawable while the bill is in review. A reviewer can switch a bill signal between Support and Oppose directly, without withdrawing first; the new value replaces the old one.
4. Reviewers may support any number of items, including competing suggestions on the same lines.
5. Suggested edits have **no opposition, no majority, and no pass/fail**.
6. An item becomes **brief-eligible** at a minimum support count: 25 supporters in the jurisdiction (operator, 2026-11-28).
7. Signals are frozen when the bill closes.

### Count display
Every count is shown two ways:
- Raw number.
- Share of reviewers of this bill. A reviewer of a bill is a person who took an action on it: wrote a comment or suggested edit, gave a bill signal, supported a suggested edit, or made any other review action on that bill (operator, 2026-11-28). Opening or reading a bill does not count, and neither does a markup request (operator, 2026-11-28).

Counts are published in batches at a fixed interval, never updated per event, so a change cannot be tied to one person's action. Counts below a small threshold are shown as "fewer than N" ([11](11-ai-security.md)).

A bill signal publishes two counts: support under the bill's item id and oppose under `<bill>:oppose`. They are suppressed together, so one cannot be derived from the other (M2-08). The reviewer total is published per batch as the item `<bill>:reviewers`, with the same "fewer than N" (M2-08b). Each count's share is taken from published numbers of the same batch and is absent when either side is suppressed. Nothing stored links a reviewer to an account or one bill to another.

### Why suggested edits are support-only
The only ways to push back on a suggestion are to write a better one or to explain the problem in its comment thread or a line comment. This rewards constructive work and removes the incentive to brigade a suggestion down. Opposition exists where it matters most: the whole bill.

## Domain concepts

- **Comment thread** — anchor, root comment, replies, author display names, timestamps, moderation state.
- **Suggested edit** — anchor, replacement text, reason, author, revision history, steward status, combined-into link, stale state, support count.
- **Bill signal** — reviewer, bill, value (support/oppose), optional comment, reason tags, rider section selections, timestamps.
- **Support** — reviewer, suggested edit, timestamp, verification tier at time of support. Private.
- **Reviewer of a bill** — the denominator population. Needs a precise definition (see open questions).

## Rules and invariants

- Individual signals are private; only aggregates are shown ([09](09-integrity-moderation-and-privacy.md)).
- Signals carry no weighting by tier, role, or reputation.
- Authors do not automatically support their own suggested edits; they may support them (M2-19 keeps the control).
- No published count changes in response to one person's action within an attributable window ([11](11-ai-security.md)).
- Reading of a bill (for the denominator) is measured only in aggregate, never stored per person.
- Notifications about supported items carry no position detail beyond a link to the item.
- People are told, when writing, that comments and suggestions are public and may reveal their position.
- Stewards' and officials' own signals carry no extra weight; legislator/staff accounts cannot signal at all ([05](05-roles-and-stewardship.md)).

## Dependencies

- [01](01-bill-ingestion-and-display.md) for anchors.
- [02](02-versions-and-review-lifecycle.md) for stale handling.
- [08](08-onboarding-and-verification.md) for eligibility and tier recorded on each signal.
- [07](07-legislator-brief-and-responses.md) consumes eligible items and aggregates.
- [11](11-ai-security.md) inference threats on counts and comments.

## Open questions

- **Denominator:** what counts as "reviewed this bill" — opened it, scrolled a section, signed in on it?
- **Support-only blind spot:** should the brief also count line comments that raise concerns on the same lines as a suggestion?
- **Delivery minimum:** 25 is decided for now (operator, 2026-11-28). Should it scale with jurisdiction size?
- **Small-count threshold and batch interval:** what N and what interval ([11](11-ai-security.md))?
  - **Decided (operator, 2026-11-28, M2 prototype):** batches hourly; N is a configuration value that grows with the user base, starting at 5. Exact counts with batching and suppression, no noise. Final values are an M2 exit decision ([M2-00](tasks/m2/00-decisions-and-prerequisites.md)).
- **Rider threshold:** how many tags before the brief calls out a section, and should a steward first confirm the section is unrelated?
- Can a suggested edit span multiple non-contiguous ranges or sections?
  - **Decided (operator, 2026-11-28):** no. A suggested edit replaces one contiguous line range in one section; several changes are several suggestions.
- Are line comments allowed on sections tagged as riders, linked to the tags?
