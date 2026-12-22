variable "environment" {
  description = "The name of the environment, such as `stg`, which starts the names of the schedule group and of the role of Scheduler, as it starts the names of the other roles of the context."
  type        = string
}

variable "name" {
  description = "The name of the context, such as `reservation`. The schedule group of its jobs is `<environment>-<name>`, its dead-letter queue is `<name>-jobs-undelivered`, and the role with which Scheduler sends is `<environment>-<name>-scheduler`."
  type        = string
}

variable "jobs" {
  description = <<-EOT
    The jobs of the first way of TPL-0036, by name, such as `remind-organizers`: each is a schedule of EventBridge Scheduler that puts a message on the queue of the context, which its consumer runs.
    `schedule` is an expression of `rate` or `cron`, such as `rate(5 minutes)` or `cron(0 3 * * ? *)`; `time_zone` is the time zone of a cron expression, a name of the IANA database such as `Asia/Tokyo`, and UTC without it.
    The message is the envelope that `message.json.tftpl` writes, in which Scheduler puts the time for which the invocation was scheduled; the consumer makes the id of its fact from the job and that time (backend/internal/platform/job).
  EOT
  type = map(object({
    schedule  = string
    time_zone = optional(string)
  }))

  validation {
    condition     = length(var.jobs) > 0
    error_message = "The module schedules one job at least: a context without jobs does not call it."
  }

  validation {
    condition     = alltrue([for name in keys(var.jobs) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", name)) && length(name) <= 64])
    error_message = "The name of a job is in lowercase letters, digits, and single hyphens, starts with a letter, and has 64 characters at most, such as remind-organizers."
  }

  # The forms of Scheduler for a recurring schedule; the six fields of a cron
  # expression are left to Scheduler.
  validation {
    condition     = alltrue([for job in values(var.jobs) : can(regex("^(rate\\((1 (minute|hour|day)|[1-9][0-9]* (minutes|hours|days))\\)|cron\\([^()]+\\))$", job.schedule))])
    error_message = "Give the schedule of a job as rate(<n> <unit>), such as rate(5 minutes) or rate(1 hour), or as cron(<fields>), such as cron(0 3 * * ? *)."
  }

  validation {
    condition     = alltrue([for job in values(var.jobs) : job.time_zone == null || startswith(job.schedule, "cron(")])
    error_message = "A time zone is for a cron expression: a rate counts from the creation of the schedule, whatever the zone."
  }

  # The shape of a name of the IANA database, as for the working hours of
  # infra/modules/context-service; whether the zone exists is left to
  # Scheduler.
  validation {
    condition     = alltrue([for job in values(var.jobs) : job.time_zone == null || can(regex("^(UTC|[A-Z][A-Za-z]+(/[A-Za-z0-9_+-]+){1,2})$", job.time_zone))])
    error_message = "Give the time zone of a job as a name of the IANA database, such as Asia/Tokyo or UTC."
  }
}

variable "queue_arn" {
  description = "The ARN of the queue of the context, from which its consumer reads its events: the target of every schedule, and the one queue on which the role of Scheduler may send beside the dead-letter queue of the schedules."
  type        = string
}

variable "retry_maximum_event_age_seconds" {
  description = "For how long, in seconds, Scheduler tries again to hand an invocation to the queue before it keeps the invocation in the dead-letter queue: from 60 to 86400. The default is an hour. A job of this way runs every few minutes to every hour, and decides by the clock what to do, so a later invocation does the work of one that came late; an invocation that is an hour late is no longer worth sending, while one that SQS refused for a fault of minutes still arrives. The API reference of RetryPolicy of Scheduler gives the ranges and no default, so the module sets the policy itself (TPL-0036)."
  type        = number
  default     = 3600
  nullable    = false

  validation {
    condition     = var.retry_maximum_event_age_seconds >= 60 && var.retry_maximum_event_age_seconds <= 86400 && floor(var.retry_maximum_event_age_seconds) == var.retry_maximum_event_age_seconds
    error_message = "Scheduler tries again for a whole number of seconds, from 60 to 86400."
  }
}

variable "retry_maximum_attempts" {
  description = "How often, at most, Scheduler tries again to hand an invocation to the queue, from 0 to 185: it stops at this number or at `retry_maximum_event_age_seconds`, whichever comes first. The default is the most that Scheduler allows, so that the age ends the tries, and a fault of SQS that lasts minutes does not use up the attempts first."
  type        = number
  default     = 185
  nullable    = false

  validation {
    condition     = var.retry_maximum_attempts >= 0 && var.retry_maximum_attempts <= 185 && floor(var.retry_maximum_attempts) == var.retry_maximum_attempts
    error_message = "Scheduler tries again a whole number of times, from 0 to 185."
  }
}
