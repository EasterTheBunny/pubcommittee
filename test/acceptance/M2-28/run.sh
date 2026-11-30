#!/bin/sh
# M2-28 acceptance, part A: cloud stores for review data.
# Needs the Go toolchain and the module at $PWD, the Firestore emulator and PostgreSQL:
#   FIRESTORE_EMULATOR_HOST  for example firestore-emulator:8080   (compose profile emulator)
#   PC_POSTGRES_DSN          for example postgres://pc:pc-local-only@postgres:5432/pc   (profile postgres)
# Checks: the review, review-reader, snapshot, and public-copy suites against the
# Firestore emulator; the Flags and ModActions suites against PostgreSQL 17;
# GetLogEntry and SetNoteRemoved and the notify scan against the emulator; the
# index file; the review cycle (comment, suggestion, support, batch, read back
# counts) through the cloud adapters; migration up/down/up; the build-tag and
# dependency rules (read-api links no Postgres or KMS).
# Part B: each gcp binary validates its configuration from fake references and refuses missing or malformed
# ones before any call; the wiring of write-api (review, moderation, notification routes) and job-batcher
# runs on the Firestore emulator and Postgres (emulator tag); job-batcher links no key adapter.
# Not run here: the same cycle in dev (cloud phase, after M2-16).
set -eu
cd "$(dirname "$0")/../../.."
# The compose acceptance runner mounts only ./test: nothing to build there.
[ -f go.mod ] || {
	echo "skip: Go module not present (go.mod); this script runs in the dev container with the repository mounted"
	exit 0
}

for v in FIRESTORE_EMULATOR_HOST PC_POSTGRES_DSN; do
	eval "val=\${$v:-}"
	if [ -z "$val" ]; then
		echo "FAIL: $v is not set; start the emulator and postgres profiles (docker compose --profile emulator --profile postgres up -d)" >&2
		exit 1
	fi
done
export PC_REQUIRE_EMULATORS=1 PC_REQUIRE_POSTGRES=1

go test -tags memory -race -count=1 -run 'TestReview$|TestSnapshots$|TestAllSuggestionsAndComments|TestLogEntry|TestIndexes' ./internal/adapters/firestore/
echo "ok: review, review-reader, snapshot suites, notify scan, log note, and indexes pass against the Firestore emulator"

go test -tags memory -race -count=1 -run 'TestFlags$|TestModActions$|TestSchemaHoldsNoUnstoredColumns|TestMigrateUpDownUp' ./internal/adapters/postgres/
echo "ok: Flags and ModActions suites, schema inventory, and migrations pass against PostgreSQL"

go test -tags memory -race -count=1 -run 'TestReviewCycleOnCloudAdapters' ./internal/batcher/
echo "ok: the review cycle runs through the cloud adapters"

go test -tags memory -race -count=1 ./internal/adapters/firestore/... ./internal/adapters/postgres/... ./internal/adapters/fsdocs/... ./internal/adapters/fsflags/...
echo "ok: cloud and local adapters pass together"

for tag in gcp emulator; do
	go test -tags "$tag" -race -count=1 ./cmd/write-api ./cmd/job-batcher ./cmd/job-notify ./internal/cloudports
done
echo "ok: gcp and emulator wiring: configuration checks (gcp, emulator tags) and the wiring on the emulators"
go test -tags emulator -race -count=1 -v -run 'TestCloudReviewPortsOnEmulators|TestBuildOnEmulators' ./cmd/write-api ./cmd/job-batcher |
	grep -c '^--- PASS' | grep -qx 2
echo "ok: write-api and job-batcher wiring ran on the emulators (not skipped)"

sh test/ci/tags.sh
sh test/ci/deps.sh
