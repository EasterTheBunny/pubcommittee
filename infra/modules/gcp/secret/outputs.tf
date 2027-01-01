output "version_refs" {
  description = "Version reference by secret id, projects/<project>/secrets/<name>/versions/latest: the *_SECRET_REF values the units read. A reference, not a value."
  value       = { for k, s in google_secret_manager_secret.this : k => "projects/${var.project}/secrets/${s.secret_id}/versions/latest" }
}

output "secret_ids" {
  description = "Secret id by key."
  value       = { for k, s in google_secret_manager_secret.this : k => s.secret_id }
}
