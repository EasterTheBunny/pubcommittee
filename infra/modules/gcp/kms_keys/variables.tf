variable "project" {
  type        = string
  description = "Project that owns the key ring."
}

variable "location" {
  type        = string
  description = "KMS location of the key ring (a region, same as the units that call it)."
}

variable "key_ring_name" {
  type        = string
  description = "Key ring name. Cloud KMS never deletes key rings or keys, so a name is spent for good; a second ring (the dev conformance-suite ring) is a second module instance."
}

variable "mac_key_ids" {
  type        = set(string)
  description = "Ids of MAC keys (purpose MAC, HMAC_SHA256). All share one version number; rotation is manual (see internal/adapters/kmsgcp/AGENTS.md)."
  default     = ["k-signal", "k-reviewer", "k-identity", "k-author", "k-rate"]
}

variable "encryption_key_ids" {
  type        = set(string)
  description = "Ids of symmetric encryption keys (purpose ENCRYPT_DECRYPT). Rotation is manual."
  default     = ["k-my-signals", "k-push"]
}

variable "protection_level" {
  type        = string
  description = "SOFTWARE or HSM. HSM keys cost more per key version."
  default     = "SOFTWARE"

  validation {
    condition     = contains(["SOFTWARE", "HSM"], var.protection_level)
    error_message = "protection_level must be SOFTWARE or HSM."
  }
}

variable "key_access" {
  type = map(object({
    sign            = optional(set(string), [])
    encrypt_decrypt = optional(set(string), [])
    decrypt         = optional(set(string), [])
  }))
  description = "IAM members per key id. sign (MAC keys only): roles/cloudkms.signer. encrypt_decrypt and decrypt (encryption keys only): roles/cloudkms.cryptoKeyEncrypterDecrypter and roles/cloudkms.cryptoKeyDecrypter. There is no verify role, no admin role, and no project-level grant for runtime members."
  default     = {}

  validation {
    condition     = alltrue([for k, a in var.key_access : contains(setunion(var.mac_key_ids, var.encryption_key_ids), k)])
    error_message = "key_access names a key id that is not in mac_key_ids or encryption_key_ids."
  }

  validation {
    condition     = alltrue([for k, a in var.key_access : length(a.sign) == 0 || contains(var.mac_key_ids, k)])
    error_message = "sign is only for MAC keys."
  }

  validation {
    condition     = alltrue([for k, a in var.key_access : (length(a.encrypt_decrypt) == 0 && length(a.decrypt) == 0) || contains(var.encryption_key_ids, k)])
    error_message = "encrypt_decrypt and decrypt are only for encryption keys."
  }
}
