#!/bin/sh
# Run the whole PubCommittee app locally: web app, read-api, write-api, admin-api, Postgres, OpenTelemetry Collector,
# and the jobs that fill the local data directory from the example data in fixtures/.
#
#   scripts/local.sh build        build every image (and pull the collector image)
#   scripts/local.sh up           serve in the foreground; Ctrl+C stops and removes the stack
#   scripts/local.sh up -d        serve in the background; stop with `scripts/local.sh down`
#                                 sign in from the app (http://localhost:3000) at the stand-in provider: tester, steward, moderator
#   scripts/local.sh down         stop and remove every container and network of the stack
#   scripts/local.sh seed         (re)fill .local-data from fixtures/ (also run by `up` when empty)
#   scripts/local.sh job <job> [flags]   run one job (job-ingest, job-exports, job-summarize, job-batcher, job-notify) as you
#                                        (after a batch, /bills/<bill>/brief on the web port shows the brief, M2-11)
#   scripts/local.sh test [--with-admin] [--no-m2]   acceptance checks against the running stack (`up -d`); the M2 gate
#                                        writes review items as the seeded test accounts and withdraws them (see
#                                        test/acceptance/M2-18/gate.sh), waits for one batch, and needs the whole stack;
#                                        M2-19 (test/acceptance/M2-19/gate.sh) then checks roles, the 3-line limit, suggestion comments, and the controls
#                                        M2-23 (test/acceptance/M2-23/gate.sh) then checks Oppose reasons, rider picks, and the review page cache
#   scripts/local.sh data [fake|live]    show or switch the data set (restarts a running stack)
#   scripts/local.sh data live --refresh copy the live-model outputs again, replacing the local live copy
#   scripts/local.sh reset-review [--yes]  delete all review data: comments, suggested edits, flags, moderator history,
#                                        signals, markup requests, reviewers, published counts; keeps bills, accounts, the log
#
# Everything runs in Docker with the limits set in compose.yaml. No model calls: by default summaries
# come from the fake generator; `data live` switches to the stored outputs of the M1-09 live-model run.
# Data stays in .local-data/ (git-ignored); delete it to start over.
# Environment: COMPOSE_PROJECT (default pubcommittee), RATE_LIMITS (default effectively unlimited: one local user).
set -eu
cd "$(dirname "$0")/.."

