#!/bin/sh
# M2-18 hosted gate (cloud phase): the checks of hosted.mjs against `staging` through the public edge.
# NOT RUN by agents or by the local gate; the operator runs it, after the staging environment holds the three
# exit bills, the stand-in provider is gone, and Google sign-in works for invited testers. It reads and, with
# a session, writes marked items that it withdraws; it makes no model call and reads no key.
#
# Needs Node 24 and the repository (the dev image, or any Node 24 on a machine that can reach staging):
#   APP_URL=https://<domain> \
#   READ_API_URL=https://<read-api edge for <domain>> \
#   WRITE_API_URL=https://api.<domain> \
#   WEB_ORIGIN=https://<domain> \
#   CORPUS_FILE=internal/injectcorpus/testdata/corpus.json \
#   sh test/acceptance/M2-18/hosted.sh
# Optional:
#   HOSTED_BILL        a bill staging tracks (default us-119-hr-4313)
#   HOSTED_BURST       reads to send to find the rate limit (default 700)
#   SESSION_COOKIE     a tester's session cookie from a real sign-in (the tester's own; leave it out to skip the
#                      signed-in cycle); SESSION_COOKIE_NAME is its name (default __session); never commit it
# Every 429 is waited out as Retry-After says, up to a minute, a few times (api/MACHINE-API.md).
# The batch-window privacy check (an add and a withdraw inside one window move no published count) and the
# first-batch brief need a real window and several testers: the operator observes them in the tester sessions
# of M2-17, and the local gate (test/acceptance/M2-18/gate.sh) proves the mechanism.
set -eu
cd "$(dirname "$0")/../../.."
for v in APP_URL READ_API_URL WRITE_API_URL WEB_ORIGIN; do
	eval "[ -n \"\${$v:-}\" ]" || { echo "hosted gate: $v is not set" >&2; exit 2; }
done
export HOSTED=1 STATE_FILE=${STATE_FILE:-/tmp/m2-18-hosted.json}
exec node test/acceptance/M2-18/check.mjs hosted
