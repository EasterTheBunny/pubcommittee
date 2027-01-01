# secret

Secret Manager secret shells with per-secret accessor members. Never a secret version or value in code: the operator adds each version by hand (`gcloud secrets versions add`, printed by the runbook, never run by agents).

- `secrets`: map of secret id to `{ accessors }`. Each accessor gets `roles/secretmanager.secretAccessor` on that one secret. `read-api` is never an accessor.
- Output `version_refs` gives `projects/<project>/secrets/<name>/versions/latest` per secret: the value of the `*_SECRET_REF` settings. Units read the secret themselves through the Secret Manager client with workload identity, so the `secret_env` inputs of `cloud_run_service` and `cloud_run_job` are not used for M2 secrets (they would inject the value into the environment).
- Pin a version number in a `*_SECRET_REF` instead of `latest` if a rollback must be exact.
- Neon is not managed in OpenTofu. The operator creates the project and role by hand (`aws-us-east-2`, direct endpoint) and stores the DSN in the DSN secret shell. Only `write-api`, `job-batcher`, and `job-notify` are its accessors.
- Deleting a secret destroys its versions; the module has no `prevent_destroy` because the shell holds no value that code can restore, but review any plan that removes one.

Inputs: `project`, `secrets`. Outputs: `version_refs`, `secret_ids`.
