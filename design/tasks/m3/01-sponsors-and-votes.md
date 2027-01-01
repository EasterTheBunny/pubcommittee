# M3-01 — Sponsors, Co-sponsors, and Official Votes (Draft)

**Phase:** M3 (draft written 2026-11-29; numbering is provisional until M3 is planned). Local first, then cloud as the rest of M3.

## Goal

A reader can see who sponsors a bill and how each chamber voted on it when it moved forward, without the bill page filling with names. Stewards' conflict rule ([05](../../05-roles-and-stewardship.md)) can be checked, because co-sponsors are now stored. Official counts stay with their source: the page always points to `congress.gov` for them.

## Read first

- [01 § Inputs, § Two-layer view, § Sponsors and official votes](../../01-bill-ingestion-and-display.md) (display rules, 2026-11-29)
- [02](../../02-versions-and-review-lifecycle.md) (a final vote closes review), [05 § Safeguards](../../05-roles-and-stewardship.md) (conflict rule), [design/README § Global principles](../../README.md#global-principles) ("Not a vote")
- `tool-bill-xml` skill (BILLSTATUS), M1-05 ingest task file

## Decisions (operator, 2026-11-29)

1. **Sponsor info behind a button.** The header facts line keeps the sponsor's name. A "Sponsor info" control opens a popup with the sponsor and every co-sponsor: name, party, state (and district), date joined, whether an original co-sponsor, whether withdrawn and when. Each name links to its `congress.gov` member page. No list of co-sponsors on the page itself.
2. **Official votes when a chamber votes to move the bill forward.** When BILLSTATUS records a vote in the House or Senate (passage, or another recorded vote that advances the bill), the bill gets a vote entry: chamber, date, the question, result, yea and nay totals, and roll-call number, linked to the official roll call (clerk.house.gov or senate.gov). Votes open in a popup from a control in the header and from the bill-level signal card. No per-member vote list in the app.
3. **Official counts notice.** Wherever votes or the signal card show, a notice says that PubCommittee's support and oppose are reviewers' signals, not official votes, and that official counts and roll calls are on `congress.gov` (with a link to the bill's `congress.gov` page).
4. **Popups without scripts**, as the share popup (M2-24): the HTML `popover` attribute with a `popovertarget` button.

## Scope

**In**
- Ingest (`job-ingest`, `internal/govinfo`, BILLSTATUS parse): co-sponsors (bioguide id, name, party, state, district, date, original, withdrawn date) and recorded votes from the actions (chamber, date, question, result, totals, roll number, source URL). Re-ingest updates them; a withdrawn co-sponsor keeps a withdrawn date, never disappears.
- Contract and `read-api`: sponsor and co-sponsor list and votes on the bill (or a sub-resource), public and cached like other bill metadata. Additive changes only.
- App: the two popups (decisions 1 and 2), the vote control on the signal card, the notice (decision 3), complete without scripts, at phone width.
- Steward conflict rule: `write-api` refuses a steward action (mark well formed, wording fix, combine, rider-tag note) on a bill the steward's member sponsors or co-sponsors, once role grants name the member (M3 role grants, [05 § Platform administration](../../05-roles-and-stewardship.md#platform-administration)).

**Out**
- Per-member vote breakdowns; committee votes without a recorded roll call; vote schedules for brief timing ([07](../../07-legislator-brief-and-responses.md), separate source).

## Requirements

- Facts from BILLSTATUS only, shown as official content (`data-content-class="official"`), each with its source link.
- No vote or sponsor data mixed into PubCommittee counts, shares, or the brief's numbers.

## Acceptance criteria

- A bill with co-sponsors shows only the sponsor in the header; "Sponsor info" opens a popup with every co-sponsor and the stated fields, with and without scripts.
- A bill that passed the House shows a vote entry with totals and a roll-call link; the votes popup opens from the header and from the signal card.
- The official counts notice shows with the votes and on the signal card, linking to `congress.gov`.
- Re-ingest after a co-sponsor withdraws shows them as withdrawn with the date.
- A steward whose member co-sponsors a bill is refused a steward action on it with a clear message.

## Open questions

- Which recorded votes "move the bill forward" beyond passage (motions to proceed, cloture, conference reports, veto overrides)? Default: every recorded vote BILLSTATUS lists for the bill, labelled by its question.
