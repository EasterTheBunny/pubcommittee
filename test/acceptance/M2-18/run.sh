#!/bin/sh
# M2-18 acceptance, local gate, HTTP part: one phase of check.mjs (write, read, batch, cleanup) in the dev
# image against the running stack. The host driver (gate.sh, started by `scripts/local.sh test`) runs the
# phases in order with the jobs between them. Without a stack (WRITE_API_URL unset, as in the compose
# acceptance loop) it prints skip: and exits 0.
# Environment: READ_API_URL, WRITE_API_URL, WRITE_API_LIMITED_URL, APP_URL, WEB_ORIGIN, WRITE_API_PUBLIC_URL,
#   STATE_FILE, BATCH_WINDOW_SECONDS (see lib.mjs). Each phase needs Node 24; none needs a model or a key.
set -eu
cd "$(dirname "$0")/../../.."
[ -n "${WRITE_API_URL:-}" ] && [ -n "${1:-}" ] || {
	echo "skip: M2-18 needs the whole local stack; run scripts/local.sh test"
	exit 0
}
exec node test/acceptance/M2-18/check.mjs "$1"
