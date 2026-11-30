# Operator walkthrough (local acceptance)

For the M2-17 local-phase criterion. You follow the steps on `scripts/local.sh up` with the seeded accounts. Record every problem in the issues table at the end; fix it or leave it recorded. Agents do not run this.

Setup:

```sh
scripts/local.sh build
scripts/local.sh up -d        # or `up` in a terminal and use another for commands
```

Web app http://localhost:3000. Sign-in opens the stand-in provider's account picker on `write-api` (http://localhost:8082). Accounts: Tester, Steward, Moderator (invited); Outsider is not invited. Use one browser profile per account, or sign out between. Bills: `us-119-hr-4313`, `us-119-hr-3062`, `us-119-hr-3427`. To start over: `scripts/local.sh down`, delete `.local-data/`, `up` again.

Check each line; write the result (ok / issue id) in the last column.

| Step | Do (page or command) | Check | Result |
| --- | --- | --- | --- |
| 1 | `scripts/local.sh up -d` | Command returns once every service is healthy. | pass |
| 2 | Open `/` and `/catalog` | Pages render; the footer links the charter (step 3). | pass |
| 3 | Footer link "charter" | Opens `charter/CHARTER.md` in the repository; the page is marked DRAFT; moderation rule ids are shown. | pass |
| 4 | Sign in as Outsider | Refused with a clear message; no account created. | pass |
| 5 | Sign in as Tester (Google option, then again with Facebook option) | Signed in; header shows a name; nothing real is requested from a provider. | pass |
| 6 | `/bills/us-119-hr-4313`: read a section and its explanation | Text, labelled explanation, version history load; with scripts off the same content appears. | pass |
| 7 | Comment on two lines (select range, "Comment") | Thread is listed beside the text (not drawn in the bill text); the notice says comments are public; canonical thread page `/threads/<id>` works. | pass |
| 8 | Reply on the thread | Reply appears. Withdraw it: placeholder shows. | pass |
| 9 | Select up to 3 lines, "Suggest an edit" (no section-level button) | More than 3 lines is blocked with a message; `/suggestions/<id>` shows replacement text and the official words; the bill view links the suggestion at its lines; no count shown before a batch. Comment on the suggestion: it shows on `/suggestions/<id>` and its thread page, not in the bill view. | pass |
| 10 | Sign in as a second account (Steward, either option) and support the suggestion; support again; withdraw; support again | One support only; second is a no-op; withdrawal works; the Support button shows selected. | pass |
| 11 | As the author, revise: add words; then remove words (after step 10, so the suggestion has support) | Additive accepted; non-additive refused (409 message), your words kept. | tested again; see round 4 for detail |
| 12 | Bill signal: Support, then switch to Oppose | Switch in one step; no withdrawal needed; the active button shows selected and the result shows next to it. | pass |
| 13 | Oppose the bill: choose reasons, then "Unrelated riders", then sections (M2-23) | Only sections of the latest version offered; saved in one step; switching to Support or withdrawing clears reasons and sections; with scripts off the form page does the same. | pass as written. the section itself has no detail on being flagged as an unrelated rider like the demo does. is this because the feature doesnt exist or because there is a threshold to meet before it shows? |
| 14 | Markup request with an empty reason; then again with a reason; withdraw | All accepted; reason kept or cleared as entered; the request shows selected and "Withdraw request" is on the page. | pass |
| 15 | Share link on a comment and on a suggestion; open `/threads/<id>` and the card URL | Card shows official words only and no counts; a removed or withdrawn item shows "not available". | pass. withdrawn not tested |
| 16 | `/inbox` (as the author after support, steward action, or a removal) | Notification present; opening marks it read; no position detail. | fail. support and removal show. steward action does not. |
| 17 | As Steward on a suggestion page: mark well formed; offer a wording fix | Actions succeed; as the author, accept or reject the fix. | pass. action appears to succeed but no evidence shows after the initial notice |
| 18 | As Steward: a suggestion on changed lines (stale) | Re-anchor or flag changed works; stale card says so. | As a steward, I offered a wording fix, but nothing shows in the suggested edit view. I did see a notice that the action was logged in the public log so the save appears to have happened. As the user that created the edit, I cannot see the wording fix in the suggested edit view nor information about it in the private user log. fail. update: the link in the user account to the suggested edit is a 404 |
| 19 | As Tester: flag a comment | Rule is chosen from the charter's rule ids; flag accepted; no one sees who flagged; the author sees no Flag button. | pass |
| 20 | As Moderator: remove the flagged comment with rule `spam` (or another charter id) | Placeholder shows the rule; `/log` has the entry with the rule and role id, not the words; card is "not available". | partial pass. as a moderator, the moderator queue should have links to the flagged comments. queue items remain `open` even after action taken. dismiss is unavailable, but shows a notice which indicates that may be part of a later milestone. removing flagged content passes |
| 21 | Try a made-up rule such as `Bad Rule` (form page with scripts off, or the API) | Refused (id must match `^[a-z0-9][a-z0-9-]*$`, 64 characters max). | |
| 22 | Suspend an author as Moderator; then the author tries to sign in or write | Logged with reason; the suspended account cannot sign in or write. | pass |
| 23 | As Tester without a role: open a steward or moderator form URL | Refused. | |
| 24 | `scripts/local.sh job job-batcher` | Exits 0; counts published. | pass |
| 25 | `/bills/us-119-hr-4313/brief` | Counts with "fewer than N" where under 5; rider sections; the brief minimum of 25 not reached by a local run so no suggestion is listed unless seeded; disclosure text present. | pass |
| 26 | Same page with scripts disabled | Complete. | pass |
| 27 | Repeat 6-16 on `us-119-hr-3062` and `us-119-hr-3427` | Same behavior. | pass |
| 28 | `scripts/local.sh test` | Passes. | pass |
| 29 | `scripts/local.sh down` | Stack removed. | pass |

