# M2-05 — `write-api`: Sign-in, Sessions, and Write Barriers

**Phase:** local first (a local identity provider stand-in), cloud phase for Google and Facebook.

## Goal

A new service, `write-api`, signs testers in with Google or Facebook (tier 1), keeps server-side sessions, and refuses every write that does not come from the product's own pages, within per-account rate limits.

## Read first

- [architecture § Identity and personal data](../../../architecture/README.md#identity-and-personal-data) (sign-in, sessions, inventory, platform logs)
- [08 § Social sign-in](../../08-onboarding-and-verification.md#social-sign-in), [§ Tier 1 signals](../../08-onboarding-and-verification.md#tier-1-signals), [§ Eligibility](../../08-onboarding-and-verification.md#eligibility)
- [10 § Write barriers](../../10-machine-access.md#write-barriers)
- [architecture § HTTP services](../../../architecture/README.md#http-services-read-api-write-api-worker)

## Scope

**In**
- `cmd/write-api`: OAuth authorization code with PKCE, `state`, and `nonce` for Google (`openid` only) and Facebook (`public_profile`, `id` only); `HMAC(k_identity, provider ‖ subject)` to account; pseudonymous display name chosen at first sign-in; `us_at_signup` and day only.
- A local stand-in identity provider for `local` and CI (fake principals), so the whole flow runs without a provider account.
- Sessions in SQL (decided in [M2-00](00-decisions-and-prerequisites.md)): opaque id, `HttpOnly`, `Secure`, `SameSite=Lax`, host-only on `api.<domain>`; server-side expiry; sign-out deletes the record.
- Barriers: `Origin` must be `https://<domain>`; per-session anti-forgery token on every write; no bearer tokens or API keys; credentialed CORS only from the web origin `https://<domain>` (operator, 2026-11-28; architecture § Web tier), none for any other origin; per-account rate limits keyed through `Keys`.
- Test-user gate: only invited test accounts can sign in during M2. Locally, `scripts/local.sh seed` creates them on the stand-in provider (a tester, a steward, a moderator).
- The routes for writes delegate to [M2-06](06-review-items.md), [M2-07](07-signals-and-markup-requests.md), [M2-09](09-notifications.md), [M2-10](10-moderation-and-steward-actions.md); this task owns the service, auth, and barriers.

**Out**
- Phone, address, or ID verification (M5). Passkey presence checks (later).

## Requirements

- **Local run:** adds what it builds to `compose.yaml` and `scripts/local.sh` under resource limits, so `scripts/local.sh up` shows it ([environments § Local run](environments.md#local-run)).
- No raw provider subject, email, name, or IP stored or logged (architecture § Personal data inventory, § Platform logs).
- `write-api` is the only service the browser sends credentials to.
- The allowed `Origin`, cookie host, and provider endpoints are configuration: on the local stack the app and `write-api` run on `localhost` ports (one site, so `SameSite=Lax` cookies work) with the stand-in provider; in the cloud phase they are `https://<domain>`, `api.<domain>`, Google, and Facebook.
- Every write and its refusal is countable in metrics without identity (architecture § Privacy rules for telemetry).

## Acceptance criteria

- Sign-in, session, and sign-out pass end to end on `local` with the stand-in provider; a test shows no provider subject or IP in SQL or logs.
- A write with a wrong `Origin`, a missing or stale anti-forgery token, or a bearer token is refused with a problem response.
- A burst over the per-account limit gets `429` with `Retry-After`.
- **Cloud phase:** Google and Facebook sign-in work in `dev` on `account.<domain>`; an uninvited account is refused.

## Notes from M2-04 (API contract)

- Route names and the `barrier-refused` problem shape (with its `barrier` field) are fixed by `api/openapi.yaml`. `api/oapi-codegen.yaml` generates models and the embedded spec only for `write-api`; wire its handlers from them.
- The stand-in identity provider uses the same `/auth/{provider}/…` routes; `provider` is `google|facebook` in the spec, so decide how the stand-in registers.
- `internal/contract` examples for write routes are served by stubs; replace them with the real handlers.

## Decisions recorded (M2-05 local run)

- The stand-in provider (`adapters/localidp`) registers under both provider names, `google` and `facebook`; its pages are `/standin/<provider>/authorize` and `/pick` on `write-api`.
- Seeded invites on `local` and `memory`: a tester on google and facebook, a steward, and a moderator; an uninvited `outsider` is refused. Invite roles are granted at first account creation with scope `us` and `granted_by` `invite`.
- `us_at_signup` comes from `COUNTRY_HEADER`, or `DEFAULT_COUNTRY` on the local stack.
- Routes register through `Server.HandleWrite` (all barriers) and `Server.HandleSession` (private reads); later tasks use these.
- Cloud-phase code (merged 07e07c1, run r20261129-1902). Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres, all M2 acceptance, gcp and emulator tests of `cmd/write-api`, `socialidp`, `gcpsecret`, `kmsgcp`.
  - Adapters `socialidp` (Google `openid` only, ID token verified locally: RS256 against Google's published keys, issuer, audience, authorized party, times, nonce; Facebook `public_profile` only, code exchange then `debug_token`) and `gcpsecret` (Secret Manager by version name). No new Go module.
  - `wiring_cloud.go` reads `WEB_ORIGIN`, `PUBLIC_URL` (exactly one label in front of the `WEB_ORIGIN` host, for example `account.<domain>`), `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET_REF`, `FACEBOOK_APP_ID`, `FACEBOOK_APP_SECRET_REF`, `POSTGRES_DSN_SECRET_REF`, `KMS_KEY_RING`, optional `KMS_KEY_VERSION` (default 1), plus the shared settings (`INVITES`, `SESSION_TTL`, `WRITE_API_LIMITS`, `SUGGESTION_MAX_LINES`, …). It refuses `COOKIE_INSECURE` and any emulator host; the `emulator` target refuses to start.
  - Facebook web login returns no nonce: only a provider implementing `write.NoncelessProvider` (Facebook) may return none; the state, PKCE verifier, and the sign-in record bound to the `__session` cookie still bind the callback (M2-27).
  - Review, moderation, and notification routes stay off on `gcp` until [M2-28](28-cloud-review-stores.md) adds their cloud stores.
  - To check in `dev`: Facebook honours PKCE on web login, and Graph `v23.0` (const `facebookVersion`) still resolves. `INVITES` is a plain env var of provider subjects; it could move to Secret Manager.

## Open questions

- Real testers and their invitation method, for the cloud phase ([M2-00](00-decisions-and-prerequisites.md)).
