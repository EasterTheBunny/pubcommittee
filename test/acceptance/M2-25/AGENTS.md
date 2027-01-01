# AGENTS.md — test/acceptance/M2-25

Purpose: acceptance checks of steward history and steward notes on suggested edits (design/tasks/m2/25-steward-history-and-notes.md).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (source checks, the Go tests, then the browser spec, each skipped without its environment). Does not own: the spec (`app/tests/steward-history.spec.ts`) or the Go tests (`internal/writeapi/stewardnote_test.go`, `internal/readapi/stewardhistory_test.go`, the log cases in `internal/data/conformance/docs.go`).

## Rules
- The stack specs write items as the seeded accounts and leave them (unique words each run); pages are read with the service worker blocked, because review pages are cached for `REVIEW_PAGE_MAX_AGE` seconds.
- The inbox test needs the feed events of `job-notify`: run `scripts/local.sh job job-notify`, then set `INBOX_AFTER_JOB=1`.

## Commands
- `GO=1 PLAYWRIGHT=1 FLOW_URL=<app on the stack> STUB_URL=<app on the stub> sh test/acceptance/M2-25/run.sh`

## Gotchas
- A browser must reach the app and write-api as `localhost` (Secure cookies; `.dev` names are HTTPS-only); a Playwright container without a host port shares the stack container's network (`--network container:<name>`).
- Sign-in lands on write-api first; wait for the app's origin before the first fetch to write-api, or the Origin barrier refuses it.
