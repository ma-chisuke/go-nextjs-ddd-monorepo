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
    The jobs of the context, by name, such as `remind-organizers`: each is a schedule of EventBridge Scheduler (TPL-0036).
    `schedule` is an expression of `rate` or `cron`, such as `rate(5 minutes)` or `cron(0 3 * * ? *)`; `time_zone` is the time zone of a cron expression, a name of the IANA database such as `Asia/Tokyo`, and UTC without it.
    `way` is how the schedule starts the job. `queue`, the first way, puts a message on the queue of the context, `queue_arn`, which its consumer runs: the message is the envelope that `message.json.tftpl` writes, in which Scheduler puts the time for which the invocation was scheduled; the consumer makes the id of its fact from the job and that time (backend/internal/platform/job). `task`, the second way, starts a task of the task definition of the job, which `tasks` names.
  EOT
  type = map(object({
    schedule  = string
    time_zone = optional(string)
    way       = optional(string, "queue")
  }))

  validation {
    condition     = length(var.jobs) > 0
    error_message = "The module schedules one job at least: a context without jobs does not call it."
  }

  validation {
    condition     = alltrue([for job in values(var.jobs) : contains(["queue", "task"], job.way)])
    error_message = "A job runs in the way queue, through the queue of the context, or in the way task, as a task of its own (TPL-0036)."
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
  description = "The ARN of the queue of the context, from which its consumer reads its events: the target of the schedule of each job of the way queue, and the one queue on which the role of Scheduler may send beside the dead-letter queue of the schedules. Null for a context without such a job."
  type        = string
  default     = null

  validation {
    condition     = var.queue_arn != null || alltrue([for job in values(var.jobs) : job.way != "queue"])
    error_message = "A job of the way queue sends to the queue of the context: give its ARN."
  }
}

variable "tasks" {
  description = <<-EOT
    Where the jobs of the way task run, and null for a context without such a job.
    `cluster_arn` is the cluster of the environment, the target of their schedules, on which the role of Scheduler may start a task, and on no other.
    `task_definitions` holds the task definition of each such job, by the name of the job: `arn`, with its revision, which the schedule starts, and `family`, every revision of which the role may start.
    `subnet_ids` and `security_group_ids` are the private subnets and the security groups of a task, those of the services of the context; a task gets no public address.
    `role_arns` are the execution role and the role of the tasks of the context, which the role of Scheduler passes to ECS, and no other role.
  EOT
  type = object({
    cluster_arn = string
    task_definitions = map(object({
      arn    = string
      family = string
    }))
    subnet_ids         = list(string)
    security_group_ids = list(string)
    role_arns          = list(string)
  })
  default = null

  validation {
    condition     = alltrue([for name, job in var.jobs : job.way != "task" || try(contains(keys(var.tasks.task_definitions), name), false)])
    error_message = "A job of the way task starts its own task definition: give it in tasks.task_definitions, by the name of the job."
  }

  validation {
    condition     = var.tasks == null || try(length(var.tasks.subnet_ids) > 0 && length(var.tasks.security_group_ids) > 0 && length(var.tasks.role_arns) > 0, false)
    error_message = "A task of a job runs in at least one subnet and one security group, and the role of Scheduler passes at least the execution role."
  }
}

variable "retry_maximum_event_age_seconds" {
  description = "For how long, in seconds, Scheduler tries again to hand an invocation to the queue, or to start the task of a job, before it keeps the invocation in the dead-letter queue: from 60 to 86400. The default is an hour. A job of this way runs every few minutes to every hour, and decides by the clock what to do, so a later invocation does the work of one that came late; an invocation that is an hour late is no longer worth sending, while one that SQS refused for a fault of minutes still arrives. The API reference of RetryPolicy of Scheduler gives the ranges and no default, so the module sets the policy itself (TPL-0036)."
  type        = number
  default     = 3600
  nullable    = false

  validation {
    condition     = var.retry_maximum_event_age_seconds >= 60 && var.retry_maximum_event_age_seconds <= 86400 && floor(var.retry_maximum_event_age_seconds) == var.retry_maximum_event_age_seconds
    error_message = "Scheduler tries again for a whole number of seconds, from 60 to 86400."
  }
}

variable "retry_maximum_attempts" {
  description = "How often, at most, Scheduler tries again to hand an invocation to the queue, or to start the task of a job, from 0 to 185: it stops at this number or at `retry_maximum_event_age_seconds`, whichever comes first. The default is the most that Scheduler allows, so that the age ends the tries, and a fault of SQS that lasts minutes does not use up the attempts first."
  type        = number
  default     = 185
  nullable    = false

  validation {
    condition     = var.retry_maximum_attempts >= 0 && var.retry_maximum_attempts <= 185 && floor(var.retry_maximum_attempts) == var.retry_maximum_attempts
    error_message = "Scheduler tries again a whole number of times, from 0 to 185."
  }
}
