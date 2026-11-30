# M2-15 — Interactive Web UI

**Phase:** local, then cloud phase in `dev` and `staging`.

## Goal

The M0 review experience on M1's real text: sign in, the side-by-side view, line comments, suggested edits, support and the bill-level signal, markup requests, the inbox, steward and moderator actions, and share links, all working without scripts where the design requires it.

## Read first

- `demo/` (the M0 prototype) and `app/` (M1)
- [03](../../03-review-features-and-support.md), [06](../../06-sharing.md), [08 § Installable app](../../08-onboarding-and-verification.md#installable-app), [§ Notifications](../../08-onboarding-and-verification.md#notifications)
- [architecture § Web tier](../../../architecture/README.md#web-tier) and [§ Progressive web app](../../../architecture/README.md#progressive-web-app)

## Scope

**In**
- Sign-in and sign-out through `write-api` redirects; per-bill pseudonyms shown on pages (decided in [M2-00](00-decisions-and-prerequisites.md)); public-content warning before the first write.
- Side-by-side view of a version and its review items; line comment and suggestion forms; diff view for suggestions; support and withdraw; bill-level signal; markup request with optional reason.
- My signals page (view and withdraw), inbox, device-notification opt-in.
- Steward and moderator controls for test roles.
- Share buttons and preview metadata from [M2-12](12-share-links-and-cards.md).
- Placeholders in `app/src/lib/placeholders.ts` replaced for M2 features; M3 placeholders kept.

**Out**
- Brief delivery, office responses, appeals (M3).

## Requirements

- **Local run:** adds what it builds to `compose.yaml` and `scripts/local.sh` under resource limits, so `scripts/local.sh up` shows it ([environments § Local run](environments.md#local-run)).
- Every write is a form that works without scripts (POST through `write-api` with the anti-forgery token); scripts only enhance.
- Credentialed pages never cache at the CDN; public review-item pages follow the TTL decided for review-item freshness (architecture § Open decisions).
- Counts shown with batch and "fewer than N" rules; never a live per-event count.

## Acceptance criteria

- Playwright on the local stack (`scripts/local.sh up`): a tester signs in (stand-in provider), comments, suggests, supports, withdraws, and sees the inbox, with scripts on and off.
- The page shows no count that changes between batches.
- **Cloud phase:** the same flow in `dev` with Google sign-in.

## Notes from M2-12 (operator, 2026-11-28)

- The share card of a stale thread or suggestion shows its stale state as platform text (design 06 § Open questions); M2-12's `app/src/lib/cards.ts` renders stale items like fresh ones today.

## Notes from M2-13

- `review.PublicContentWarning` (`internal/review`) is the public-content warning copy, and nothing serves it yet. Show it before a person's first write; decide how the copy reaches the app (an API field, or the text in `app/` with a test tying it to `review.PublicContentWarning`).

## Decisions (operator, 2026-11-28, after the first M2-15 run)

- The first run built every write and signed-in page as HTML forms served by `write-api` (`/forms/<op>`, `/account/*`), because `write-api` had no CORS. Not merged. Required instead: credentialed CORS on `write-api` from the web origin only, and the app calls `write-api` from the browser for signed-in state and in-page writes (JSON with the anti-forgery header), with the form pages kept as the path that works without scripts.
- The public-content warning is always shown on every content form and on the account page; no stored acknowledgement.

## Decisions recorded (M2-15 local runs)

- Merged ab6e4fb (both runs). Credentialed CORS from the web origin only; in-page writes by `fetch` in a dialog, falling back to the `write-api` form pages without scripts, on a network failure, a 5xx, or a 401; a stale anti-forgery token is refreshed once. Device push opt-in uses `subscribeThisDevice` when signed in, with the form path as fallback; sign-out unsubscribes the device first. The session cookie needed no change (`HttpOnly`, `SameSite=Lax`, `Secure`, host-only on `write-api`).
- Stale cards carry the platform sentence "The lines this item is about changed in a later version." Placeholders for features now built were removed.
- Browser checks: write-flow (scripts off) and write-fetch (scripts on) pass on the local stack; the M1 page specs need bill `us-119-hr-4127`, which `scripts/local.sh seed` does not hold, and pass against the fixture `read-api` (`SEED_FIXTURES=1`). Push subscription end to end needs a real browser (L2, operator).
- Not built: share of reviewers on the bill page (it is on the brief); a push unsubscribe that does not depend on local storage (no list-subscriptions route). Review-item freshness TTL stays open (architecture § Open decisions): pages use `max-age=60` plus the web host's 5-minute cache.

## Open questions

- Review-item freshness TTL ([architecture § Open decisions](../../../architecture/README.md#open-decisions)).
