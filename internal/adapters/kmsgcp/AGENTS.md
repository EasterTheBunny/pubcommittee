# AGENTS.md — internal/adapters/kmsgcp

Purpose: `write.Keys` on Cloud KMS; HMAC and encryption keys never leave KMS.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: this adapter and its in-process KMS fake (test only). Does not own: key and IAM creation (M2-16), wiring (`cmd/`).

## Rules
- Linked by `write-api` and the notify job only; never by `read-api` (`test/ci/deps.sh`). No key material in images, env vars, or logs; credentials are workload identity.
- Key ids in the ring (`KeyID`): `k-signal`, `k-reviewer`, `k-identity`, `k-author`, `k-rate` (MAC keys, HMAC_SHA256) and `k-my-signals`, `k-push` (symmetric encryption).
- HMAC version n is `cryptoKeyVersions/n` of that key. `Config.Version` (default 1) is the current HMAC version, the same number for every MAC key. Encrypt uses the key's primary version; `Sealed.Version` is read from the response.
- Permissions per unit (bound per key by `infra/modules/gcp/kms_keys`, input `key_access`; M2-16): write-api: `useToSign` on identity, signal, rate (author and reviewer when wired); `useToEncrypt` + `useToDecrypt` on my-signals, push. job-notify: `useToDecrypt` on my-signals, push; `useToSign` on author only (the author test in `internal/notify`). job-batcher: none. read-api: none.
- Tests use the fake `API`; no network, no credentials. The real `client` is exercised only by `realkms_test.go`, which skips unless the operator names two key rings (`PC_KMS_TEST_RING_A`, `PC_KMS_TEST_RING_B`). Use `dev` rings only; agents never run it.

## Rotation procedure (M2-00: versioned HMAC results; M2 runs on version 1)
1. Operator creates version N+1 on every MAC key (all at the same number) and a new primary version on `k-my-signals` and `k-push`. Old versions stay enabled.
2. Deploy `Config.Version = N+1`. New HMAC results carry N+1; new ciphertexts carry the new primary; old ones still decrypt (KMS reads the version from the ciphertext).
3. Re-keying job (to build, not in M2-03): for each signal row at version N, decrypt the person's `my_signals`, recompute with `write.SignalKeyAt(..., N+1)`, rewrite the row and the `my_signals` ciphertext. Count rows left at version N until zero.
4. Disable, then after a grace period destroy, version N. Never before step 3 reports zero rows.
Rollback before step 4: set `Config.Version` back to N.

## Commands
- `docker exec pc-<id>-dev go test -tags gcp ./internal/adapters/kmsgcp/`
- `docker exec pc-<id>-dev go tool golangci-lint run --build-tags gcp ./internal/adapters/kmsgcp/...`
- Real KMS (operator, Application Default Credentials that may use the keys of both rings): `PC_KMS_TEST_RING_A=projects/<project>/locations/<region>/keyRings/<ring> PC_KMS_TEST_RING_B=<second ring> go test -tags gcp -count=1 -v -run TestRealKMS ./internal/adapters/kmsgcp/`

## Gotchas
- KMS NotFound, InvalidArgument, FailedPrecondition map to `data.ErrInvalid`; Unavailable, DeadlineExceeded, ResourceExhausted, Aborted, Internal to `data.ErrUnavailable`.
- The key name is the encryption AAD, so a `my_signals` ciphertext never opens under `push`.