LOCAL_UID=$(id -u)
LOCAL_GID=$(id -g)
RATE_LIMITS=${RATE_LIMITS:-text=100000,live=100000,bulk=100000,discovery=100000}
PUBLIC_UI_URL=${PUBLIC_UI_URL:-http://localhost:3000}
# One local user, and the browser tests write in bursts: raise write-api's per-account limits (compose passes this on).
WRITE_API_LIMITS=${WRITE_API_LIMITS:-write=600,read=3000,auth=600,burst=100}
export LOCAL_UID LOCAL_GID RATE_LIMITS PUBLIC_UI_URL WRITE_API_LIMITS

project=${COMPOSE_PROJECT:-pubcommittee}
exit_bills=us-119-hr-4313,us-119-hr-3062,us-119-hr-3427
serve="read-api otel-collector web admin-api postgres write-api batcher notifier"

dc() { docker compose -p "$project" --profile app --profile jobs "$@"; }
job() { dc run --rm --no-deps "$@"; }

usage() {
	sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
	exit "${1:-0}"
}

build() {
	dc build
	# The dev image the acceptance checks run in.
	docker compose -p "$project" --profile acceptance build acceptance
	dc pull --ignore-buildable --quiet
}

# The jobs and admin-api run as you and take a lock file in .local-data/. A directory that Docker
# created as root (a bind mount of a missing path, or an older run) makes that fail with
# "permission denied"; hand everything in it back to you, through a container so no sudo is needed.
ensure_data_dir() {
	dir=${1:-.local-data}
	# Created here, owned by you, so Docker does not create it as root.
	mkdir -p "$dir"
	if [ ! -w "$dir" ] || [ -n "$(find "$dir" ! -user "$LOCAL_UID" -print -quit 2>/dev/null)" ]; then
		echo "local data: $dir/ has files you do not own (created by Docker as root); giving them back to $(id -un)"
		docker run --rm -v "$PWD/$dir:/data" alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf \
			chown -R "$LOCAL_UID:$LOCAL_GID" /data
	fi
}

seed() {
	ensure_data_dir
	# The jobs push metrics to the collector; without it each job waits out its flush timeout.
	dc up -d --wait otel-collector >/dev/null
	echo "seed: US Code provisions and selection policy"
	job job-ingest --law
	job job-ingest --publish-policy v1 --reason "local run"
	echo "seed: catalog sample (status only; bills without text report a failed pull and keep their entry)"
	args=""
	for f in fixtures/catalog/us-*.xml; do args="$args --bill $(basename "$f" .xml)"; done
	# shellcheck disable=SC2086
	job job-ingest $args >/dev/null 2>&1 || true
	echo "seed: exit bills, every version, citations and comparisons"
	job job-ingest --bill "$exit_bills" --track
	job job-ingest --evaluate >/dev/null
	echo "seed: explanations and summaries (fake generator)"
	job job-summarize --submit --bill "$exit_bills" >/dev/null
	job job-summarize --collect >/dev/null
	echo "seed: exports and change feed"
	job job-exports >/dev/null
	echo "seed: test accounts (tester, steward, moderator) on the stand-in sign-in provider"
	dc up -d --wait postgres >/dev/null
	# write-api reads the VAPID public key at start, `-seed` included: make the pair first (a no-op when it exists).
	job job-notify --init-vapid /data/vapid >/dev/null
	job write-api -seed >/dev/null
	[ -f .local-data/.dataset ] || printf 'fake\n' >.local-data/.dataset
}

down() {
	dc down --remove-orphans
}

# Review data, the files and the Postgres tables. Kept: bills, catalog, explanations, accounts, identities, roles,
# sessions, device subscriptions, and the public moderation log (append-only; its entries for deleted items stay).
review_dirs="review_threads review_suggestions moderation_flags moderation_actions snapshots"
review_tables="signals, my_signals, request_reasons, reviewers, snapshots, notify_state"

# Deletes every comment, suggested edit, flag, moderator action, signal, markup request, reviewer record, and
# published count, then rebuilds the exports and the feed. The stack is stopped while it runs and started again
# if it was up.
reset_review() {
	if [ "${1:-}" != --yes ]; then
		printf 'Delete all review data (comments, suggested edits, signals, counts) from .local-data/ and Postgres? [y/N] '
		read -r answer
		case "$answer" in y | Y | yes) ;; *) echo "reset-review: nothing changed"; return 1 ;; esac
	fi
	was_up=""
	[ -z "$(dc ps -q --status running web)" ] || was_up=1
	# Stop every writer and reader so nothing writes while the data goes; Postgres stays for the truncate.
	dc stop $serve >/dev/null 2>&1 || true
	dc up -d --wait postgres >/dev/null
	echo "reset-review: Postgres tables: $review_tables"
	dc exec -T postgres psql -U pc -d pc -v ON_ERROR_STOP=1 -q -c "TRUNCATE $review_tables;"
	ensure_data_dir
	for d in $review_dirs; do
		echo "reset-review: .local-data/$d"
		rm -rf ".local-data/$d"
	done
	echo "reset-review: exports and the feed"
	run_job job-exports >/dev/null
	if [ -n "$was_up" ]; then
		up -d
	else
		down >/dev/null 2>&1
	fi
	echo "reset-review: done"
}

# One job, files written as you. Starts the collector only when the stack is not already up,
# and then removes what it started on exit, Ctrl+C included.
run_job() {
	case "${1:-}" in
	job-ingest | job-exports | job-summarize | job-batcher | job-notify) ;;
	*)
		echo "job: one of job-ingest, job-exports, job-summarize, job-batcher, job-notify" >&2
		exit 2
		;;
	esac
	ensure_data_dir
	if [ -z "$(dc ps -q --status running otel-collector)" ]; then
		trap 'trap - EXIT INT TERM HUP; dc down --remove-orphans >/dev/null 2>&1 || true' EXIT
		trap 'exit 130' INT TERM HUP
		dc up -d --wait otel-collector >/dev/null
	fi
	# The batcher reads the signal ledger and writes the audit record in Postgres; job-notify reads the
	# subscriptions and cursors there too.
	case "$1" in
	job-batcher | job-notify) dc up -d --wait postgres >/dev/null ;;
	esac
	# job-notify needs its VAPID key pair in .local-data/vapid/ before it sends anything. The pair is made
	# once (--init-vapid writes nothing when it exists), so this runs on every job-notify run.
	if [ "$1" = job-notify ] && [ "${2:-}" != --init-vapid ]; then
		job job-notify --init-vapid /data/vapid >/dev/null
	fi
	job "$@"
}

