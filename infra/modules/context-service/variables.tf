variable "environment" {
  description = "The name of the environment, such as `stg`. The task definitions, the roles, the log group, and the security group of the context are named after it."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]*$", var.environment))
    error_message = "The name of the environment is in lowercase letters, digits, and hyphens, and starts with a letter, such as stg."
  }
}

variable "name" {
  description = "The name of the context, such as `reservation`: the name of its command in `backend/cmd/`. The service of its API has this name, and the other contexts call the API at `http://<name>:8080`."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", var.name))
    error_message = "The name of a context is in lowercase letters, digits, and single hyphens, and starts with a letter, such as reservation."
  }

  # The longest name of the module: the role that starts the tasks. IAM
  # allows 64 characters.
  validation {
    condition     = length("${var.environment}-${var.name}-execution") <= 64
    error_message = "The names of the environment and the context together are too long: \"<environment>-<name>-execution\", the name of a role, must fit in 64 characters."
  }
}

variable "image" {
  description = "The image that every process of the context runs, with a tag or a digest, such as `<account>.dkr.ecr.<region>.amazonaws.com/reservation:<tag>`: built from `backend/Dockerfile` with the build argument CONTEXT, and pushed to a repository of the module registry."
  type        = string

  validation {
    condition     = can(regex("^[^\\s:@]+(:[0-9]+)?/[^\\s:@]+(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[0-9a-f]{64})$", var.image))
    error_message = "Name the image with its registry, its repository, and a tag or a digest, such as 123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/reservation:1.2.0."
  }
}

variable "repository_arn" {
  description = "The ARN of the Amazon ECR repository of the image: `repository_arns` of the module registry. The tasks may pull from this repository and from that of the collector alone."
  type        = string
}

variable "collector" {
  description = <<-EOT
    The collector of OpenTelemetry that runs beside the process in every task, as a second container (TPL-0035).
    `image` is its image with a tag or a digest, built from `infra/collector/` and pushed to the repository `collector` of the module registry, and `repository_arn` the ARN of that repository: `repository_arns` of the module registry.
    `memory_reservation` is the MiB of memory that the container reserves, and `memory` the most that it may use, from which the collector takes its limits (infra/collector/config.yaml). The collector of the contrib distribution holds about 40 MiB at rest; 64 and 128 leave room for the spans of a burst. Both come out of the memory of the task, beside the process and the proxy of ECS Service Connect.
  EOT
  type = object({
    image              = string
    repository_arn     = string
    memory_reservation = optional(number, 64)
    memory             = optional(number, 128)
  })

  validation {
    condition     = can(regex("^[^\\s:@]+(:[0-9]+)?/[^\\s:@]+(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[0-9a-f]{64})$", var.collector.image))
    error_message = "Name the image of the collector with its registry, its repository, and a tag or a digest, such as 123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef."
  }

  validation {
    condition     = var.collector.memory_reservation >= 6 && var.collector.memory > var.collector.memory_reservation
    error_message = "The collector reserves at least 6 MiB, the least that Docker allows a container, and may use more than it reserves: memory is greater than memory_reservation."
  }

  validation {
    condition = alltrue([
      for memory in concat(
        var.api == null ? [] : [var.api.memory],
        [for worker in values(var.workers) : worker.memory],
        [for job in values(var.jobs) : coalesce(job.memory, 512) if job.way == "task"],
      ) : var.collector.memory < memory
    ])
    error_message = "The collector may use less memory than its task has, so that the process and the proxy of Service Connect keep some: give the collector less memory, or the tasks more."
  }
}

variable "cluster_arn" {
  description = "The ARN of the ECS cluster: `cluster_arn` of the module platform."
  type        = string
}

variable "namespace_arn" {
  description = "The ARN of the namespace of ECS Service Connect: `namespace_arn` of the module platform."
  type        = string
}

