# AGENTS.md — api/

Purpose: the API contract (read-api and write-api routes) and the code generated from it.
Skills: `tool-openapi`, `tool-go`, `tool-docker`.
Owns: `openapi.yaml`, `MACHINE-API.md`, `oapi-codegen.yaml`, `oapi-codegen-server.yaml`, `redocly.yaml`, `generate.sh`, `check.sh`, `v1/` (generated). Does not own: handlers (`internal/readapi`, `cmd/write-api`) or the harness (`internal/contract`).

## Rules
- The spec is written first; never edit `v1/api.gen.go` or `app/src/lib/api/schema.d.ts` by hand.
- Every schema that holds text requires `content_class` (marked `x-carries-text`); `internal/contract` tests enforce it.
- `read-api` operations have no `x-service`; `write-api` operations carry `x-service: write-api`, `x-cache: never`, `Cache-Control: private, no-store`, session security, and the Origin and anti-forgery headers. `admin-api` stays out.
- Text people write is `content_class: user` (`UserMeta`, `UserText`); request bodies declare `x-input` and `x-content-class`. Summary and preview fields never allow `user`.
- The generated `ServerInterface` (`server.gen.go`) is read-api's: write-api operations use the tags in `oapi-codegen-server.yaml`, so a new write tag goes there too.
- No route or parameter lists or filters by author.
- Additive changes keep `/v1`; breaking changes need `/v2` ([MACHINE-API.md](MACHINE-API.md)).

## Commands
- `docker exec <c> sh api/generate.sh` regenerates Go (`api.gen.go`, `server.gen.go`) and TypeScript.
- `docker exec <c> sh api/check.sh` lints the spec and fails when generated code is stale (needs `npm ci` in `app/`).
- `docker exec <c> go test ./internal/contract/...`

## Gotchas
- oapi-codegen needs unique type names: parameter components end in `Path` or `Query`.
- Avoid OpenAPI 3.0 `nullable`; omit optional fields instead.
- `app/package.json` overrides `openapi-typescript`'s TypeScript peer to the app's version.
