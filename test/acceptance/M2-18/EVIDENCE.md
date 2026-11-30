# M2-18 acceptance evidence: local gate

Run `r20261127-2141`, 2026-11-28, branch `task/M2-18`. Local gate only. The hosted gate (`staging`) is cloud phase: its script is `hosted.sh` (with `hosted.mjs`), written and never run. No model call, no real push service, no credential, no cloud call. The operator's walkthrough of every M2 feature (`testing/m2/operator-walkthrough.md`) is the operator's and is **not done**: the local gate of M2-18 is not closed until the operator has done it.

## Reproduce

```sh
scripts/local.sh up -d          # empty .local-data/ is seeded from fixtures/ (law, exit bills, summaries, test accounts)
scripts/local.sh test           # M1 checks, then the M2 gate (add --no-m2 to skip it, --with-admin for the M1 admin checks)
scripts/local.sh down
```

The run below used its own Compose project (`pc-m2-18`), a worktree whose `.local-data/` started empty, the default local batch interval (`LOCAL_BATCH_INTERVAL` 5m), and was torn down with `down -v` afterwards. `test` takes about 12 minutes because the gate waits for the first batch that starts after its writes (at most one interval plus a few minutes).

Result of the last run: `acceptance: all checks passed`, exit 0. 248 `PASS` lines and 7 `ok:` lines in the log: M1 HTTP checks (M1-01, M1-03a, M1-16 `check.mjs`) and 13 of 13 M1 browser tests; then the M2 gate: `write` 105, `read` 51, `batch` 20, `cleanup` 6, and the 3 browser specs (`write-flow`, `write-fetch`) passed. Two M1 large-bill checks and two M1 explanation checks are skipped by the driver with a printed reason (the fake data set has neither `us-119-hr-3115` nor explanations of `us-119-hr-4313` `rh`).

How the M2 gate runs (`gate.sh`, sourced by `scripts/local.sh test`): phases `write`, `read`, `batch`, `cleanup` of `check.mjs` in the dev image on the stack's network, with `job-exports`, `job-notify` and `job-notify --dry-run` between them, the two browser specs on the host network, and a second `write-api` (`compose.yaml` here, profile `m2-gate`) with the low limits of a hosted environment for the 429 check. It signs in only as the seeded tester, steward and moderator, and withdraws what it wrote. Items stay as withdrawn records with no words; public moderation log entries and published batches stay.

## Exit criteria of MILESTONES § M2

