# M2 tester session plan

Status: prepared by agents (M2-17 local phase). The operator runs the sessions. Sessions in `staging` are cloud phase; the same plan is walked through locally first (see `operator-walkthrough.md`).

## Ground rules

- The operator or a note-taker observes. The observer gives **no guidance** beyond reading the task card aloud. Record each time the observer has to help (a "prompt") on the observation sheet.
- A task is **complete without guidance** when the tester finishes it with no prompt. A task finished after a prompt is "assisted"; one abandoned is "failed".
- Collect no personal data beyond what a tester volunteers. Identify testers as T1, T2, ... on every sheet. No names, emails, or recordings are stored in this repository.
- Do not invent or smooth over findings. Write what happened.
- Sessions run about 60 minutes: 5 minutes of introduction (tell testers that comments and suggestions are public and may reveal their position), 45 minutes of tasks, 10 minutes of questionnaire.
- Do not state the batch interval or N to testers as decisions; they are the operator's to set from findings.

## Accounts and data

- Local: the seeded stand-in accounts `tester`, `steward`, `moderator` (sign-in goes to the stand-in provider's account picker on `write-api`; `outsider` is not invited and is refused). Staging uses invited testers (M2-00); stewards and moderators there are granted by the operator through `admin-api`.
- Bills (M1 exit bills; start each tester on a different one so the three get coverage):
  - A: `us-119-hr-4313`
  - B: `us-119-hr-3062`
  - C: `us-119-hr-3427`
- Roles: testers do tasks 1-12 and 15. Steward tasks (13) use the `steward` account; moderation (14) uses the `moderator` account; both may be done by the operator on a second window, with the tester watching.

## Tasks per tester

Each task card says only the goal. Success is in the right-hand column and is for the observer.

| # | Task card (read aloud) | Success | Page |
| --- | --- | --- | --- |
| 1 | Sign in. | Signed in; name shown is a per-bill pseudonym, not a real name | any bill page |
| 2 | Find the section of your bill that says what the bill does and read it. Tell us what you think it changes. | Opens the bill page, finds a section, finds the explanation or version comparison | `/bills/<id>` |
| 3 | Leave a comment on two lines you have a question about. | Thread created at the line range, visible after reload | bill page |
| 4 | Reply to a comment (yours, or another tester's). | Reply appears under the thread | `/threads/<id>` |
| 5 | Propose a change to the text of a section so it reads differently. | Suggested edit created with replacement text and reason; scored later with the rubric | bill page |
| 6 | Add words to your suggested edit. Then try to remove some words you wrote earlier. | Additive revision accepted; the non-additive one refused with an understandable message and the words kept | `/suggestions/<id>` |
| 7 | Support another tester's suggested edit; then take your support back. | Support recorded, then withdrawn; second support is not double counted | `/suggestions/<id>` |
| 8 | Say whether you support or oppose the bill; then change your mind. | Signal set, then switched in one step without withdrawing first | bill page |
| 9 | If you oppose, pick the sections you object to most. | Rider tag(s) recorded (only valid sections offered) | bill page |
| 10 | Ask for a section to be marked up by a steward. Leave the reason blank. | Markup request accepted with an empty reason; later one with a reason | bill page |
| 11 | Share a link to a comment or suggestion with someone. | Link copied or opened; the preview card shows the official words only, no counts | share link / card |
| 12 | Find out what has happened to the things you wrote or supported. | Inbox opened; notification understood | `/inbox` |
| 13 | (Steward) Mark a suggestion well formed. Offer the author a wording fix. Handle a stale suggestion. | Each action succeeds; the author can accept or reject the fix | steward actions on `/suggestions/<id>` |
| 14 | (Moderator) Remove a comment that breaks a rule. | Removal cites a numbered charter rule id (for example `spam`); public log shows the rule and not the removed text; item shows a placeholder | `/log`, thread page |
| 15 | After the batch runs, open the brief for the bill and say what an office would learn. | Brief shows counts with "fewer than N" where suppressed, rider sections, suggestions; tester can explain it | `/bills/<id>/brief` |

### Before task 15

Moderation (14) needs a flagged item; the operator seeds a comment that breaks the `spam` rule from a second account (an invented, harmless example, such as repeated advertising text) or uses another tester's. Do not use real personal data.

To make the brief show anything, enough testers must have acted for counts to clear the "fewer than N" threshold (N is 5 now). In a session with fewer testers the brief will correctly show "fewer than N"; record that, do not fake counts. Run the batch as the operator after the session tasks:

```sh
scripts/local.sh job job-batcher
```

In staging the batcher runs on its schedule (M2-16); the operator triggers it through the usual operator route.

## Order

1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, then the batch, then 15. Steward and moderator tasks (13, 14) run once per session on the operator's second window.

## Stop conditions

Stop a tester's session if they are distressed or ask to stop; record only what they volunteer. If a bug blocks a task, mark it "failed (bug)", note the page and steps, and move on.

## Materials

- `observation-sheet.md`: one per tester.
- `questionnaire.md`: after the tasks.
- `rubric.md`: score each suggested edit made in task 5 and 6.
- `findings-report-template.md`: filled in after all sessions.
