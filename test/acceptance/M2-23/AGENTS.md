# AGENTS.md — test/acceptance/M2-23

Purpose: acceptance checks of reason tags and rider picks on the Oppose (design/tasks/m2/23-oppose-reasons-and-riders.md).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (source checks, the Go tests, the stack checks, the browser specs, each skipped without its environment) and `check.mjs` (HTTP checks, using the helpers of `../M2-18/lib.mjs`). Does not own: the specs (`app/tests/oppose-reasons.spec.ts`, `brief.spec.ts`) or the Go tests (`internal/writeapi/opposetags*_test.go`, `opposeform_test.go`, `internal/batcher`, `internal/readapi/brief_test.go`).

## Rules
- Writes only as the seeded accounts (tester, steward, moderator) and withdraws what it writes; the browser specs use one account per describe (tester with scripts, steward without) and run with `--workers=1`, so no two tests share a signal.
- `check.mjs` runs the batcher through `BATCH_CMD` with `BATCH_THRESHOLD` set per run and `--window` after the latest published batch, because a batch is never written behind one that exists; a rerun on the same data starts after it.

## Commands
- `scripts/local.sh test` runs `gate.sh` (`m223_gate`) after the M2-19 checks: `run.sh` with the stack URLs (no `GO`, no `BATCH_CMD`), then `oppose-reasons.spec.ts` (desktop and phone) and `review-cache.spec.ts` through `e2e/playwright.config.ts`. It never runs the batcher, so it publishes no N=1 or N=2 snapshot into the operator's data.
- `GO=1 READ_API_URL=… WRITE_API_URL=… APP_URL=… WEB_ORIGIN=… BATCH_CMD=… PLAYWRIGHT=1 FLOW_URL=… STUB_URL=… sh test/acceptance/M2-23/run.sh`

## Gotchas
- With the batcher at N=1 a reason is published with a share of the oppose count, which is itself suppressed when the bill's support is below N (the pair is suppressed together, M2-08): the check keeps one supporter so the N=2 batch reads "fewer than 2".
- The sections offered are those of the latest version of the bill (`us-119-hr-4313` has `s1` to `s4`), though the specs open an older version.
