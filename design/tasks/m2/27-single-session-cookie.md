# M2-27 — One `__session` Cookie for write-api

**Phase:** local, then checked in the cloud phase. Follow-up to [M2-05](05-write-api-sign-in-sessions.md), from the M2-16 plan (operator, 2026-11-29).

## Goal

`write-api` works behind Firebase Hosting, which forwards only a cookie named `__session` to Cloud Run and drops every other cookie.

## Read first

- [architecture § Sessions](../../../architecture/README.md#sessions) and [§ Sign-in](../../../architecture/README.md#sign-in)
- [M2-05](05-write-api-sign-in-sessions.md), "Decisions recorded", and its cloud-phase follow-up (`task/M2-05-cloud`)

## Decisions (operator, 2026-11-29)

1. `write-api` sets exactly one cookie, `__session`: `HttpOnly`, `Secure` (except `COOKIE_INSECURE` locally), `SameSite=Lax`, host-only, path `/`.
2. Sign-in state (provider, `state`, nonce, PKCE verifier, return address) moves server side, in private Postgres with a short expiry (for example 10 minutes), keyed by a random value carried in `__session` while sign-in is in flight. The callback checks that the `state` parameter matches the record bound to this browser's cookie, so a sign-in started in one browser cannot finish in another. Any instance can still finish a sign-in.
3. Starting a sign-in while signed in keeps the old session revocable: the server-side sign-in record names it, and a completed sign-in revokes it as today.

## Requirements

- No other cookie name anywhere in `write-api` (a test fails on any `Set-Cookie` that is not `__session`).
- The stand-in provider, the M2-05, M2-15, M2-18, M2-19 and M2-23 gates, and `scripts/local.sh test` still pass.
- Expired sign-in records are deleted (on use, and by a periodic sweep or at sign-in).
- Strict lint on all four build tags; migrations through `adapters/postgres`.

## Acceptance criteria

- Locally, sign-in, sign-out, and every write work with only `__session` set; a callback with a `state` from another browser's sign-in is refused.
- **Cloud phase:** behind the Firebase Hosting site for `account.dev.<domain>`, Google and Facebook sign-in complete and writes succeed.

## Decisions recorded (M2-27 local run)

- Local criteria pass (merged 701681e). Rechecked by the orchestrator: lint 0 on 4 tags, race tests with Postgres, all M2 acceptance, app checks, browser specs on the stub (same 18 need fixture data) and on fixture data (40 pass). Every `write-api` test fails on a `Set-Cookie` other than `__session`.
- Port `write.SignIns` (Create, Take, DeleteExpired) on `write.PrivatePorts`, in `memwrite` and `postgres` (migration 0005 `sign_ins`), with a conformance suite. `write.NewServer` requires it.
- The row holds the previous session only as its hash; `Sessions.DeleteByHash` revokes it on completion (orchestrator follow-up). A test scans every table for the raw session id and the sign-in key (none).
- A callback whose cookie has no sign-in record leaves the cookie alone; a mismatch on a real record consumes the record and clears the cookie. Starting twice carries the old session hash over.
- Still open (cloud phase): sign-in behind the Firebase Hosting site for `account.dev.<domain>`; the rewrite must forward `__session`.