Local-phase note: the local brief uses the local batch loop and the real thresholds (N = 5, brief minimum 25), so a single operator will see "fewer than N". Do not fake counts; record what you see.

## Issues

| Id | Step | What happened | Severity | Fixed / recorded |
| --- | --- | --- | --- | --- |
| W1 | 9 | Section-level suggestions read like comments | design | Changed in M2-19: line selection only, at most `SUGGESTION_MAX_LINES` (3, provisional; M2-17 sets it), shown in line; stewards exempt with a phone warning |
| W2 | 10 | Steward refused with 403 on the Facebook option | high | Fixed in M2-19: seeded roles invited on both options |
| W3 | 11 | Removing words allowed | none | Rule applies once supported (design 03); walkthrough steps reordered |
| W4 | 12 | Signal feedback only at the page top | medium | Fixed in M2-19: pressed, busy, selected states and result at the control |
| W5 | 14 | No way to withdraw a markup request | high | Fixed in M2-19 |
| W6 | 19 | Rule id was free text with no list | high | Fixed in M2-19: charter rule select on flag, remove, suspend |
| W7 | notes | Every control shown to everyone | medium | Fixed in M2-19 with scripts (ownership call, roles); without scripts the form page refuses |
| W8 | notes | Public feedback on suggested edits | design | Added in M2-19: each suggested edit has its own comment thread, not shown in the bill view |

### Free-Form Notes

**Round 1**

Buttons show for everyone, even the owner on comments and other inputs. For comments, `flag` should only show for non-owner, `withdraw` should only show for owner, `remove` should only show for moderator.

I made a mistake about `support` and `withdraw`. The only feedback is at the top of the page and it cannot be seen when scrolled off-screen. Make button click feedback use button animation and css state (active/inactive). No javascript needed.

Suggested edits should allow feedback such as comments to the general public. Stewards should use structured feedback as they have legal domain knowledge. Is it in the design that only stewards can provide suggested edit feedback?

No steward actions were tested since the steward login is blocked. No moderator features were tested since flagging was not functional.

---

**Round 2**

Lets reference back to the demo because there is significant deviation from that M2 implementations. In the demo, suggestions themselves are not in-line, but an anchor shows how many suggestions and comments exist in a section. Clicking that link opens a suggestions page that lists suggestions and puts the suggested text side-by-side with the original. I like the suggestions page for suggestions relating to a single section, but I also want to be able to link directly to a single suggestion that shows its entire comment thread. The page with multiple suggestions should have comments hidden and multi-line suggestions should be collapsed to a common size.