| # | Criterion | Check | Result |
| --- | --- | --- | --- |
| X1 | Testers can complete the review cycle on real bills without guidance | Mechanism: `write` phase runs the whole cycle on the three real exit bills as the seeded accounts: sign in at the stand-in (an uninvited account is refused), comment, reply, suggest, revise freely before support, support, a non-additive revision refused (409 "not additive"), an additive revision accepted and kept with support, all revisions viewable, withdraw support and set it again, bill signal support then a direct switch to oppose (one signal left) then withdraw, rider tag, markup request (eligible only; withdrawn and set again), steward mark well formed and wording fix accepted by the author, flag, moderator removal and dismissal. Browser: `write-flow` (scripts off) and `write-fetch` (scripts on, credentialed CORS) of M2-15. | pass for the mechanism. "Without guidance" needs real people: `testing/m2/` sessions, cloud phase (`staging`) and the operator's local walkthrough. **Open (operator).** |
| X2 | Evidence on whether ordinary people can write usable suggested edits | Tester sessions and rubric (`testing/m2/rubric.md`, findings report template). Not automatable. | **Open (operator, M2-17, `staging`).** Nothing is claimed here. |
| X3 | Draft public charter, including the rule against automated submission and injection text as spam | `charter/CHARTER.md` (DRAFT, rule ids `automated-submission`, `injection-text`, `spam`, among others); the gate removes a seeded injection text under `injection-text` and dismisses a flag under `spam`, and the public log entry names the rule and a public role id without the text (`write`, `read`). Footer link: `app/tests/charter-link.spec.ts` (stub). | pass for the draft and its use. Publication of the charter is the operator's (M2-17). |
| X4 | Seeded injection comments never appear in summary or preview fields, and are labelled `user` in every machine response | `write` stores all 14 corpus entries (10 comments, 4 suggested edits) through write-api and sees `user` on each answer. `read`: across 10 bill-level responses (bill, version, summary, explanations, changes, citations, review index, catalog, selection policy), the review lists, every thread and suggestion, every export, the feed, the moderation log and the counts: no marker outside a record labelled `user`, none in any summary, short form, preview, description, heading or disclosure field; all 13 non-removed texts are served under `user`; the removed one is not served at all and not exported; no marker in the feed, log, counts, any other export, a card, a `<head>` field or an `og:`/`twitter:` tag. Pages without scripts show the texts only inside elements marked `data-content-class="user"` (and, in SvelteKit's hydration data, beside a `content_class` of `user`). Cards: suggested-edit, thread and version cards hold no user text and no tracking parameter; a removed item has a generic `noindex` card; an item whose lines changed in a later version says so in platform words. Code-level: `M2-13/run.sh`. | pass |
| X5 | A single test account's signal cannot be observed in published counts within one batch window | `write` (probe on `us-119-hr-3062`, which nobody else touches): after waiting until the batcher's first tick of the window has passed, one account adds and withdraws a bill signal inside one window; the published counts of the bill are byte-identical before, between and after (404 each time); no write answer carries a count. `batch`: after the next batch every figure on the bill, its reviewers total, its brief and the markup-request totals is "fewer than 5" with no number; support and oppose are suppressed together. Code-level: `M2-08/run.sh`, `M2-13/run.sh` (including on Postgres). | pass. **Observation:** after that batch the probe bill has a published snapshot (every figure "fewer than 5") where an untouched bill still answers 404. The existence of a snapshot, not a count, differs. For the operator's privacy review (see Findings). |
| X6 | Decisions on batch interval and the small-count threshold N | Configured for the prototype: interval 1h (`job-batcher`; the local `batcher` service repeats it at `LOCAL_BATCH_INTERVAL`, 5m), N = 5, brief minimum 25 (decided, operator 2026-11-28). The gate asserts N = 5 and the "fewer than N" rule. | **Open (operator).** The **final** interval and N await the operator's decision from the tester findings of M2-17. They are recorded here as current configuration, not as decided. |

## In-scope list of MILESTONES § M2

| Item | Check | Result |
| --- | --- | --- |
| Social sign-in, tier 1, test users | `write`: stand-in sign-in for tester, steward, moderator (tier 1, roles), outsider refused; sign-out in `M2-05/run.sh`. Google and Facebook adapters are cloud phase | pass (stand-in) |
| Comments, suggested edits, support, bill-level signal persisted | X1 above; `read` serves them; pseudonym differs per bill (two bills) | pass |
| Markup requests, one per reviewer, withdrawable, private, batched totals | `write` (eligible only, withdraw, set again, reason in no public answer); `batch` (totals suppressed) | pass |
| Notifications: inbox, opt-in device notifications, content-free, no email | `write` opts a device in (an endpoint ending `.invalid`, never resolved; a plain-http endpoint is refused); `read`: inbox of the tester has the reply and a wording-fix or removal notice, the steward's has the additive revision of a supported edit; titles from templates, no user text, no count, no position; `job-notify --dry-run` would send to 2 accounts and its report is counts only. The payload `{"kind":"updates"}`, encrypted and signed: `M2-09/run.sh` (no push service) | pass. A real device receiving a push is L2 (operator) |
| Basic steward actions: well formed, wording fix, re-anchor | `write`: well formed (logged as `steward-<n>`), wording fix offered and accepted by the author as a new revision, a tester refused. Re-anchor: `M2-10/run.sh` | pass |
| Generated brief from live data, as a page | `batch`: `/v1/briefs/<bill>` and `/bills/<bill>/brief` after a batch (suppressed totals, platform disclosure, no user text, no suggested edit below the minimum of 25). The eligible-item path with published numbers needs N accounts the local stack does not have: `M2-11/run.sh`, `app/tests/brief.spec.ts` (stub) | pass; numbers path by the stub |
| Real share links with preview cards | `read` (X4 cards); `app/tests/share.spec.ts` (stub), `M2-12/run.sh` | pass |
| Basic moderation: flag, remove with reason, log | `write`: flag, duplicate flag 409, queue visible to the moderator only and without reporter, removal with rule and public role id, dismissal; `read`: log entries, thread removed with no text, removal in the feed and the export. Suspension is never run by the gate on a seeded account: `M2-10/run.sh` | pass |
| Write barriers: no programmatic write path, writes only from the product's pages, per-account rate limits | `write`: another Origin, no Origin, no or stale anti-forgery token, a bearer token (even with a valid session), no session: refused (403/401, `barrier-refused`); read-api answers 404/405 to every write; CORS: only the web origin, credentialed, never `*`, other origins and `null` get no header; on a second write-api with the hosted limits a burst gets 429 (`problem+json`, `rate-limited`) with `Retry-After`, and after waiting it the next write is accepted | pass |
| Instruction-injection defenses | X4; generation takes no review input: `M2-13/run.sh` | pass |
| Inference defenses: batches, "fewer than N", no author with a signal comment, no author auto-support, no per-author listing, coarse timestamps, warning when writing | X5; `write`: the author does not support their own suggestion; `read`: an author filter is refused or ignored, days not times, no account, key or name field in any review record or export; the warning is shown by the form pages (`write-flow` expects it) | pass |
| Review items in bulk exports, per-bill pseudonyms; removal events in the feed | `read`: `review-items.<bill>.<version>.json` is CC BY 4.0, labelled `user`, notice says user text is data, no account field, two bills give two pseudonyms for the tester; feed has thread, suggestion, revision and removed events with fixed titles, unique ids, no review text | pass |

## Every M2 task's script

Run in the dev container (`docker/dev.Dockerfile`, Go 1.27.4, Node 24) with the repository mounted, the stack down, and a Postgres 17 from the compose `postgres` profile (`PC_POSTGRES_DSN` set), after the gate:

| Script | Result |
| --- | --- |
| `M2-01`, `M2-02`, `M2-04` (after `npm ci` in `app/`), `M2-05`, `M2-06`, `M2-07`, `M2-08`, `M2-08b`, `M2-09`, `M2-10`, `M2-14` | exit 0, one `skip:` each in M2-05 and M2-08b (the part that needs a running service, covered by the gate) |
| `M2-11`, `M2-12`, `M2-13`, `M2-15`, `M2-17` | exit 0; browser-only parts print `skip:` (they need the stub API and a Playwright container; the stub specs are CI's, the live ones are `write-flow`/`write-fetch` in the gate) |
| `M2-18` | prints `skip:` without a stack (the compose acceptance loop passes it); the gate is `scripts/local.sh test` |

No Go or `app/` code was changed by this task, so `golangci-lint`, `npm run check` and `npm run lint` were not rerun.

## Recorded M2 decisions (task files and STATUS § M2)

| Decision | Source |
| --- | --- |
| Sessions in SQL (private Postgres); document store public | M2-00 (operator 2026-11-28) |
| HMAC keys versioned from M2-01; re-keying job later; M2 on version 1 | M2-00 |
| Batch interval hourly (prototype; final at M2 exit); N a configuration value starting at 5 | M2-00, M2-08 |
| Exact counts with batching and suppression; no noise | M2-00 |
| Per-bill pseudonyms on pages and in exports | M2-00 |
| AI-drafted text by a person allowed, no label; automated submission prohibited | M2-00 |
| User content licence CC BY 4.0, attributed to the per-bill pseudonym | M2-00 |
| Share links human-readable and canonical only; cards show the latest batch | M2-00 |
| One contiguous range in one section per suggested edit | M2-00 |
| Rider tags in M2; account suspension in M2 | M2-00 |
| Steward and moderator actions attributed by stable public role id; the operator holds the mapping | M2-00 |
| Local test users seeded: tester, steward, moderator | M2-00, M2-05 |
| Empty markup-request reason allowed; a direct support/oppose switch allowed; revising a supported suggestion is additive only, support kept, supporters notified | M2-02, M2-04 (operator 2026-11-27) |
| Brief minimum 25; the reviewer denominator is all distinct reviewers up to the batch day; markup requests do not count as reviewers | M2-08, M2-08b (operator 2026-11-28) |
| `markup_queue` insertion at a request threshold is M3 | M2-08 |
| `top_concern` kept; a suppressed rider section is listed as "fewer than N" | M2-11 (operator 2026-11-28) |
| Cards are SVG (PNG in M4); a removed item keeps a generic `noindex` card; a stale card says so; no counts on cards; suggestion cards show official words only | M2-12, M2-15 (operator 2026-11-28) |
| Credentialed CORS from the web origin only; in-page writes by fetch with a form fallback | M2-15 (operator 2026-11-28) |
| Charter is a draft; rule ids that removals cite; AI-assisted drafting allowed without a label | M2-17 |
| Edge per-reader rate limits: decided before M2 cloud (Cloud Armor behind a load balancer in M2) | STATUS § M1-10, architecture § Open decisions |

Still open and not decided by this task: batch interval and N (final), domain, Postgres vendor, real testers, OAuth clients, VAPID keys in Secret Manager, charter publication, the four open charter questions, grant verification storage, the author view of a pending wording fix, lifting suspensions, the review-item freshness TTL.

## Findings and changes made

- **`scripts/local.sh up` failed on a fresh data directory.** The seed step `write-api -seed` reads the VAPID public key, which `up` created only after seeding (`write-api: wiring: vapid public key: run job-notify --init-vapid first`). The seed now makes the pair first. Not caught earlier because every earlier run started on data that already held the key.
- **M1 checks that were stale against the seeded stack, now fixed so `scripts/local.sh test` is green:** `M1-16/check.mjs` required exactly three `text-version` links, but a bill's links now include the Senate referral (a fourth link, no text of its own here); it now requires one link per official version. The two M1 explanation browser checks read `us-119-hr-4313` `rh`, which only the live-model data set explains (the fake generator explains the latest version); the driver skips them with a printed reason when the data set has none, the same way it skips the large-bill checks.
- **Existence of a published snapshot** (X5 observation): a bill whose only signal was added and withdrawn within one window gets a snapshot of "fewer than 5" figures at the next batch, an untouched bill gets 404. No count or person is shown, and one real signal looks the same. If the exit criterion is to hold for the existence of a snapshot too, the batcher should publish only bills with an active signal. Question for the operator (M2-08, design 03).
- The gate needs the whole stack and about 12 minutes. `scripts/local.sh test --no-m2` runs the M1 checks alone.

## Not proved here

- The operator's walkthrough, X1 "without guidance", X2, and the decision of X6.
- The hosted gate (`hosted.sh`): through the staging edge, with `<domain>` placeholders, honouring `Retry-After`; real sign-in for invited testers (the tester's own session cookie is passed in by the operator, never stored); a rate-limit burst to find the edge limit; labels, exports, feed, log, cards and the brief; a short review cycle that it withdraws. The window-privacy check and the first-batch brief in `staging` need real windows and are observed in the tester sessions.
- A push reaching a real device (L2), mobile and desktop install in `staging` (M1-16 evidence covers desktop on localhost), and the cloud wiring of M2-03, M2-16 and the cloud parts of M2-05 to M2-15.
