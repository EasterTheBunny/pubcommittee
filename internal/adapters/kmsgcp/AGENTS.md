# AGENTS.md — internal/adapters/kmsgcp

Purpose: `write.Keys` on Cloud KMS; HMAC and encryption keys never leave KMS.
Skills: `tool-go`, `tool-golangci-lint`, `tool-docker`.
Owns: this adapter and its in-process KMS fake (test only). Does not own: key and IAM creation (M2-16), wiring (`cmd/`).

## Rules
- Linked by `write-api`, `job-notify`, and `job-rekey` only; never by `read-api` (`test/ci/deps.sh`). No key material in images, env vars, or logs; credentials are workload identity.
- Key ids in the ring (`KeyID`): `k-signal`, `k-reviewer`, `k-identity`, `k-author`, `k-rate` (MAC keys, HMAC_SHA256) and `k-my-signals`, `k-push` (symmetric encryption).
- HMAC version n is `cryptoKeyVersions/n` of that key. `Config.Version` (default 1) is the current HMAC version, the same number for every MAC key except `k-author`, which is used at version 1 always (`write.AuthorKeyVer`): author keys are stored in the public review documents and a pseudonym is the name readers know. Encrypt uses the key's primary version; `Sealed.Version` is read from the response.
- Permissions per unit (bound per key by `infra/modules/gcp/kms_keys`, input `key_access`; M2-16): write-api: `useToSign` on identity, signal, rate (author and reviewer when wired); `useToEncrypt` + `useToDecrypt` on my-signals, push. job-notify: `useToDecrypt` on my-signals, push; `useToSign` on author only (the author test in `internal/notify`). job-rekey: `useToSign` on signal and reviewer; `useToEncrypt` + `useToDecrypt` on my-signals, push. job-batcher: none. read-api: none.
- Tests use the fake `API`; no network, no credentials. The real `client` is exercised only by `realkms_test.go`, which skips unless the operator names two key rings (`PC_KMS_TEST_RING_A`, `PC_KMS_TEST_RING_B`). Use `dev` rings only; agents never run it.

## Rotation procedure (M2-00: versioned HMAC results; M2 runs on version 1)
1. Operator creates version N+1 on `k-signal`, `k-reviewer`, `k-identity`, and `k-rate` (all at the same number), and a new primary version on `k-my-signals` and `k-push`. Old versions stay enabled. `k-author` is not rotated: version 1 stays enabled for good.
2. Deploy `write-api` and `job-rekey` with `KMS_KEY_VERSION = N+1` (`job-notify` works at the stored versions and needs no change); leave `KMS_OLDEST_KEY_VERSION` and `KMS_OLDEST_IDENTITY_KEY_VERSION` at N (or lower). `write-api` now moves the row a request is about before it uses it (`internal/writeapi/rekey.go`), and a person's identity when they sign in, so nobody is counted twice or given a second account while rows are still at N. Wait until only the new revision serves: an instance still at N does not see moved rows.
3. Run `job-rekey --dry-run`, then `job-rekey` ([README](../../../cmd/job-rekey/README.md)), until it reports `done: true`. It also repairs what an old instance wrote during step 2.
4. Deploy `KMS_OLDEST_KEY_VERSION = N+1`, then disable version N of `k-signal`, `k-reviewer`, and `k-rate`, and the old primary of `k-my-signals` and `k-push`. Destroy them only after the database backups that hold rows at N have expired.
5. `k-identity` version N stays enabled, and `KMS_OLDEST_IDENTITY_KEY_VERSION` stays at N, until the report's `after.identities` is 0: the job cannot move an identity, because the provider subject is not stored. A person whose identity is still at N when it is retired would get a new, empty account.

There is no way back to version N after step 2: a service at N does not see the rows already moved. Both versions stay enabled until step 4, so a fault is fixed by going forward.

## Commands
- `docker exec pc-<id>-dev go test -tags gcp ./internal/adapters/kmsgcp/`
- `docker exec pc-<id>-dev go tool golangci-lint run --build-tags gcp ./internal/adapters/kmsgcp/...`
- Real KMS (operator, Application Default Credentials that may use the keys of both rings): `PC_KMS_TEST_RING_A=projects/<project>/locations/<region>/keyRings/<ring> PC_KMS_TEST_RING_B=<second ring> go test -tags gcp -count=1 -v -run TestRealKMS ./internal/adapters/kmsgcp/`

## Gotchas
- KMS NotFound, InvalidArgument, FailedPrecondition map to `data.ErrInvalid`; Unavailable, DeadlineExceeded, ResourceExhausted, Aborted, Internal to `data.ErrUnavailable`.
- The key name is the encryption AAD, so a `my_signals` ciphertext never opens under `push`.
