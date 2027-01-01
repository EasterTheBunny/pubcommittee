# AGENTS.md — test/acceptance/M2-24

Purpose: acceptance checks of the operator's walkthrough, round 4 (design/tasks/m2/24-walkthrough-round-4.md).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (source checks, the Go tests, then the browser specs, each skipped without its environment). Does not own: the specs (`app/tests/round4.spec.ts`, `counts.spec.ts`) or the Go tests (`internal/writeapi/round4_test.go` and the updated `review_test.go`, `walkthrough_test.go`, `round3_*_test.go`).

## Rules
- The specs write items as the seeded accounts and leave them (unique words each run) and read pages with the service worker blocked, because review pages are cached for `REVIEW_PAGE_MAX_AGE` seconds.
- Owner and moderator controls never render without scripts; the specs reach write-api's own pages (`/account/items`, `/account/moderation`, `/account/signals`) for the no-script paths.

## Commands
- `GO=1 PLAYWRIGHT=1 FLOW_URL=<app on the stack> STUB_URL=<app on the stub> sh test/acceptance/M2-24/run.sh`

## Gotchas
- Lines 14 to 18 of `us-119-hr-4313` section `s3` are used for the exact-lines test; the limit is 3, so 14-18 is refused.
- The counts spec needs `app/tests/stub-api.mjs` (it serves `/v1/snapshots/bills/` for `us-119-hr-1` above N and `us-119-hr-3` below N).
