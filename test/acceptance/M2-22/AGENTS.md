# AGENTS.md — test/acceptance/M2-22

Purpose: acceptance checks of the operator's walkthrough, round 3 (design/tasks/m2/22-walkthrough-round-3.md).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (source checks, the Go tests of the rules in write-api, then the browser specs, each skipped without its environment). Does not own: the specs (`app/tests/round3.spec.ts`, one test per decision, on the local stack) or the Go tests (`internal/writeapi/round3_*_test.go`).

## Rules
- Writes items as the seeded accounts and leaves them: the specs write unique words each run (`run` suffix) and read the pages with the service worker blocked, because the bill page may be cached for the review page age (`Cache-Control: public, max-age=<REVIEW_PAGE_MAX_AGE>`, default 20; was 60) and the service worker serves it from that cache.

## Commands
- `GO=1 PLAYWRIGHT=1 FLOW_URL=<app on the stack> STUB_URL=<app on the stub> sh test/acceptance/M2-22/run.sh`

## Gotchas
- Section `s3` of `us-119-hr-4313` starts at line 3; line 6 has line 7 nested under it, and lines 13 to 17 sit inside the block of line 12 (override with `FLOW_FROM`, `FLOW_TO`, `FLOW_NESTED_LINE`).
