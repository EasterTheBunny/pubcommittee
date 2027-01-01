# M2-10 — Basic Moderation and Steward Actions

**Phase:** local, then cloud phase in `dev`.

## Goal

Testers flag content; a moderator removes content with a reason that lands in the public moderation log; a steward marks a suggestion well formed, offers a wording fix the author accepts or rejects, and re-anchors stale suggestions.

## Read first

- [09 § Moderation](../../09-integrity-moderation-and-privacy.md#moderation) (rules, actions, log, removed content)
- [05 § Steward activities](../../05-roles-and-stewardship.md#steward-activities) and [§ Platform administration](../../05-roles-and-stewardship.md#platform-administration)
- [architecture § Administration](../../../architecture/README.md#administration) (role grants and the public log from M1-12)

## Scope

**In**
- Flag: any signed-in tester; counted in aggregate only.
- Remove with a reason that names a published rule; the log entry does not republish the content or personal data; the item shows as removed.
- Suspend account: moderator, logged with reason; a suspended account cannot sign in or write (in M2, decided in [M2-00](00-decisions-and-prerequisites.md)).
- Steward actions, single-person: mark well formed; offer a wording fix (author decides); re-anchor a stale suggestion whose meaning is unchanged, or flag it changed.
- Role grants for test stewards and moderators through `admin-api` (`roles` table), each grant in the public log.
- Removal events in the change feed ([M2-14](14-exports-and-feed.md)).

**Out**
- Appeals and the community panel, combining duplicates, two-party sign-off (M3).

## Requirements

- **Local run:** adds what it builds to `compose.yaml` and `scripts/local.sh` under resource limits, so `scripts/local.sh up` shows it ([environments § Local run](environments.md#local-run)).
- Every privileged action public and attributed (global principles); attributed to a stable public role id such as `moderator-3`; the operator holds the mapping (decided in [M2-00](00-decisions-and-prerequisites.md)).
- Stewards and moderators act through the product's pages and `write-api`, not `admin-api`; only grants use `admin-api`.

## Acceptance criteria

- A removal appears in the public log with its rule and without the removed text.
- A wording fix changes the suggestion only after the author accepts.
- A re-anchored suggestion opens at its new anchor and keeps its support.
- A tester without a role cannot call a steward or moderator route.

## Decisions and gaps recorded (M2-10 local run)

- Filled from M2-04's list: steward-review values and the pending wording-fix store (`data.Suggestion.StewardReview`, `PendingFix`); `ReviewCuration` port methods; `/v1/moderation-log` now serves `actor_role` and `?subject=`; the author's `POST /v1/suggestions/{id}/wording-fix` decision.
- A pending fix offered before the author revises is refused on accept with `409` (stale base); the steward offers it again.
- `flag-changed` marks the suggestion stale; the port has no separate "meaning changed" value.
- `rule` is checked by pattern only (`^[a-z0-9][a-z0-9-]*$`, up to 64 characters). The draft charter (`charter/CHARTER.md`, M2-17) lists ids (`threats`, `harassment`, `personal-data`, `spam`, `automated-submission`, `injection-text`, `multiple-accounts`); checking removals against that list waits until the operator publishes the charter.
- Open, operator: how `admin-api` names the person for a role grant (no identity lookup without creating an account); where a steward or office grant's verification is stored (`RoleGrant` has no field); the author cannot see a pending wording fix in the contract; no route lifts a suspension.
- Cloud phase: a Firestore `Flags` adapter; `wiring_cloud.go` wiring of `Deps.Moderation`; a Postgres-backed `RoleBook`. Postgres `Accounts.List` orders by database collation while `memwrite` orders by bytes; consider `COLLATE "C"`.

## Open questions

- None; attribution and suspension are decided ([M2-00](00-decisions-and-prerequisites.md)).
