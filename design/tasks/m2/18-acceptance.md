# M2-18 — M2 Acceptance

**Phase:** local gate (closes the local phase), then hosted gate in `staging` (closes the cloud phase).

## Goal

Every M2 exit criterion is proved, first on a local machine with the stand-in identity provider, then in `staging` with real sign-in for invited testers.

## Read first

- [MILESTONES § M2](../../MILESTONES.md#m2--interactive-prototype)
- M1-16 (`test/acceptance/M1-16/`, local and hosted gates) as the pattern

## Scope

**In**
- `test/acceptance/M2-18/`: checks against the `scripts/local.sh` stack (app, `read-api`, `write-api`, `admin-api`, Postgres, jobs) for the review cycle, write barriers, injection labelling, batch-window privacy, notifications, moderation log, exports and feed.
- `scripts/local.sh test` runs them against a running local stack.
- Hosted gate script against `staging` through the edge, honouring `Retry-After`.
- Evidence file mapping each exit criterion to its check, and the recorded M2 decisions.

## Acceptance criteria

- **Local gate:** every automated check passes on the local stack, and the operator has used every M2 feature on `scripts/local.sh up` with the seeded accounts. The cloud phase starts only after this.
- **Hosted gate:** the same checks pass in `staging`; the tester findings and charter from [M2-17](17-testers-and-charter.md) are linked.
- Batch interval and N recorded as decided.

## Decisions recorded (M2-18 local run)

- The local gate passes on a fresh stack (merged c1a68f9): `scripts/local.sh up -d`, then `scripts/local.sh test`, 248 checks, about 12 minutes; evidence in `test/acceptance/M2-18/EVIDENCE.md`. The operator's walkthrough is still open, so the local gate is not closed.
- `scripts/local.sh test` now runs the M2 gate after the M1 checks (`--no-m2` skips it). The gate writes review items as the seeded test accounts and withdraws them, adds public moderation log entries and published batches, runs `job-exports` and `job-notify`, never suspends an account, and uses a fake push endpoint ending in `.invalid`. A second `write-api` with low limits (`test/acceptance/M2-18/compose.yaml`, profile `m2-gate`) carries the 429 check.
- Fixes on the way: `scripts/local.sh` seeding now makes the VAPID pair first (a fresh `.local-data` failed before); M1-16 `check.mjs` requires one text-version link per official version instead of exactly three (a referral adds one); the two M1 explanation browser checks are skipped, with a printed reason, unless the data set explains `us-119-hr-4313` rh (`scripts/local.sh data live`).
- With three seeded accounts no count reaches N = 5, so the local brief lists no suggestion; the published-numbers path is covered by M2-08, M2-11 and `brief.spec.ts`.
- Hosted gate: `test/acceptance/M2-18/hosted.sh` and `hosted.mjs`, through the edge with `<domain>` placeholders, waiting out every 429; not run (cloud phase). A tester's session cookie is passed through the environment, never committed.
- Open for the operator: the final batch interval and N (from M2-17 findings); whether a bill whose only signal was added and withdrawn in one window may still have a published snapshot (all figures "fewer than N") while an untouched bill answers 404.

## Open questions

- None of its own; it reports any criterion that cannot be proved.
