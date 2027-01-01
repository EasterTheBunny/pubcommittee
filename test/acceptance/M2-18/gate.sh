# M2-18 local gate driver, sourced by `scripts/local.sh test` (it uses that script's dc, run_job, project,
# playwright_image and LOCAL_UID/LOCAL_GID). Not run on its own.
#
# What it does to the stack it is pointed at (the operator's own, if that is what is up):
#   - signs in as the seeded test accounts (tester, steward, moderator) and writes review items as them:
#     comments, suggested edits, signals, one markup request, a fake device subscription, flags, a removal;
#   - runs job-exports and job-notify (job-notify --dry-run first); the stack's own services run the same jobs,
#     and its notifier is paused from the write phase until the notify checks are done;
#   - waits for the first batch after its writes (up to one batch interval) and reads the counts and the brief;
#   - runs the two browser specs of M2-15 (sign in at the stand-in, write by form and by fetch);
#   - withdraws everything it wrote. Withdrawn items stay as records with no words; public moderation log
#     entries stay (the log is append-only); published batches stay.
# It never suspends an account, never calls a real push service (its device endpoint ends in .invalid), and
# changes nothing in .local-data/ except through those accounts and the jobs above.

m2_secs() {
	case "$1" in
	*h) echo $((${1%h} * 3600)) ;;
	*m) echo $((${1%m} * 60)) ;;
	*s) echo "${1%s}" ;;
	*) echo 300 ;;
	esac
}

# One phase of check.mjs in the dev image, on the stack's network. $1 is the phase.
m2_phase() {
	_phase=$1
	# shellcheck disable=SC2086
	docker compose -p "$project" --profile acceptance run --rm --no-deps --name "$project-test-m2-$_phase" \
		-u "$LOCAL_UID:$LOCAL_GID" -e HOME=/tmp \
		-v "$m2_state:/state" -v "$PWD/internal/injectcorpus/testdata:/src/internal/injectcorpus/testdata:ro" \
		-e STATE_FILE=/state/m2.json -e READ_API_URL=http://read-api:8080 -e WRITE_API_URL=http://write-api:8080 \
		-e WRITE_API_LIMITED_URL=http://write-api-limited:8080 -e APP_URL=http://web:3000 \
		-e WEB_ORIGIN="$PUBLIC_UI_URL" -e WRITE_API_PUBLIC_URL="http://localhost:8082" \
		-e BATCH_WINDOW_SECONDS="$m2_window" -e BATCH_THRESHOLD="${BATCH_THRESHOLD:-5}" -e BRIEF_MINIMUM="${BRIEF_MINIMUM:-25}" \
		acceptance sh test/acceptance/M2-18/run.sh "$_phase"
}

m2_gate() {
	for s in web read-api write-api postgres batcher; do
		if [ -z "$(dc ps -q --status running $s)" ]; then
			echo "M2 gate: $s is not running; start the whole stack with scripts/local.sh up -d" >&2
			return 2
		fi
	done
	# The second write-api is not in the stack's own file; its warning on every call is noise.
	export COMPOSE_IGNORE_ORPHANS=true
	m2_state=$(mktemp -d)
	m2_window=$(m2_secs "${LOCAL_BATCH_INTERVAL:-5m}")
	m2_wrote=""
	m2_paused=""
	m2_fail=0
	m2_down() {
		trap - EXIT INT TERM HUP
		[ -z "$m2_paused" ] || dc unpause notifier >/dev/null 2>&1 || true
		[ -z "$m2_wrote" ] || m2_phase cleanup || m2_fail=1
		# shellcheck disable=SC2086
		COMPOSE_FILE="${COMPOSE_FILE:-compose.yaml}:test/acceptance/M2-18/compose.yaml" \
			docker compose -p "$project" --profile app --profile m2-gate rm -sf write-api-limited >/dev/null 2>&1 || true
		docker rm -f "$project-test-m2-browser" >/dev/null 2>&1 || true
		rm -rf "$m2_state"
		return "$m2_fail"
	}
	trap 'm2_down' EXIT
	trap 'exit 130' INT TERM HUP

	echo "== M2 checks: a second write-api with the low limits of a hosted environment"
	COMPOSE_FILE="${COMPOSE_FILE:-compose.yaml}:test/acceptance/M2-18/compose.yaml" \
		docker compose -p "$project" --profile app --profile m2-gate up -d --wait --no-deps write-api-limited >/dev/null || return 1

	echo "== M2 checks: review cycle, write barriers, CORS, rate limit, injection text, moderation, window probe"
	# The stack's notifier runs job-notify every minute and would mark the gate's events read before the dry run
	# below counts them; it is paused until the notify checks are done (and on any exit).
	if [ -n "$(dc ps -q --status running notifier)" ] && dc pause notifier >/dev/null 2>&1; then m2_paused=1; fi
	m2_wrote=1
	m2_phase write || m2_fail=1

	echo "== M2 checks: job-exports, job-notify, then labels, exports, feed, log, inbox, cards"
	run_job job-exports >/dev/null 2>&1 || m2_fail=1
	# The dry run first: a real run marks each account's events as read, so a dry run after it finds nothing new.
	run_job job-notify --dry-run 2>/dev/null | tail -1 >"$m2_state/notify-dry.json" || m2_fail=1
	run_job job-notify >/dev/null 2>&1 || true
	if [ -n "$m2_paused" ]; then dc unpause notifier >/dev/null 2>&1 || true; m2_paused=""; fi
	m2_phase read || m2_fail=1

	echo "== M2 checks: counts and the brief after a batch (waits for the next batch, up to $((m2_window / 60 + 4)) minutes)"
	m2_phase batch || m2_fail=1

	echo "== M2 checks: browser, sign in at the stand-in and write by form and by fetch"
	# On the host network: the stand-in redirects to localhost:8082 and the app is localhost:3000, as for a person.
	docker run --rm --name "$project-test-m2-browser" --network host --cpus 1.5 --memory 1792m --memory-swap 1792m \
		--label "pubcommittee.task=M2-18" --label "pubcommittee.run=${RUN_ID:-local}" \
		-v "$PWD:/src:ro" -v "$project-playwright:/pw" -e HOME=/tmp -e NODE_PATH=/pw/node_modules \
		-e FLOW_URL="$PUBLIC_UI_URL" -e WRITE_URL=http://localhost:8082 "$playwright_image" sh -c '
			[ -d /pw/node_modules/@playwright/test ] || (cd /pw && npm i --no-save --no-audit --no-fund @playwright/test@1.65.1 >/dev/null)
			mkdir /tmp/e2e
			cp /src/test/acceptance/M2-18/e2e/playwright.config.ts /src/app/tests/write-flow.spec.ts /src/app/tests/write-fetch.spec.ts /tmp/e2e/
			ln -s /pw/node_modules /tmp/e2e/node_modules
			cd /tmp/e2e
			/pw/node_modules/.bin/playwright test --config playwright.config.ts' || m2_fail=1

	echo "== M2 checks: withdraw what the gate wrote"
	m2_wrote=""
	m2_phase cleanup || m2_fail=1
	return "$m2_fail"
}
