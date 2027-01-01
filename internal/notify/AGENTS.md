# AGENTS.md — internal/notify/

Purpose: the in-memory join of the public change feed with one person's private interests (M2-09), and the `job-notify` run.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: `Match`, `ReadFeed`, `EmitReviewEvents`, `Run`. Does not own: the inbox routes (`internal/writeapi/notifications.go`), the Web Push adapter, wiring (`cmd/job-notify`).

## Rules
- Nothing joined is stored: no item-to-person index at rest ([architecture § Notifications](../../architecture/README.md#notifications)). A person's list is held only for the call.
- Never log, report, or put in telemetry an account id or an item id; `Report` holds counts only. Titles are fixed templates, never user text or a position.
- Pushes carry `write.PushPayload` only; the `Notifier` port takes no content.
- Review events have stable ids, so a rerun adds nothing. The cursor of an account moves only when every device was reached or reported gone.

## Commands
- `docker exec <dev> go test -race -tags memory ./internal/notify/...`

- M2-24: `EmitReviewEvents` also emits `steward:<id>:<n>:<kind>` events (`steward`, or `wording-fix` for an offered fix) from `Suggestion.StewardActions`, and a revision concerns commenters of `ts-<id>` as well as supporters and the author. Titles are fixed templates; a steward event concerns only the author. A review store that implements `SuggestionScanner` is scanned in full.

