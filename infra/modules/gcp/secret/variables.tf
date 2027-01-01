variable "project" {
  type        = string
  description = "Project that owns the secrets."
}

variable "secrets" {
  type = map(object({
    accessors = optional(set(string), [])
  }))
  description = "Secret shells by secret id (for example the Postgres DSN, OAuth client secrets, the VAPID private key). accessors are IAM members granted roles/secretmanager.secretAccessor on that secret only. Values are never in code: the operator adds each version by hand."
  default     = {}
}