I like the way comments are done in the demo bill text, in-line, but long chains can clutter the bill text. Do this as the demo does and make a follow-up task to find a way to collapse comment chains.

Rework the header to be like the demo. The version selection is a drop-down. The bill-level signal is in the header. The name of the bill is clearly the title in the header. "In review because", the bill reference detail (house/senate/number), status, and topic all can apply just like the demo. The sharing in the demo also flows better, so fill in that with the share details in the current M2 build. The biggest difference is the demo summary is very short, but the dev summary is very long. Make this text take up the same space on initial load as the demo with a "see more" button that expands the summary container. "What changed" can be a button next to the version that shows if changes exist and open a container below the version selection that explains what changed.

---

**Round 3**

When creating a new comment chain on a bill, don't redirect to the new comment thread. Immediately show the comment in-line. The exception will be no-script. When scripts are not active, redirect to the new comment thread.

Withdrawn comments are a way to intentionally pollute the UI. If no responses exist for a withdrawn comment, hide the thread.

For bill 4313, when I select lines 13-17, the final comment lines are 13-25 because the comment span defaults to a block. Can the line selection be explicit even when the lines span a partial block?

For the single line view (direct link), move the share button to the top above the bill text block and float right of the section and line details.

For the suggested edit view, move the share button to the top the same as the single line view.

When creating a new replacement edit, pre-fill the replacement words with the actual lines to replace. This will help a user edit instead of creating from nothing.

In the suggested edit view after supporting the suggested edit, the withdraw support button is also selected. I was also able to withdraw my edit after only i supported it. That is acceptable only if the only support and the only comments belong to the user who created the edit.

After login should go back to the link the login request originated from. If a person is on a suggested edit page and decides to login, they should be directed back to the same suggested edit link after login.

The owner of a suggested edit can flag the edit. This should not be shown to the owner of the edit. The same rule should apply to a comment.

In phone view, tighten up indentation. The deeper nested blocks get difficult to read. There is usable space between the outer container edge and the first indent number. Re-capture this space for all views.

The text in the version select is too wide. Remove the date from the selection and put it with the status and `review open` text.

I prefer to give a user feedback directly on their action instead of a notice at the top. Remove the information notice and prioritize direct feedback where a user is interacting with a button or input.

The sections list could get very long for long bills. Make sections into a collapsable container with a carat next to `Sections`.

---

**Round 4**

The comment thread view should move the share button to the top right just like the other views.

The line count restriction for suggested edits is severly limiting what can be edited. For the bill 4313, line 14 cannot be edited because it is treated as an entire block of 9 lines total. If I want to edit only line 14, i cannot. If I want to edit lines 14-16, i cannot. If I want to edit 15-17, i cannot. If I want to edit 15-16, i cannot.

I think the "only add to suggested edit after support" might be too rigid. Maybe the the best way is to allow edits, but indicate the text was edited and notify all supporters, opposers, and commenters.

In the suggested edit view, the button "Decide on an offered wording fix" is available but no wording fix was submitted. Only show the button when a steward offers a wording fix.

I prefer the "Share" popup in the demo. Can this be done in a no-script way?

With no-one signed in, action buttons on comment threads show. Flag, Withdraw, Moderator, and Reply should all be hidden.

I dont see a way to undo a moderator action. As a moderator, I tested the ability to remove a user. Now I cannot get that user back.

As a steward I created a comment. As a user i flagged that comment. As a moderator I tried to suspend the user (steward) with a failure message "That conflicts with the current state of the item". This appears to block the moderator from suspending a steward account, but the error is not clear and the moderator can take no further action. This appears to be a design gap and needs a solution.

---

**Round 5**

Multiple stewards cannot leave reviews on a single edit. Maybe that is by design, but the error was unclear.

Gate all moderator actions behind a confirmation popup.

When a steward suggests a fix and it is rejected, a new suggestion does not appear to update the steward history on the edit page. Should rejections be part of the steward history too?
