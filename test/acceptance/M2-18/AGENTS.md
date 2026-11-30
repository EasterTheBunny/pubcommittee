# AGENTS.md — test/acceptance/M2-18

Purpose: the M2 acceptance gate: every M2 exit criterion checked against the running `scripts/local.sh` stack, plus the hosted gate script for `staging` (cloud phase, never run by an agent).
Skills: `tool-compose-acceptance`, `tool-playwright`, `tool-docker`.
Owns: `gate.sh` (host driver, sourced by `scripts/local.sh test`), `run.sh` (one phase in the dev image), `check.mjs` and its phases (`write.mjs`, `read.mjs`, `batch.mjs`, `cleanup.mjs`, `hosted.mjs`, `lib.mjs`), `compose.yaml` (a second write-api with low limits), `e2e/`, `hosted.sh`, `EVIDENCE.md`. Does not own: the specs it reuses (`app/tests/write-flow.spec.ts`, `write-fetch.spec.ts`) or the per-task `M2-*/run.sh`.

## Rules
- Writes only as the stack's seeded accounts (tester, steward, moderator) and withdraws what it wrote (phase `cleanup`, run on any exit). It never suspends an account and never signs in as anyone else.
- No real push service: its device endpoint ends in `.invalid`. Push content is proved by `M2-09/run.sh` and the `job-notify --dry-run` report.
- Hosted mode takes origins from the environment (`<domain>` placeholders in docs); no real name, key, or cookie is committed. A 429 is waited out as `Retry-After` says.
- The window probe waits until the batcher's first tick of the window has passed (`BATCH_WINDOW_SECONDS`), so an add and a withdraw cannot straddle a batch.
- `EVIDENCE.md` maps every M2 exit criterion to a check and a result; update it when a check changes. Batch interval and N are recorded as configured, not as decided, until the operator decides.

## Commands
- `scripts/local.sh up -d` then `scripts/local.sh test` (add `--no-m2` to skip this gate). `LOCAL_BATCH_INTERVAL=2m` before `up -d` shortens the wait for the batch.
- One phase by hand: `docker compose -p <project> --profile acceptance run --rm --no-deps -e STATE_FILE=/state/m2.json ... acceptance sh test/acceptance/M2-18/run.sh write` (see `gate.sh` for every `-e`).

## Gotchas
- A new sign-in rotates the account's anti-forgery token: phases sign in again, the browser specs invalidate the HTTP phases' tokens.
- The browser container is on the host network (the stand-in redirects to `localhost:8082`); the specs are copied next to `e2e/playwright.config.ts` because `app/` is an ES module package that cannot see `NODE_PATH`.
- SvelteKit's hydration data in a page keeps `content_class` beside each record; `htmlMarkers` accepts user text there only when the nearest label is `user`.
- With only three seeded accounts no count reaches N=5: counts are "fewer than 5" everywhere, and the brief lists no suggested edit (its minimum is 25). The path with published numbers is covered by `M2-08` and `M2-11` and the stub spec `brief.spec.ts`.
