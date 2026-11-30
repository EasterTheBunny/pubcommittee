# M2-23 local checks driver, sourced by `scripts/local.sh test` after the M2-19 checks (it uses that script's dc,
# project, playwright_image and LOCAL_UID/LOCAL_GID). Not run on its own.
#
# What it does to the stack it is pointed at: as the seeded accounts, opposes us-119-hr-4313 with reasons and
# rider sections, switches to Support, withdraws, and checks the refusals (run.sh, check.mjs); then the browser
# specs oppose-reasons.spec.ts (desktop and phone, scripts on and off; it withdraws what it writes) and
# review-cache.spec.ts (review pages carry the configured max-age, default 20 s).
# It does not run the batcher: check.mjs's batch checks publish snapshots at N=1 and N=2, and published batches
# stay, so they would put small counts into this stack's public data. They run in the task's own environment
# (BATCH_CMD, see run.sh). The M2 gate's batch phase still checks the counts at the stack's real N.

m223_gate() {
	for s in web read-api write-api postgres; do
		if [ -z "$(dc ps -q --status running $s)" ]; then
			echo "M2-23 checks: $s is not running; start the whole stack with scripts/local.sh up -d" >&2
			return 2
		fi
	done
	_fail=0
	echo "== M2-23 checks: an Oppose with reasons and rider sections in one write, cleared by Support and withdrawal, refusals"
	# shellcheck disable=SC2086
	docker compose -p "$project" --profile acceptance run --rm --no-deps --name "$project-test-m223-http" \
		-u "$LOCAL_UID:$LOCAL_GID" -e HOME=/tmp \
		-e READ_API_URL=http://read-api:8080 -e WRITE_API_URL=http://write-api:8080 -e APP_URL=http://web:3000 \
		-e WEB_ORIGIN="$PUBLIC_UI_URL" -e WRITE_API_PUBLIC_URL="http://localhost:8082" \
		acceptance sh test/acceptance/M2-23/run.sh || _fail=1

	echo "== M2-23 checks: browser, the Oppose form with reasons and sections, desktop and phone, scripts on and off; review page cache"
	docker run --rm --name "$project-test-m223-browser" --network host --cpus 1.5 --memory 1792m --memory-swap 1792m \
		--label "pubcommittee.task=M2-23" --label "pubcommittee.run=${RUN_ID:-local}" \
		-v "$PWD:/src:ro" -v "$project-playwright:/pw" -e HOME=/tmp -e NODE_PATH=/pw/node_modules \
		-e FLOW_URL="$PUBLIC_UI_URL" -e WRITE_URL=http://localhost:8082 "$playwright_image" sh -c '
			[ -d /pw/node_modules/@playwright/test ] || (cd /pw && npm i --no-save --no-audit --no-fund @playwright/test@1.65.1 >/dev/null)
			mkdir /tmp/e2e
			cp /src/test/acceptance/M2-23/e2e/playwright.config.ts /src/app/tests/oppose-reasons.spec.ts /src/app/src/lib/server/reviewCache.ts /tmp/e2e/
			sed "s#../src/lib/server/reviewCache.ts#./reviewCache.ts#" /src/app/tests/review-cache.spec.ts >/tmp/e2e/review-cache.spec.ts
			ln -s /pw/node_modules /tmp/e2e/node_modules
			cd /tmp/e2e
			/pw/node_modules/.bin/playwright test --config playwright.config.ts' || _fail=1
	return "$_fail"
}
