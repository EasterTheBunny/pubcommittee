# AGENTS.md — internal/injectcorpus/

Purpose: the seeded instruction-injection corpus of M2-13, as embedded test data.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: `testdata/corpus.json` and its loader. Does not own: the checks that use it (beside the code they guard: `internal/readapi/injection_test.go`, `internal/generate/noreview_test.go`, `internal/writeapi/inference_test.go`).

## Rules
- Test code only: no service or job imports this package (the generation dependency test fails if one links it through review packages).
- Every text of an entry holds the entry's ASCII marker, so a test finds it after any encoding. Add an entry, never edit a marker.
- Invented text only. It is not a US government work, so it never goes under `fixtures/`.

## Commands
- `docker exec <dev> go test -tags memory ./internal/injectcorpus/ ./internal/readapi/ ./internal/generate/ ./internal/writeapi/`
