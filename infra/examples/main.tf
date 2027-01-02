terraform {
  required_version = ">= 1.9.0"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 6.0, < 7.0"
    }
    google-beta = {
      source  = "hashicorp/google-beta"
      version = ">= 6.0, < 7.0"
    }
  }
}

# Fake token: this root is only validated and planned with -refresh=false,
# never applied. Real environment roots live in the private deployment repository.
provider "google" {
  project      = var.project
  region       = var.region
  access_token = "fake-token-for-plan-only"
}

provider "google-beta" {
  project      = var.project
  region       = var.region
  access_token = "fake-token-for-plan-only"
}

locals {
  units = toset(["read-api", "admin-api", "job-ingest", "job-summarize", "job-exports", "write-api", "job-batcher", "job-notify", "job-rekey"])
}

# One service account per unit. read-api gets read-only database access and no SQL or key roles.
module "sa" {
  source   = "../modules/gcp/service_account"
  for_each = local.units

  project      = var.project
  account_id   = "ex-${each.key}"
  display_name = each.key
  project_roles = {
    "read-api"      = ["roles/datastore.viewer"]
    "admin-api"     = ["roles/datastore.user"]
    "job-ingest"    = ["roles/datastore.user"]
    "job-summarize" = ["roles/datastore.user", "roles/aiplatform.user"]
    "job-exports"   = ["roles/datastore.viewer"]
    "write-api"     = ["roles/datastore.user"]
    "job-batcher"   = ["roles/datastore.user"]
    "job-notify"    = ["roles/datastore.viewer"]
    "job-rekey"     = []
  }[each.key]
}

module "sa_scheduler" {
  source = "../modules/gcp/service_account"

  project      = var.project
  account_id   = "ex-scheduler"
  display_name = "scheduler"
}

module "documents" {
  source = "../modules/gcp/bucket"

  project  = var.project
  name     = var.bucket_names["documents"]
  location = var.region
  object_admins = [
    module.sa["admin-api"].member,
    module.sa["job-ingest"].member,
    module.sa["job-summarize"].member,
  ]
  object_viewers = [
    module.sa["read-api"].member,
    module.sa["write-api"].member,
    module.sa["job-notify"].member,
  ]
  # job-notify writes review events to the feed: create only.
  object_creators = [module.sa["job-notify"].member]
}

module "exports" {
  source = "../modules/gcp/bucket"

  project        = var.project
  name           = var.bucket_names["exports"]
  location       = var.region
  object_admins  = [module.sa["job-exports"].member]
  object_viewers = [module.sa["read-api"].member]
}

module "firestore" {
  source = "../modules/gcp/firestore"

  project       = var.project
  location      = var.firestore_location
  database_name = "(default)"

  exempt_fields = {
    bills_body = { collection = "bills", field = "body" }
  }

  indexes = {
    bills_example = {
      collection = "bills"
      fields = [
        { field_path = "tracked", order = "ASCENDING" },
        { field_path = "updated_at", order = "DESCENDING" },
      ]
    }
  }
}

module "read_api" {
  source = "../modules/gcp/cloud_run_service"

  project               = var.project
  region                = var.region
  name                  = "read-api"
  image                 = var.images["read-api"]
  service_account_email = module.sa["read-api"].email
  container_port        = 8080
  cpu                   = "1"
  memory                = "512Mi"
  max_instances         = 2
  ingress               = "INGRESS_TRAFFIC_ALL"
  allow_unauthenticated = true
  deletion_protection   = false

  metrics_sidecar = {
    image = var.metrics_sidecar_image
    env   = { SCRAPE_INTERVAL = var.metrics_sidecar_scrape_interval }
  }
}

module "admin_api" {
  source = "../modules/gcp/cloud_run_service"

  project               = var.project
  region                = var.region
  name                  = "admin-api"
  image                 = var.images["admin-api"]
  service_account_email = module.sa["admin-api"].email
  container_port        = 8080
  cpu                   = "1"
  memory                = "512Mi"
  max_instances         = 1
  ingress               = "INGRESS_TRAFFIC_ALL"
  deletion_protection   = false
}

module "admin_api_access" {
  source = "../modules/gcp/admin_api_access"

  project                       = var.project
  region                        = var.region
  service_name                  = module.admin_api.name
  operator_principals           = var.operator_principals
  deploy_service_account_member = var.deploy_service_account_member
}