# Runs once on any exit of `up` in the foreground: Ctrl+C, a failed service, or the shell closing.
cleanup() {
	trap - EXIT INT TERM HUP
	echo
	echo "stopping and removing the local stack..."
	dc down --remove-orphans --timeout 10 >/dev/null 2>&1 || true
	echo "stopped. Data kept in .local-data/ and the pg-data volume."
}

up() {
	ensure_data_dir
	[ -d .local-data/bills ] || seed
	# The key pair exists before write-api (which reads the public key) and notifier start.
	job job-notify --init-vapid /data/vapid >/dev/null
	if [ "${1:-}" = "-d" ]; then
		dc up -d --wait --remove-orphans $serve
		echo "serving: app http://localhost:3000  read-api http://localhost:8080  admin-api http://localhost:8081  write-api http://localhost:8082"
		echo "stop with: scripts/local.sh down"
		return
	fi
	trap cleanup EXIT
	trap 'exit 130' INT TERM HUP
	echo "serving: app http://localhost:3000  read-api http://localhost:8080  admin-api http://localhost:8081  write-api http://localhost:8082"
	echo "press Ctrl+C to stop; containers and networks are removed on exit"
	dc up --remove-orphans $serve
}

# Data sets. "fake": seeded from fixtures/ with the fake generator. "live": a copy of the stored
# outputs of the M1-09 live-model run (no model call; the source is only read). The set in use is
# .local-data/, named in .local-data/.dataset; the other is parked in .local-data.<name>/.
# Resolved from the main checkout, so it also works from a git worktree; PUBCOMMITTEE_LIVE_DATA overrides it.
main_root=$(git worktree list --porcelain 2>/dev/null | sed -n '1s/^worktree //p')
live_src=${PUBCOMMITTEE_LIVE_DATA:-${main_root:-.}/.claude/worktrees/m1-09-validators/.local-data}

dataset() {
	if [ -f .local-data/.dataset ]; then
		cat .local-data/.dataset
	elif [ ! -d .local-data ]; then
		echo none
	elif ls .local-data/generated/batches 2>/dev/null | grep -q '^msgbatch_'; then
		# Copied by hand before this command existed: only the live run's batches carry API batch ids
		# (the fake generator's are named fake-...). File names only; no contents are read.
		echo live
	else
		echo fake
	fi
}

