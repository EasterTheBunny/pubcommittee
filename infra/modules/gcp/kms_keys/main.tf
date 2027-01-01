# Key ring and keys. Cloud KMS never deletes key rings or keys, so both are
# protected from destroy. No rotation_period: rotation is manual so every MAC key
# stays on the same version number (internal/adapters/kmsgcp/AGENTS.md).
resource "google_kms_key_ring" "this" {
  project  = var.project
  location = var.location
  name     = var.key_ring_name

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_kms_crypto_key" "mac" {
  for_each = var.mac_key_ids

  name     = each.value
  key_ring = google_kms_key_ring.this.id
  purpose  = "MAC"

  version_template {
    algorithm        = "HMAC_SHA256"
    protection_level = var.protection_level
  }

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_kms_crypto_key" "encryption" {
  for_each = var.encryption_key_ids

  name     = each.value
  key_ring = google_kms_key_ring.this.id
  purpose  = "ENCRYPT_DECRYPT"

  version_template {
    algorithm        = "GOOGLE_SYMMETRIC_ENCRYPTION"
    protection_level = var.protection_level
  }

  lifecycle {
    prevent_destroy = true
  }
}

locals {
  key_ids = merge(
    { for k, v in google_kms_crypto_key.mac : k => v.id },
    { for k, v in google_kms_crypto_key.encryption : k => v.id },
  )

  grants = flatten([
    for key, a in var.key_access : concat(
      [for m in a.sign : { id = "${key}|sign|${m}", key = key, role = "roles/cloudkms.signer", member = m }],
      [for m in a.encrypt_decrypt : { id = "${key}|encrypt_decrypt|${m}", key = key, role = "roles/cloudkms.cryptoKeyEncrypterDecrypter", member = m }],
      [for m in a.decrypt : { id = "${key}|decrypt|${m}", key = key, role = "roles/cloudkms.cryptoKeyDecrypter", member = m }],
    )
  ])
}

resource "google_kms_crypto_key_iam_member" "this" {
  for_each = { for g in local.grants : g.id => g }

  crypto_key_id = local.key_ids[each.value.key]
  role          = each.value.role
  member        = each.value.member
}
