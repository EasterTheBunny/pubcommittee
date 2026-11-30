# AGENTS.md — test/acceptance/M2-26

Purpose: acceptance checks of walkthrough round 5 (design/tasks/m2/26-walkthrough-round-5.md): several stewards, the author's decision in the steward history, a confirmation popup on every moderator action.
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (source checks, the Go tests, then the browser specs, each skipped without its environment). Does not own: the specs (`app/tests/round5.spec.ts`, `app/tests/steward-history.spec.ts`) or the Go tests (`internal/writeapi/round5_test.go`, `internal/readapi/stewardhistory_test.go`).

## Rules
- The stack spec writes items as the seeded accounts and leaves them (unique words each run); it suspends the Facebook tester and lifts it again inside the test. Pages are read with the service worker blocked, because review pages are cached for `REVIEW_PAGE_MAX_AGE` seconds.
- Two stewards are the Google steward and the Facebook steward (two accounts, `steward-1` and `steward-2` in the log).

## Commands
- `GO=1 PLAYWRIGHT=1 FLOW_URL=<app on the stack> STUB_URL=<app on the stub> sh test/acceptance/M2-26/run.sh`

## Gotchas
- A moderator action asks first: the open button shows a popover, "Confirm" sends. A refused send (a missing required reason) leaves the popover open over the form; Escape dismisses it.
- A browser must reach the app and write-api as `localhost`; a Playwright container without a host port shares the stack container's network (`--network container:<name>`).
