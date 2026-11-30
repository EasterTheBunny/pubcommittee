# M2-19 local checks driver, sourced by `scripts/local.sh test` after the M2 gate (it uses that script's dc,
# project, playwright_image and LOCAL_UID/LOCAL_GID). Not run on its own.
#
# What it does to the stack it is pointed at: signs in as the seeded accounts (tester, steward, moderator) on
# both stand-in options, writes a few suggested edits and comments, asks the ownership call, and withdraws
# everything it wrote (run.sh); then the browser spec walkthrough.spec.ts, which writes as the same accounts
# (suggested edits, comments, signals, one markup request) and leaves withdrawn records with no words.
# It never suspends an account and calls no push service. Moderation log entries stay (the log is append-only).

m219_gate() {
	for s in web read-api write-api postgres; do
		if [ -z "$(dc ps -q --status running $s)" ]; then
			echo "M2-19 checks: $s is not running; start the whole stack with scripts/local.sh up -d" >&2
			return 2
		fi
	done
	_fail=0
	echo "== M2-19 checks: roles on both sign-in options, three-line limit, suggestion comments, ownership call, rule ids"
	# shellcheck disable=SC2086
	docker compose -p "$project" --profile acceptance run --rm --no-deps --name "$project-test-m219-http" \
		-u "$LOCAL_UID:$LOCAL_GID" -e HOME=/tmp -v "$PWD/charter:/src/charter:ro" \
		-e READ_API_URL=http://read-api:8080 -e WRITE_API_URL=http://write-api:8080 \
		-e WEB_ORIGIN="$PUBLIC_UI_URL" -e WRITE_API_PUBLIC_URL="http://localhost:8082" \
		acceptance sh test/acceptance/M2-19/run.sh || _fail=1

	echo "== M2-19 checks: browser, each role's controls, limit, busy and selected states, markup request, rule selects"
	docker run --rm --name "$project-test-m219-browser" --network host --cpus 1.5 --memory 1792m --memory-swap 1792m \
		--label "pubcommittee.task=M2-19" --label "pubcommittee.run=${RUN_ID:-local}" \
		-v "$PWD:/src:ro" -v "$project-playwright:/pw" -e HOME=/tmp -e NODE_PATH=/pw/node_modules \
		-e FLOW_URL="$PUBLIC_UI_URL" -e WRITE_URL=http://localhost:8082 "$playwright_image" sh -c '
			[ -d /pw/node_modules/@playwright/test ] || (cd /pw && npm i --no-save --no-audit --no-fund @playwright/test@1.65.1 >/dev/null)
			mkdir /tmp/e2e
			cp /src/test/acceptance/M2-19/e2e/playwright.config.ts /src/app/src/lib/rules.ts /tmp/e2e/
			sed "s#../src/lib/rules.ts#./rules.ts#" /src/app/tests/walkthrough.spec.ts >/tmp/e2e/walkthrough.spec.ts
			ln -s /pw/node_modules /tmp/e2e/node_modules
			cd /tmp/e2e
			/pw/node_modules/.bin/playwright test --config playwright.config.ts' || _fail=1
	return "$_fail"
}
