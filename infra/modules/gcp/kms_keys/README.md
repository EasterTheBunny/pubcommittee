# kms_keys

One Cloud KMS key ring with the keys `write-api`, `job-notify`, and `job-rekey` use through `internal/adapters/kmsgcp`.

- MAC keys (`mac_key_ids`, default `k-signal`, `k-reviewer`, `k-identity`, `k-author`, `k-rate`): purpose `MAC`, algorithm `HMAC_SHA256`. Terraform creates version 1 of each, so they share one version number.
- Encryption keys (`encryption_key_ids`, default `k-my-signals`, `k-push`): purpose `ENCRYPT_DECRYPT`, `GOOGLE_SYMMETRIC_ENCRYPTION`.
- No automatic rotation. The operator creates the next version on the MAC keys together, except `k-author` (rotation procedure in `internal/adapters/kmsgcp/AGENTS.md`). Versions created by hand are not tracked by this module.
- `prevent_destroy` on the ring and every key: Cloud KMS never deletes them, so a destroy would only orphan names. Removing a stack that uses this module needs the operator to take the module out of state by hand.
- IAM per key, from `key_access` (key id to member lists), narrowest predefined roles: `sign` on a MAC key is `roles/cloudkms.signer` (`useToSign`, which MacSign requires); `encrypt_decrypt` is `roles/cloudkms.cryptoKeyEncrypterDecrypter`; `decrypt` is `roles/cloudkms.cryptoKeyDecrypter`. No verify role, no admin role, no project-level KMS grant (the `service_account` module rejects KMS project roles). `read-api` and `job-batcher` get no entry.
- A second ring (the `dev` conformance-suite ring) is a second instance with another `key_ring_name`.
- Cost: no fixed charge for software keys beyond per-version and per-operation pricing; `protection_level = "HSM"` costs more and is the operator's choice.

Inputs: `project`, `location`, `key_ring_name`, `mac_key_ids`, `encryption_key_ids`, `protection_level`, `key_access`. Outputs: `key_ring_id` (the `KMS_KEY_RING` value), `key_ids`.
