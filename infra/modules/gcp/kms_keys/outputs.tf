output "key_ring_id" {
  description = "Key ring resource name, projects/<project>/locations/<location>/keyRings/<name>. This is the KMS_KEY_RING value of write-api and job-notify (configuration, not a secret)."
  value       = google_kms_key_ring.this.id
}

output "key_ids" {
  description = "Crypto key resource name by key id (k-signal, ...), without a version."
  value       = local.key_ids
}
