# AGENTS.md — test/acceptance/M2-19

Purpose: acceptance checks of the operator's walkthrough fixes (design/tasks/m2/19-walkthrough-fixes.md).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (HTTP part and the browser specs, each skipped without its environment), `check.mjs` (HTTP checks, using the helpers of `../M2-18/lib.mjs`), `gate.sh` (driver sourced by `scripts/local.sh test`), `e2e/playwright.config.ts`. Does not own: the specs (`app/tests/walkthrough.spec.ts`, `write-forms.spec.ts`, `write-flow.spec.ts`, `write-fetch.spec.ts`).

## Rules
- Writes only as the seeded accounts (tester, steward, moderator) and withdraws what it writes. It never suspends an account.
- `GATE_SUGGESTION_MAX_LINES` says what write-api runs with (`SUGGESTION_MAX_LINES`, default 3); the checks read the limit from `GET /v1/me`.

## Commands
- `scripts/local.sh up -d` then `scripts/local.sh test` (the M2-19 block runs after the M2 gate).
- By hand: `READ_API_URL=… WRITE_API_URL=… WEB_ORIGIN=… sh test/acceptance/M2-19/run.sh`; add `PLAYWRIGHT=1 STUB_URL=… FLOW_URL=…` for the browser specs.

## Gotchas
- A new sign-in rotates the account's anti-forgery token; `check.mjs` signs in again where it needs one.
- The copied `walkthrough.spec.ts` imports the rule ids from `./rules.ts` (the driver copies `app/src/lib/rules.ts` and rewrites the import).
