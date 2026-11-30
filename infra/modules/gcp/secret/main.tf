# Secret shells only: no google_secret_manager_secret_version and no value, ever.
# The operator adds each version outside the IaC tool.
resource "google_secret_manager_secret" "this" {
  for_each = var.secrets

  project   = var.project
  secret_id = each.key

  replication {
    auto {}
  }
}

locals {
  grants = flatten([
    for s, v in var.secrets : [
      for m in v.accessors : { id = "${s}|${m}", secret = s, member = m }
    ]
  ])
}

resource "google_secret_manager_secret_iam_member" "accessor" {
  for_each = { for g in local.grants : g.id => g }

  project   = var.project
  secret_id = google_secret_manager_secret.this[each.value.secret].secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = each.value.member
}
