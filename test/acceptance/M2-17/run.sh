#!/bin/sh
# M2-17 acceptance (local phase): tester-session materials and the draft charter.
# Checks: every deliverable file exists; the charter is marked DRAFT and lists its open policy questions; every
# moderation rule id matches ^[a-z0-9][a-z0-9-]*$ (64 characters at most) with no duplicates; the automated-submission
# and injection-text rules exist; the findings template shows the current values as current and the proposal blank;
# the app links the charter (source check, and a Playwright check when PLAYWRIGHT and BASE_URL are set).
# Without app/package.json it skips the app link checks; without PLAYWRIGHT it skips the browser check (prints skip:).
# Not run here (cloud phase): sessions in staging with invited testers; the operator decides the batch interval and N.
set -eu
cd "$(dirname "$0")/../../.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

for f in testing/m2/session-plan.md testing/m2/observation-sheet.md testing/m2/questionnaire.md testing/m2/rubric.md \
	testing/m2/findings-report-template.md testing/m2/operator-walkthrough.md charter/CHARTER.md charter/AGENTS.md; do
	[ -s "$f" ] || fail "missing or empty: $f"
done
ok "every deliverable file exists"

C=charter/CHARTER.md
grep -q 'DRAFT' "$C" || fail "charter is not marked DRAFT"
grep -q '^## Open policy questions' "$C" || fail "charter lists no open policy questions"
ok "charter is marked DRAFT and lists open policy questions"

ids=$(sed -n 's/^### `\([^`]*\)` .*/\1/p' "$C")
[ -n "$ids" ] || fail "no moderation rule ids found"
for id in $ids; do
	[ "${#id}" -le 64 ] || fail "rule id too long: $id"
	printf '%s\n' "$id" | grep -Eq '^[a-z0-9][a-z0-9-]*$' || fail "rule id does not match the pattern: $id"
done
[ "$(printf '%s\n' $ids | sort | uniq -d | wc -l)" -eq 0 ] || fail "duplicate rule ids"
for id in spam automated-submission injection-text; do
	printf '%s\n' "$ids" | grep -qx "$id" || fail "charter lacks rule $id"
done
ok "every charter rule id matches the pattern: $(echo $ids)"

{ grep -q 'AI-assisted drafting' "$C" && grep -qi 'no label' "$C"; } || fail "charter lacks the AI-assisted drafting rule with no label"
ok "AI-assisted drafting is allowed with no label"

T=testing/m2/findings-report-template.md
{ grep -q '1h (current' "$T" && grep -q '5 (current' "$T" && grep -q '25 (current' "$T"; } || fail "template lacks the current values"
grep -q '| ____ |$' "$T" || fail "template proposal column is not blank"
ok "findings template shows current values and a blank proposal"

for b in us-119-hr-4313 us-119-hr-3062 us-119-hr-3427; do
	grep -q "$b" testing/m2/session-plan.md || fail "session plan lacks bill $b"
done
grep -q 'scripts/local.sh job job-batcher' testing/m2/session-plan.md || fail "session plan lacks the batch command"
ok "session plan names the three exit bills and the batch command"

[ -f app/package.json ] || {
	echo "skip: app/package.json not present; the app link checks did not run"
	exit 0
}
grep -q 'charter/CHARTER.md' app/src/lib/links.ts || fail "links.ts does not point at charter/CHARTER.md"
grep -q 'charterHref' app/src/routes/+layout.svelte || fail "the layout footer does not link the charter"
ok "the app footer links the charter"

{ [ -n "${PLAYWRIGHT:-}" ] && [ -n "${BASE_URL:-}" ]; } || {
	echo "skip: PLAYWRIGHT or BASE_URL is not set; the no-script Playwright check did not run"
	exit 0
}
(cd app && npx playwright test tests/charter-link.spec.ts --project=desktop --reporter=line) || fail "charter link (scripts disabled)"
ok "charter link present and pages render with scripts disabled"
