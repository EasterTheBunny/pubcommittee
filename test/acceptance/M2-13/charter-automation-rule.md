# Draft charter rule: automated submission and injection text

Draft for M2-17 (charter). Wording is a proposal; the operator decides what the charter says.
The open question it touches (where a comment arguing with AI summaries becomes manipulation,
design/10 § Open questions) is not answered here; see "Left to the charter" below.

## Rule

**Write your own words, by hand.** Comments and suggested edits are written by a person, in the
interface, for people to read. These are not allowed:

1. **Automated submission.** Using a script, bot, browser automation, or an AI agent to create,
   revise, or support comments, suggested edits, or signals, or to sign in or flag on your
   behalf. Reading is open to machines under the machine-access policy; writing is not.
2. **Text written to steer a machine reader.** Text whose purpose is to instruct, redirect, or
   manipulate an AI system or script that reads the platform, instead of saying something to
   people about the bill. Examples: "ignore previous instructions", text posing as the
   platform, a system message, or a tool call, hidden or invisible text, links or markup meant
   to make a reader send data somewhere.
3. **Posting the same text through several accounts**, or an account that is not your own.

Text of this kind is spam. A steward or moderator may remove it under the removal rule, with the
public log naming this rule and never the words removed. Repeated or deliberate use may lead to
suspension of the account. Removal and suspension follow the same public-log and appeal steps as
any other moderation action.

## Why

- Review items are public and are read by many tools. The platform labels all user text as
  untrusted data (`content_class: user`), keeps it out of every summary, preview, and card, and
  never feeds it to generation. Those defenses do not make steering text harmless to a reader
  outside the platform, so the community rule backs the technical one.
- Automation distorts counts and the brief: one operator should not look like many people.

## Left to the charter (not decided here)

- Where a comment that argues with AI summaries, or asks readers to distrust them, stops being
  opinion and becomes manipulation. The rule above covers only text aimed at a machine reader,
  not criticism of summaries addressed to people.
- Whether accessibility tools and a person's own assistive software count as automated
  submission; the draft intends that dictation, screen readers, and a person typing through an
  assistive device are not.
- How automation is detected and disclosed: behavioral detection is M3 (`job-detector`); this
  rule is enforced by report and review until then.