data_cmd() {
	cur=$(dataset)
	case "${1:-}" in
	"")
		echo "data: $cur"
		return
		;;
	fake | live) want=$1 ;;
	*) usage 2 ;;
	esac
	refresh=""
	case "${2:-}" in
	"") ;;
	--refresh)
		[ "$want" = live ] || usage 2
		refresh=1
		;;
	*) usage 2 ;;
	esac
	if [ "$cur" = "$want" ] && [ -z "$refresh" ]; then
		echo "data: already using $want (scripts/local.sh data live --refresh copies the live outputs again)"
		return
	fi
	if [ "$want" = live ] && { [ -n "$refresh" ] || [ ! -d ".local-data.live" ]; } && [ ! -d "$live_src/bills" ]; then
		echo "data: no live data: $live_src is missing" >&2
		exit 1
	fi
	was_running=""
	if [ -n "$refresh" ]; then
		# The live set is a copy (exports and the change feed are rebuilt from it), so dropping it loses
		# only local changes made while it was in use, such as pubctl track actions.
		[ -n "$(dc ps -q --status running read-api)" ] && was_running=1
		[ -z "$was_running" ] || dc down --remove-orphans >/dev/null 2>&1
		if [ "$cur" = live ]; then
			ensure_data_dir
			rm -rf .local-data
			cur=none
		elif [ -d .local-data.live ]; then
			ensure_data_dir .local-data.live
			rm -rf .local-data.live
		fi
	fi
	if [ "$cur" != none ] && [ -e ".local-data.$cur" ]; then
		echo "data: .local-data.$cur/ already exists; move it aside before switching" >&2
		exit 1
	fi
	running=""
	[ -n "$(dc ps -q --status running read-api)" ] && running=1
	[ -z "$was_running" ] || running=1
	[ -z "$running" ] || dc down --remove-orphans >/dev/null 2>&1
	if [ "$cur" != none ]; then
		ensure_data_dir
		printf '%s\n' "$cur" >.local-data/.dataset
		mv .local-data ".local-data.$cur"
	fi
	if [ -d ".local-data.$want" ]; then
		mv ".local-data.$want" .local-data
	elif [ "$want" = live ]; then
		echo "data: copying the live-model outputs from $live_src"
		cp -a "$live_src" .local-data
		ensure_data_dir
		printf 'live\n' >.local-data/.dataset
		echo "data: rebuilding exports and the change feed"
		(run_job job-exports >/dev/null)
	else
		mkdir -p .local-data
		printf 'fake\n' >.local-data/.dataset
		seed
		dc down --remove-orphans >/dev/null 2>&1
	fi
	printf '%s\n' "$want" >.local-data/.dataset
	if [ "$cur" = none ]; then
		echo "data: now using $want"
	else
		echo "data: now using $want (the other set is kept in .local-data.$cur/)"
	fi
	if [ -n "$running" ]; then
		dc up -d --wait --remove-orphans $serve >/dev/null
		echo "serving again: app http://localhost:3000"
	fi
}

# The M2 gate driver (m2_gate), sourced so it shares dc, run_job, project and the Playwright image.
# shellcheck source=../test/acceptance/M2-18/gate.sh
. test/acceptance/M2-18/gate.sh
# The M2-19 driver (m219_gate): the operator's walkthrough fixes, after the gate.
# shellcheck source=../test/acceptance/M2-19/gate.sh
. test/acceptance/M2-19/gate.sh
# The M2-23 driver (m223_gate): Oppose reasons, rider picks, and the review page cache, after M2-19.
# shellcheck source=../test/acceptance/M2-23/gate.sh
. test/acceptance/M2-23/gate.sh

playwright_image=mcr.microsoft.com/playwright:v1.65.1-noble@sha256:1507cbfc550a63a6b7396791ca4f00df17beb56342d2447b3f106c306f525579