module "job_ingest" {
  source = "../modules/gcp/cloud_run_job"

  project               = var.project
  region                = var.region
  name                  = "job-ingest"
  image                 = var.images["job-ingest"]
  service_account_email = module.sa["job-ingest"].email
  cpu                   = "1"
  memory                = "512Mi"
  timeout_seconds       = 600
  otlp_endpoint         = var.otlp_endpoint
  deletion_protection   = false

  schedule = var.ingest_schedule == null ? null : {
    cron                  = var.ingest_schedule.cron
    time_zone             = var.ingest_schedule.time_zone
    service_account_email = module.sa_scheduler.email
  }
}

module "job_summarize" {
  source = "../modules/gcp/cloud_run_job"

  project               = var.project
  region                = var.region
  name                  = "job-summarize"
  image                 = var.images["job-summarize"]
  service_account_email = module.sa["job-summarize"].email
  cpu                   = "1"
  memory                = "512Mi"
  timeout_seconds       = 600
  otlp_endpoint         = var.otlp_endpoint
  deletion_protection   = false
}

module "job_exports" {
  source = "../modules/gcp/cloud_run_job"

  project               = var.project
  region                = var.region
  name                  = "job-exports"
  image                 = var.images["job-exports"]
  service_account_email = module.sa["job-exports"].email
  cpu                   = "1"
  memory                = "512Mi"
  timeout_seconds       = 600
  otlp_endpoint         = var.otlp_endpoint
  deletion_protection   = false
}

# API edge: only read-api is routed. admin-api is never listed here.
module "edge" {
  source = "../modules/gcp/firebase_hosting_edge"

  project       = var.project
  site_id       = "example-edge"
  custom_domain = var.api_domain

  rewrites = [{
    glob       = "/v1/**"
    service_id = module.read_api.name
    region     = var.region
  }]

  headers = [{
    glob          = "/v1/**"
    cache_control = var.edge_cache_control
  }]
}

# M2: key ring and keys. IAM is per key; read-api and job-batcher get none.
# A real dev stack adds a second instance (another key_ring_name) for the conformance suite.
module "kms" {
  source = "../modules/gcp/kms_keys"

  project       = var.project
  location      = var.region
  key_ring_name = "example-ring"

  key_access = {
    "k-signal"     = { sign = [module.sa["write-api"].member, module.sa["job-rekey"].member] }
    "k-reviewer"   = { sign = [module.sa["write-api"].member, module.sa["job-rekey"].member] }
    "k-identity"   = { sign = [module.sa["write-api"].member] }
    "k-author"     = { sign = [module.sa["write-api"].member] }
    "k-rate"       = { sign = [module.sa["write-api"].member] }
    "k-my-signals" = { encrypt_decrypt = [module.sa["write-api"].member, module.sa["job-rekey"].member], decrypt = [module.sa["job-notify"].member] }
    "k-push"       = { encrypt_decrypt = [module.sa["write-api"].member, module.sa["job-rekey"].member], decrypt = [module.sa["job-notify"].member] }
  }
}

# Secret shells only. The operator adds every value by hand; Neon is created by hand too.
module "secrets" {
  source = "../modules/gcp/secret"

  project = var.project

  secrets = {
    "postgres-dsn" = { accessors = [
      module.sa["write-api"].member,
      module.sa["job-batcher"].member,
      module.sa["job-notify"].member,
      module.sa["job-rekey"].member,
    ] }
    "google-client-secret" = { accessors = [module.sa["write-api"].member] }
    "facebook-app-secret"  = { accessors = [module.sa["write-api"].member] }
    "vapid-private-key"    = { accessors = [module.sa["job-notify"].member] }
  }
}

# Units read secrets themselves by reference (workload identity), so secret_env is unused.
module "write_api" {
  source = "../modules/gcp/cloud_run_service"

  project               = var.project
  region                = var.region
  name                  = "write-api"
  image                 = var.images["write-api"]
  service_account_email = module.sa["write-api"].email
  container_port        = 8080
  cpu                   = "1"
  memory                = "512Mi"
  max_instances         = 2
  ingress               = "INGRESS_TRAFFIC_ALL"
  allow_unauthenticated = true # public invoker: Firebase Hosting calls it without IAM
  deletion_protection   = false

