# AGENTS.md — test/acceptance/M2-20

Purpose: acceptance checks of the bill view, round 2 (design/tasks/m2/20-bill-view-round-2.md).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `run.sh` (source checks, then the browser specs, each skipped without its environment). Does not own: the specs (`app/tests/bill-view.spec.ts` on the stub, `bill-view-stack.spec.ts` on the local stack).

## Rules
- Writes nothing: the stack spec reads what the seed holds; items are written by M2-19's `write-flow.spec.ts`.

## Commands
- `PLAYWRIGHT=1 STUB_URL=<app on the stub> FLOW_URL=<app on the stack> sh test/acceptance/M2-20/run.sh`

## Gotchas
- The app writes relative addresses (`../../bills/...`); specs compare where a path ends.