# Acceptance checks against the running app, read-only unless --with-admin:
#   HTTP: test/acceptance/M1-01, M1-03a (runtime part), M1-16 check.mjs (exit criteria on the real bills)
#   browser: test/acceptance/M1-16/e2e (no scripts, labels, version history, catalog, install, offline)
#   --with-admin: test/acceptance/M1-16/admin.sh (pubctl track and untrack; adds public log entries)
# Code-level checks (go test, lint, spec) are not part of this; they run in CI and in the dev container.
test_stack() {
	with_admin=""
	with_m2=1
	for opt in "$@"; do
		case "$opt" in
		--with-admin) with_admin=1 ;;
		--no-m2) with_m2="" ;;
		*) usage 2 ;;
		esac
	done
	web=$(dc ps -q --status running web)
	if [ -z "$web" ] || [ -z "$(dc ps -q --status running read-api)" ]; then
		echo "test: the app is not running; start it with scripts/local.sh up -d (or up in another terminal)" >&2
		exit 2
	fi
	trap 'trap - EXIT INT TERM HUP; docker rm -f "$project-test-http" "$project-test-admin" "$project-test-browser" "$project-test-m219-http" "$project-test-m219-browser" "$project-test-m223-http" "$project-test-m223-browser" >/dev/null 2>&1 || true' EXIT
	trap 'exit 130' INT TERM HUP
	fail=0
	env="-e READ_API_URL=http://read-api:8080 -e READ_API_METRICS_URL=http://read-api:9464 -e APP_URL=http://web:3000 -e PUBLIC_API_URL=http://localhost:8080"

	echo "== HTTP checks"
	# shellcheck disable=SC2086
	docker compose -p "$project" --profile acceptance run --rm --no-deps --name "$project-test-http" \
		-u "$LOCAL_UID:$LOCAL_GID" -e HOME=/tmp $env acceptance \
		sh -c 'f=0; for t in M1-01 M1-03a; do echo "-- $t"; sh test/acceptance/$t/run.sh || f=1; done; echo "-- M1-16"; node test/acceptance/M1-16/check.mjs || f=1; exit $f' ||
		fail=1

	if [ -n "$with_admin" ]; then
		echo "== admin checks (writes public log entries; leaves the catalog as it found it)"
		# shellcheck disable=SC2086
		docker compose -p "$project" --profile acceptance run --rm --no-deps --name "$project-test-admin" \
			-u "$LOCAL_UID:$LOCAL_GID" -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod $env \
			-e DATA_DIR=/src/.local-data -v "$PWD:/src:ro" -v "$PWD/.local-data:/src/.local-data" acceptance \
			sh test/acceptance/M1-16/admin.sh || fail=1
	fi

	echo "== browser checks"
	skip=""
	# The two large-bill checks need us-119-hr-3115, which the default seed does not track.
	if [ "$(curl -s -o /dev/null -w '%{http_code}' http://localhost:8080/v1/bills/us-119-hr-3115)" != 200 ]; then
		skip="longest real bill|largest bill"
		echo "(skipping the two large-bill checks: us-119-hr-3115 is not tracked)"
	fi
	# The two explanation checks read the reported version (rh) of hr-4313, which only the live-model data set
	# explains; the fake generator explains the latest version (eh) only.
	if ! curl -s http://localhost:8080/v1/bills/us-119-hr-4313/v/rh/explanations | grep -q '"bill"'; then
		skip="${skip:+$skip|}every part of every explanation|explanations are pinned above the line"
		echo "(skipping the two explanation checks: the data set has no explanations for us-119-hr-4313 rh; use scripts/local.sh data live)"
	fi
	# Same network namespace as the web container, so the browser reaches the app as localhost
	# (service workers need a secure context). @playwright/test is cached in a volume.
	docker run --rm --name "$project-test-browser" --network "container:$web" --cpus 1.5 --memory 1792m \
		--label "com.docker.compose.project=$project" \
		-v "$PWD:/src:ro" -v "$project-playwright:/pw" -w /src/app \
		-e HOME=/tmp -e NODE_PATH=/pw/node_modules -e BASE_URL=http://localhost:3000 -e API_URL=http://read-api:8080 \
		-e PW_OUTPUT=/tmp/pw -e TIMINGS_FILE=/tmp/timings.jsonl -e SKIP="$skip" "$playwright_image" sh -c '
			[ -d /pw/node_modules/@playwright/test ] || (cd /pw && npm i --no-save --no-audit --no-fund @playwright/test@1.65.1 >/dev/null)
			set -- --config ../test/acceptance/M1-16/e2e/playwright.config.ts
			[ -z "$SKIP" ] || set -- "$@" --grep-invert "$SKIP"
			/pw/node_modules/.bin/playwright test "$@"' || fail=1

	# The M2 gate (review cycle, write barriers, injection labelling, batch privacy, notifications, moderation,
	# exports, cards, brief): test/acceptance/M2-18. It needs the whole stack, not only the app.
	if [ -n "$with_m2" ]; then
		echo "== M2 gate"
		(m2_gate) || fail=1
		echo "== M2-19 walkthrough fixes"
		(m219_gate) || fail=1
		echo "== M2-23 Oppose reasons and rider picks"
		(m223_gate) || fail=1
	fi

	if [ "$fail" -eq 0 ]; then echo "acceptance: all checks passed"; else echo "acceptance: FAILED (see above)"; fi
	return "$fail"
}

case "${1:-}" in
build) build ;;
test)
	shift
	test_stack "$@"
	;;
data)
	shift
	data_cmd "$@"
	;;
up)
	shift
	up "$@"
	;;
down) down ;;
reset-review)
	shift
	reset_review "$@"
	;;
seed)
	seed
	down >/dev/null 2>&1
	;;
job)
	shift
	run_job "$@"
	;;
-h | --help | help) usage ;;
*) usage 2 ;;
esac