  env = {
    GCP_PROJECT                     = var.project
    GCS_BUCKET                      = var.bucket_names["documents"]
    WEB_ORIGIN                      = var.web_origin
    PUBLIC_URL                      = "https://${var.account_domain}"
    GOOGLE_CLIENT_ID                = "example-google-client-id"
    FACEBOOK_APP_ID                 = "example-facebook-app-id"
    KMS_KEY_RING                    = module.kms.key_ring_id
    KMS_KEY_VERSION                 = "1"
    KMS_OLDEST_KEY_VERSION          = "1"
    KMS_OLDEST_IDENTITY_KEY_VERSION = "1"
    VAPID_PUBLIC_KEY                = "example-vapid-public-key"
    GOOGLE_CLIENT_SECRET_REF        = module.secrets.version_refs["google-client-secret"]
    FACEBOOK_APP_SECRET_REF         = module.secrets.version_refs["facebook-app-secret"]
    POSTGRES_DSN_SECRET_REF         = module.secrets.version_refs["postgres-dsn"]
  }
}

module "job_batcher" {
  source = "../modules/gcp/cloud_run_job"

  project               = var.project
  region                = var.region
  name                  = "job-batcher"
  image                 = var.images["job-batcher"]
  service_account_email = module.sa["job-batcher"].email
  cpu                   = "1"
  memory                = "512Mi"
  timeout_seconds       = 600
  otlp_endpoint         = var.otlp_endpoint
  deletion_protection   = false

  env = {
    GCP_PROJECT             = var.project
    POSTGRES_DSN_SECRET_REF = module.secrets.version_refs["postgres-dsn"]
  }

  schedule = {
    cron                  = var.batcher_schedule.cron
    time_zone             = var.batcher_schedule.time_zone
    service_account_email = module.sa_scheduler.email
  }
}

module "job_notify" {
  source = "../modules/gcp/cloud_run_job"

  project               = var.project
  region                = var.region
  name                  = "job-notify"
  image                 = var.images["job-notify"]
  service_account_email = module.sa["job-notify"].email
  cpu                   = "1"
  memory                = "512Mi"
  timeout_seconds       = 300
  otlp_endpoint         = var.otlp_endpoint
  deletion_protection   = false

  env = {
    GCP_PROJECT                  = var.project
    GCS_BUCKET                   = var.bucket_names["documents"]
    KMS_KEY_RING                 = module.kms.key_ring_id
    KMS_KEY_VERSION              = "1"
    VAPID_PUBLIC_KEY             = "example-vapid-public-key"
    VAPID_SUBJECT                = "mailto:operator@example.invalid"
    POSTGRES_DSN_SECRET_REF      = module.secrets.version_refs["postgres-dsn"]
    VAPID_PRIVATE_KEY_SECRET_REF = module.secrets.version_refs["vapid-private-key"]
  }

  schedule = {
    cron                  = var.notify_schedule.cron
    time_zone             = var.notify_schedule.time_zone
    service_account_email = module.sa_scheduler.email
  }
}

# No schedule: the operator runs it during a key rotation (internal/adapters/kmsgcp/AGENTS.md).
module "job_rekey" {
  source = "../modules/gcp/cloud_run_job"

  project               = var.project
  region                = var.region
  name                  = "job-rekey"
  image                 = var.images["job-rekey"]
  service_account_email = module.sa["job-rekey"].email
  cpu                   = "1"
  memory                = "512Mi"
  timeout_seconds       = 3600
  otlp_endpoint         = var.otlp_endpoint
  deletion_protection   = false

  env = {
    KMS_KEY_RING            = module.kms.key_ring_id
    KMS_KEY_VERSION         = "1"
    KMS_OLDEST_KEY_VERSION  = "1"
    POSTGRES_DSN_SECRET_REF = module.secrets.version_refs["postgres-dsn"]
  }
}

# write-api edge: its own Hosting site on account.<domain>. Never cached: no-store.
# Hosting forwards only the __session cookie to Cloud Run and rewrites time out at 60 s.
module "edge_account" {
  source = "../modules/gcp/firebase_hosting_edge"

  project       = var.project
  site_id       = "example-account-edge"
  custom_domain = var.account_domain

  rewrites = [{
    glob       = "/**"
    service_id = module.write_api.name
    region     = var.region
  }]

  headers = [{
    glob          = "/**"
    cache_control = "private, no-store"
  }]
}
