variable "name" {
  description = "The name of the event bus. The relay of every publishing context gets it as EVENT_BUS_NAME. The archive has the same name."
  type        = string
}

variable "archive_retention_days" {
  description = "For how many days the archive keeps each event of the bus, from when it arrived; null for no archive. EventBridge reads 0 as forever, which the module refuses: the events carry personal data, which the contexts keep for a limited time (TPL-0031). The environments in AWS take it from `event_archive_retention_days` of their env.hcl, which says why. The local environment has no archive: AWS Emulator keeps nothing past a restart."
  type        = number
  default     = null

  validation {
    condition     = var.archive_retention_days == null || try(var.archive_retention_days >= 1 && floor(var.archive_retention_days) == var.archive_retention_days, false)
    error_message = "The archive keeps an event for a whole number of days, at least 1."
  }
}