variable "vpc_id" {
  description = "The ID of the VPC: `vpc_id` of the module network."
  type        = string
}

variable "subnet_ids" {
  description = "The IDs of the private subnets in which the tasks run: `private_subnet_ids` of the module network."
  type        = list(string)

  validation {
    condition     = length(var.subnet_ids) > 0
    error_message = "Name at least one private subnet."
  }
}

variable "services_security_group_id" {
  description = "The ID of the security group that every task of every service joins, through which it reaches AWS: `services_security_group_id` of the module platform."
  type        = string
}

variable "calls" {
  description = <<-EOT
    The APIs of other contexts that the processes of this context may call, by the name of their context, each with the ID of the security group of that context: `security_group_id` of its unit, such as `{ facility = "sg-0123456789abcdef0" }`.
    The unit passes the APIs that `infra/callers/<name>.gen.json` lists: `make gen` writes it from `x-callers` of the API documents, and an API is there when its document names this context (TPL-0033).
    For each, the module lets the group of this context send to port 8080 of the group of that API, and the group of that API accept port 8080 from the group of this context. No other rule lets a task of this context reach an API, or a task of another context reach the API of this one.
  EOT
  type        = map(string)
  default     = {}

  validation {
    condition     = alltrue([for name in keys(var.calls) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", name))])
    error_message = "Name each API by its context, in lowercase letters, digits, and single hyphens, such as facility."
  }

  validation {
    condition     = !contains(keys(var.calls), var.name)
    error_message = "A context does not call its own API."
  }
}

variable "database" {
  description = <<-EOT
    The database of the context.
    `security_group_id` is the security group of the database: the module allows PostgreSQL (5432) from the tasks of the context into it.
    `secret_arn` is the ARN of a secret of Secrets Manager whose value is JSON with the key `url`, the URL of the runtime role of the context, which the processes get as DATABASE_URL.
    `kms_key_arn` is the ARN of the customer managed key of AWS KMS that encrypts the secret, if one does; null for the key that AWS manages for Secrets Manager.
    `has_reader` says whether the database has a reader: `has_reader` of the module database. Then the processes also get the key `read_url` of the secret, the URL of the reader endpoint, as DATABASE_READ_URL, for the reads that a use case lets go stale (TPL-0032). False by default: without a reader, the processes read from the writer through DATABASE_URL alone.
  EOT
  type = object({
    security_group_id = string
    secret_arn        = string
    kms_key_arn       = optional(string)
    has_reader        = optional(bool, false)
  })
}

variable "api" {
  description = <<-EOT
    The API of the context, or null for a context without one, such as Notification.
    The API runs as the ECS service `<name>`, from the image with no command, and the other services call it at `http://<name>:8080`.
    `cpu` and `memory` are those of one task, in CPU units and MiB, as Fargate allows them; the proxy of ECS Service Connect runs in the task too.
    `secrets` are the secrets of the API beyond that of the database, from the name of a variable to what ECS reads into it when a task starts (`valueFrom`): the ARN of a secret of Secrets Manager, or `<ARN>:<key>::` for one key of a JSON secret. The unit passes the public keys of the callers of the API, with which it verifies their tokens, and the private key of the context when the API calls another, from the module keys (TPL-0030).
  EOT
  type = object({
    desired_count = optional(number, 1)
    cpu           = optional(number, 256)
    memory        = optional(number, 512)
    secrets       = optional(map(string), {})
  })
  default = null

  validation {
    condition     = var.api == null || try(var.api.desired_count >= 0 && floor(var.api.desired_count) == var.api.desired_count, false)
    error_message = "The desired count of the API is a whole number, 0 or more."
  }

  validation {
    condition = var.api == null || try(
      contains([256, 512, 1024, 2048, 4096, 8192, 16384], var.api.cpu)
      && var.api.memory >= 2 * var.api.cpu && var.api.memory <= 8 * var.api.cpu,
      false,
    )
    error_message = "Fargate runs a task with 256, 512, 1024, 2048, 4096, 8192, or 16384 CPU units, and with two to eight MiB of memory for each CPU unit, such as cpu = 256 and memory = 512."
  }

  validation {
    condition     = var.api == null || try(alltrue([for name, value_from in var.api.secrets : can(regex(local.secret_name_pattern, name)) && can(regex(local.secret_value_pattern, value_from))]), false)
    error_message = "Name each secret of the API as the variable that it reads, in uppercase letters, digits, and underscores, such as API_TOKEN_SIGNING_KEY, and give the ARN of a secret of Secrets Manager, or <ARN>:<key>:: for one key of a JSON secret: the execution role may read nothing else."
  }

  validation {
    condition     = var.api == null || try(length(setintersection(keys(var.api.secrets), concat(local.module_variables, keys(var.environment_variables)))) == 0, false)
    error_message = "A secret of the API has the name of a variable that the module sets or that environment_variables holds: ${var.api == null ? "" : join(", ", sort(setintersection(keys(var.api.secrets), concat(local.module_variables, keys(var.environment_variables)))))}."
  }
}

variable "workers" {
  description = <<-EOT
    The workers of the context, by name, such as `relay`: processes that serve no requests (TPL-0014). Each runs as the ECS service `<name>-<key>`, from the image of the context.
    `command` is the arguments of the image, such as `["relay"]`; an empty list runs the image as it is, as the worker of Notification does.
    `cpu` and `memory` are those of one task, in CPU units and MiB, as Fargate allows them; the proxy of ECS Service Connect runs in the task too.
    `secrets` are the secrets of the worker beyond that of the database, as for the API: the private key of the context, from the module keys, for a worker that calls an API (TPL-0030). A worker that calls none, such as a relay, gets none.
  EOT
  type = map(object({
    command       = list(string)
    desired_count = optional(number, 1)
    cpu           = optional(number, 256)
    memory        = optional(number, 512)
    secrets       = optional(map(string), {})
  }))
  default = {}

  validation {
    condition     = alltrue([for key in keys(var.workers) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", key))])
    error_message = "The name of a worker is in lowercase letters, digits, and single hyphens, and starts with a letter, such as relay."
  }

  validation {
    condition     = alltrue([for worker in values(var.workers) : worker.desired_count >= 0 && floor(worker.desired_count) == worker.desired_count])
    error_message = "The desired count of a worker is a whole number, 0 or more."
  }

  validation {
    condition = alltrue([
      for worker in values(var.workers) :
      contains([256, 512, 1024, 2048, 4096, 8192, 16384], worker.cpu)
      && worker.memory >= 2 * worker.cpu && worker.memory <= 8 * worker.cpu
    ])
    error_message = "Fargate runs a task with 256, 512, 1024, 2048, 4096, 8192, or 16384 CPU units, and with two to eight MiB of memory for each CPU unit, such as cpu = 256 and memory = 512."
  }

  validation {
    condition = alltrue([
      for worker in values(var.workers) : alltrue([
        for name, value_from in worker.secrets :
        can(regex(local.secret_name_pattern, name)) && can(regex(local.secret_value_pattern, value_from))
      ])
    ])
    error_message = "Name each secret of a worker as the variable that it reads, in uppercase letters, digits, and underscores, such as API_TOKEN_SIGNING_KEY, and give the ARN of a secret of Secrets Manager, or <ARN>:<key>:: for one key of a JSON secret: the execution role may read nothing else."
  }

  validation {
    condition     = alltrue([for worker in values(var.workers) : length(setintersection(keys(worker.secrets), concat(local.module_variables, keys(var.environment_variables)))) == 0])
    error_message = "A secret of a worker has the name of a variable that the module sets or that environment_variables holds: ${join(", ", sort(distinct(flatten([for worker in values(var.workers) : setintersection(keys(worker.secrets), concat(local.module_variables, keys(var.environment_variables)))]))))}."
  }
}

variable "jobs" {
  description = <<-EOT
    The jobs of the context, by name, such as `remind-organizers`: the scheduled work that a schedule of Amazon EventBridge Scheduler starts (TPL-0036). The unit reads them from `<context>.jobs.json` beside it, which lint-arch compares with the list of jobs of the command of the context (rule `arch/job-list`). The module creates the schedule of each job, with its retry policy, the dead-letter queue of the schedules, and the role with which Scheduler acts (infra/modules/job-schedules).
    `schedule` is an expression of `rate` or `cron`, such as `rate(5 minutes)`, and `time_zone` the time zone of a cron expression, a name of the IANA database, UTC without it.
    `way` is how the job runs. `queue`, the first way, puts a message on the queue of the subscription of the context, which its consumer runs: a context with such a job has a subscription and a worker that consumes its queue. `task`, the second way, starts a task of its own, from the task definition `<environment>-<name>-job-<job>`, which runs the image of the context with the arguments `job <job>`, the mode job of its command; the rule of the failed jobs of infra/modules/monitoring sends each such task that fails to the topic of the alarms.
    `cpu` and `memory` are those of the task of a job of the way task, as for a worker, 256 CPU units and 512 MiB by default; a job of the way queue runs in the consumer, and takes neither.
  EOT
  type = map(object({
    schedule  = string
    time_zone = optional(string)
    way       = string
    cpu       = optional(number)
    memory    = optional(number)
  }))
  default  = {}
  nullable = false

  validation {
    condition     = alltrue([for job in values(var.jobs) : contains(["queue", "task"], job.way)])
    error_message = "A job runs in the way queue, through the queue of the context, or in the way task, as a task of its own (TPL-0036)."
  }

  # Here rather than on workers, since this input reads workers already, and
  # Terraform refuses two inputs whose validations read each other.
  validation {
    condition     = var.api != null || length(var.workers) > 0 || anytrue([for job in values(var.jobs) : job.way == "task"])
    error_message = "A context runs an API, a worker, or a job of the way task, or more than one of them."
  }

  validation {
    condition     = alltrue([for job in values(var.jobs) : job.way != "queue"]) || (var.subscription != null && length(var.workers) > 0)
    error_message = "A job of the way queue needs a consumer: a subscription, whose queue the schedule sends to, and a worker that consumes it, in a mode consumer of the command of the context (TPL-0036)."
  }

  validation {
    condition     = alltrue([for job in values(var.jobs) : job.way == "task" || (job.cpu == null && job.memory == null)])
    error_message = "A job of the way queue runs in the consumer of the context, whose worker has the size of its task: give cpu and memory to a job of the way task alone."
  }

  validation {
    condition = alltrue([
      for job in values(var.jobs) :
      contains([256, 512, 1024, 2048, 4096, 8192, 16384], coalesce(job.cpu, 256))
      && coalesce(job.memory, 512) >= 2 * coalesce(job.cpu, 256) && coalesce(job.memory, 512) <= 8 * coalesce(job.cpu, 256)
      if job.way == "task"
    ])
    error_message = "Fargate runs a task with 256, 512, 1024, 2048, 4096, 8192, or 16384 CPU units, and with two to eight MiB of memory for each CPU unit, such as cpu = 256 and memory = 512."
  }

  validation {
    condition     = alltrue([for name, job in var.jobs : !contains(keys(var.workers), "job-${name}") if job.way == "task"])
    error_message = "A worker named job-<job> would have the task definition of the job <job> of the way task: give the worker another name."
  }
}

variable "job_secrets" {
  description = "The secrets of every job of the way task beyond that of the database, as for a worker: the private key of the context, from the module keys, for a job that calls an API (TPL-0030). A job that calls none gets none, the default."
  type        = map(string)
  default     = {}
  nullable    = false

  validation {
    condition     = alltrue([for name, value_from in var.job_secrets : can(regex(local.secret_name_pattern, name)) && can(regex(local.secret_value_pattern, value_from))])
    error_message = "Name each secret of the jobs as the variable that it reads, in uppercase letters, digits, and underscores, such as API_TOKEN_SIGNING_KEY, and give the ARN of a secret of Secrets Manager, or <ARN>:<key>:: for one key of a JSON secret: the execution role may read nothing else."
  }

  validation {
    condition     = length(setintersection(keys(var.job_secrets), concat(local.module_variables, keys(var.environment_variables)))) == 0
    error_message = "A secret of the jobs has the name of a variable that the module sets or that environment_variables holds: ${join(", ", sort(setintersection(keys(var.job_secrets), concat(local.module_variables, keys(var.environment_variables)))))}."
  }
}

variable "working_hours" {
  description = <<-EOT
    The working hours of the environment (TPL-0034), or null for an environment whose services run all the time. The unit passes `working_hours` of env.hcl, and the variable has no default, so that no unit leaves it out.
    `days` are the days of the week on which the hours start, from `MON` to `SUN`; `start` and `end` are times of the same day, `HH:MM`; `time_zone` is the name of a time zone of the IANA database, such as `Asia/Tokyo`: Application Auto Scaling takes the canonical names that Joda-Time knows.
    Every service of the context then gets a scalable target of Application Auto Scaling and two scheduled actions: `<service>-stop` sets it to no task at the end of the hours, every day, and `<service>-start` sets it back to its desired count at the start, on the days. In a time zone with daylight saving time, AWS moves the actions with the clock; the documentation does not say what an action does at a time that the change skips or repeats, so keep both times out of those hours.
  EOT
  type = object({
    days      = list(string)
    start     = string
    end       = string
    time_zone = string
  })

  validation {
    condition = var.working_hours == null ? true : (
      length(var.working_hours.days) > 0
      && length(distinct(var.working_hours.days)) == length(var.working_hours.days)
      && alltrue([for day in var.working_hours.days : contains(["MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN"], day)])
    )
    error_message = "Name the days of the working hours as MON, TUE, WED, THU, FRI, SAT, or SUN, at least one, and each once."
  }

  validation {
    condition     = var.working_hours == null ? true : alltrue([for time in [var.working_hours.start, var.working_hours.end] : can(regex("^([01][0-9]|2[0-3]):[0-5][0-9]$", time))])
    error_message = "Give the start and the end of the working hours as HH:MM, from 00:00 to 23:59, such as 08:00."
  }

  validation {
    condition     = var.working_hours == null ? true : try(tonumber(replace(var.working_hours.start, ":", "")) < tonumber(replace(var.working_hours.end, ":", "")), false)
    error_message = "The working hours end after they start, on the same day."
  }

  # The shape of a name of the IANA database: an area and a location, such as
  # Asia/Tokyo or America/Argentina/Buenos_Aires, or UTC. Whether the zone
  # exists is left to Application Auto Scaling, which takes the canonical
  # names of the zones that Joda-Time knows.
  validation {
    condition     = var.working_hours == null ? true : can(regex("^(UTC|[A-Z][A-Za-z]+(/[A-Za-z0-9_+-]+){1,2})$", var.working_hours.time_zone))
    error_message = "Give the time zone of the working hours as a name of the IANA database, such as Asia/Tokyo or UTC."
  }
}

variable "environment_variables" {
  description = "Environment variables of every process of the context, such as `{ FACILITY_API_URL = \"http://facility:8080\" }`. The module sets AWS_REGION, DATABASE_URL and DATABASE_READ_URL (from the secret), EVENT_BUS_NAME (when the context publishes events), EVENTS_QUEUE_URL (with a subscription), and OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_TRACES_SAMPLER, and OTEL_TRACES_SAMPLER_ARG (for the collector and `trace_sampling_ratio`) itself. A secret belongs in Secrets Manager and in the `secrets` of its process, not here: the values are plain in the task definition."
  type        = map(string)
  default     = {}

  validation {
    condition     = length(setintersection(keys(var.environment_variables), local.module_variables)) == 0
    error_message = "The module sets ${join(", ", local.module_variables)} itself; DATABASE_URL and DATABASE_READ_URL come from the secret of the database, and the variables of OpenTelemetry from the collector and trace_sampling_ratio."
  }
}

variable "trace_sampling_ratio" {
  description = "The share of the traces that the processes keep, from 0 to 1, such as `1` for all of them: `trace_sampling_ratio` of `env.hcl`. A process keeps a trace that starts in it at this ratio, and follows the decision of its caller for a trace that comes with a parent (the sampler `parentbased_traceidratio` of OpenTelemetry), so that a trace is kept whole or not at all. The web front end, where most traces start, keeps the same share."
  type        = number

  validation {
    condition     = var.trace_sampling_ratio >= 0 && var.trace_sampling_ratio <= 1
    error_message = "The share of the traces is a number from 0 to 1, such as 0.1 for a tenth of them."
  }
}

variable "event_bus" {
  description = "The event bus of the environment: `event_bus` of the module platform."
  type = object({
    name = string
    arn  = string
  })
}

variable "publishes_events" {
  description = "Whether the context publishes integration events (TPL-0013). When true, the processes get EVENT_BUS_NAME, and the role of the tasks may put events on the bus and describe it: the relay checks at its start that the bus exists."
  type        = bool
  default     = false
}

variable "subscription" {
  description = <<-EOT
    The events that the context consumes, or null for a context that consumes none (TPL-0013).
    `sources` are the CloudEvents `source` of each publishing context, such as `/contexts/reservation`, and `event_types` the CloudEvents `type` of each event, such as `reservation.ReservationConfirmed.v1`.
    `retention_days` is for how many days the context keeps what it receives, which its queues follow; without it, they keep a message for 14 days.
    `make gen` writes all three from the AsyncAPI document of the context (TPL-0031).
    The module creates the queue of the context with the module event-subscription, gives the processes its URL as EVENTS_QUEUE_URL, and lets the role of the tasks receive and delete its messages.
  EOT
  type = object({
    sources        = list(string)
    event_types    = list(string)
    retention_days = optional(number)
  })
  default = null

  validation {
    condition     = var.subscription == null || try(length(var.subscription.sources) > 0 && length(var.subscription.event_types) > 0, false)
    error_message = "A subscription names at least one source and one type of event."
  }
}

variable "iam_statements" {
  description = "More permissions of the role of the tasks, beyond the events and the queue, such as `[{ actions = [\"ses:SendEmail\"], resources = [\"<ARN of the identity>\"] }]` for a context that sends mail through Amazon SES."
  type = list(object({
    actions   = list(string)
    resources = list(string)
  }))
  default = []

  validation {
    condition     = alltrue([for statement in var.iam_statements : length(statement.actions) > 0 && length(statement.resources) > 0])
    error_message = "A statement names at least one action and one resource."
  }
}

variable "cpu_architecture" {
  description = "The CPU architecture of the image: `X86_64` or `ARM64`. Fargate on ARM64 (Graviton) costs less for the same size of task."
  type        = string
  default     = "X86_64"

  validation {
    condition     = contains(["X86_64", "ARM64"], var.cpu_architecture)
    error_message = "Choose X86_64 or ARM64."
  }
}

variable "log_retention_days" {
  description = "How many days CloudWatch Logs keeps the logs of the context. 0 keeps them for ever."
  type        = number
  default     = 30

  validation {
    condition     = contains([0, 1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653], var.log_retention_days)
    error_message = "CloudWatch Logs accepts 0 or one of 1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, and 3653 days."
  }
}
