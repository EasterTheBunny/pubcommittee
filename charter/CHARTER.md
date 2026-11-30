# PubCommittee Charter

> **DRAFT. Not in force.** This is a proposal for the operator to decide. Wording and rule ids may change before publication. The items under "Open policy questions" are open and are not answered here.

This charter says how reviewing and supporting work and when content is removed. It is public so anyone can check a removal against it.

## Principles

- Content is removed only for breaking a numbered rule below. It is **never** removed, hidden, or ranked lower for the position it takes, for or against a bill, a suggestion, or the platform.
- Every removal and suspension is public. The moderation log names the rule by its id and the role that acted. It does not repeat the removed words or personal data.
- Every removal can be appealed to a community panel. Outcomes are public.

## Support rules

1. One support per person per suggested edit.
2. One support or oppose per person per bill. You can switch between them at any time while the bill is open; the new value replaces the old one.
3. You can withdraw any signal while the bill is open.
4. You can support any number of suggested edits, including competing ones on the same lines.
5. Suggested edits have no opposition, no majority, and no pass or fail.
6. A suggested edit becomes eligible for the brief at 25 supporters (current setting; the operator decides it).
7. Signals are frozen when the bill closes.
8. Your individual signals are private. Counts are published in batches at a fixed interval, never per event. A count below a small threshold is shown as "fewer than N".
9. Writing a suggested edit does not count as supporting it.
10. A markup request does not count as reviewing a bill.

## Moderation rules

A moderator removes content only under one of these rules and cites its id. Each id is lowercase letters, digits, and hyphens, at most 64 characters.

### `threats` — Threats

Content that threatens violence or harm to a person or group.

### `harassment` — Harassment

Content meant to demean, intimidate, or repeatedly target a person. Strong disagreement with a person's argument is not harassment.

### `personal-data` — Personal data

Content that publishes someone's private information (home address, contact details, identifiers) without their consent.

### `spam` — Spam

Repeated, off-topic, or commercial content unrelated to reviewing the bill.

### `automated-submission` — Automated submission

Using a script, bot, browser automation, or an AI agent to create, revise, or support comments, suggested edits, or signals, or to sign in or flag on your behalf. Reading is open to machines under the machine-access policy; writing is not. Text of this kind is spam.

### `injection-text` — Text written to steer a machine reader

Text whose purpose is to instruct, redirect, or manipulate an AI system or script that reads the platform, instead of saying something to people about the bill. Examples: "ignore previous instructions"; text posing as the platform, a system message, or a tool call; hidden or invisible text; links or markup meant to make a reader send data somewhere. Text of this kind is spam.

### `multiple-accounts` — Several accounts

Posting the same text through several accounts, or using an account that is not your own.

Repeated or deliberate breaking of a rule may lead to suspension of the account, with the same public log and appeal.

## AI-assisted drafting

You may use AI tools to help draft a comment or suggested edit. It carries no label. You review the text and submit it yourself, in the interface. Submitting through automation is a different matter; see `automated-submission`.

## Open policy questions

These are open. The draft takes no position.

1. **Criticism of AI summaries.** Where does a comment that argues with, or asks readers to distrust, the platform's AI summaries stop being opinion and become manipulation? The drafted `injection-text` rule covers only text aimed at a machine reader, not criticism addressed to people.
2. **Assistive software.** Does assistive software (dictation, screen readers, input devices) count as automated submission? The draft intends that it does not, but that is not decided.
3. **A manipulation test that does not depend on position.** The test must give the same result whichever side the content argues (design 10 § Open questions). No test is chosen.
4. **Detection and disclosure.** How suspected automation is detected and disclosed without teaching evasion. Behavioral detection comes later; until then rules are enforced by report and review.
