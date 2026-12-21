variable "environment" {
  description = "The name of the environment, such as `stg`. Every resource is named after it."
  type        = string
}

variable "image" {
  description = "The image of the frontend, with its tag, such as `111111111111.dkr.ecr.ap-northeast-1.amazonaws.com/web:0123456789abcdef`."
  type        = string
}

variable "repository_arn" {
  description = "The ARN of the Amazon ECR repository of the image. The task may pull from this repository and from that of the collector, and from no other."
  type        = string
}

variable "collector" {
  description = <<-EOT
    The collector of OpenTelemetry that runs beside the server in every task, as a second container (TPL-0035).
    `image` is its image with a tag or a digest, built from `infra/collector/` and pushed to the repository `collector` of the module registry, and `repository_arn` the ARN of that repository: `repository_arns` of the module registry.
    `memory_reservation` is the MiB of memory that the container reserves, and `memory` the most that it may use, from which the collector takes its limits (infra/collector/config.yaml). The collector of the contrib distribution holds about 40 MiB at rest; 64 and 128 leave room for the spans of a burst. Both come out of the memory of the task, beside the server and the proxy of ECS Service Connect.
  EOT
  type = object({
    image              = string
    repository_arn     = string
    memory_reservation = optional(number, 64)
    memory             = optional(number, 128)
  })

  validation {
    condition     = var.collector.memory_reservation >= 6 && var.collector.memory > var.collector.memory_reservation
    error_message = "The collector reserves at least 6 MiB, the least that Docker allows a container, and may use more than it reserves: memory is greater than memory_reservation."
  }

  validation {
    condition     = var.collector.memory < var.memory
    error_message = "The collector may use less memory than its task has, so that the server and the proxy of Service Connect keep some: give the collector less memory, or the task more."
  }
}

variable "trace_sampling_ratio" {
  description = "The share of the traces that the server keeps, from 0 to 1, such as `1` for all of them: `trace_sampling_ratio` of `env.hcl`. The server keeps a trace that starts in it at this ratio, and follows the decision of its caller for a trace that comes with a parent (the sampler `parentbased_traceidratio` of OpenTelemetry), so that a trace is kept whole or not at all."
  type        = number

  validation {
    condition     = var.trace_sampling_ratio >= 0 && var.trace_sampling_ratio <= 1
    error_message = "The share of the traces is a number from 0 to 1, such as 0.1 for a tenth of them."
  }
}

variable "cluster_arn" {
  description = "The ARN of the ECS cluster."
  type        = string
}

variable "namespace_arn" {
  description = "The ARN of the Service Connect namespace of the cluster. Through it the server of Next.js calls the APIs of the contexts by name, such as `http://facility:8080`."
  type        = string
}

variable "vpc_id" {
  description = "The ID of the VPC."
  type        = string
}

variable "public_subnet_ids" {
  description = "The IDs of the public subnets, for the load balancer."
  type        = list(string)
}

variable "subnet_ids" {
  description = "The IDs of the private subnets, for the tasks."
  type        = list(string)
}

variable "services_security_group_id" {
  description = "The ID of the security group that every task of the environment joins. It lets the task reach the AWS services through the endpoints of the VPC, and call no API."
  type        = string
}

variable "calls" {
  description = <<-EOT
    The APIs of the contexts that the server may call, by the name of their context, each with the ID of the security group of that context: `security_group_id` of its unit, such as `{ facility = "sg-0123456789abcdef0" }`.
    The unit passes the APIs that `infra/callers/web.gen.json` lists: `make gen` writes it from `x-callers` of the API documents, and an API is there when its document names web (TPL-0033).
    For each, the module lets the group of the tasks send to port 8080 of the group of that API, and the group of that API accept port 8080 from the group of the tasks. No other rule lets the server reach an API.
  EOT
  type        = map(string)
  default     = {}

  validation {
    condition     = alltrue([for name in keys(var.calls) : can(regex("^[a-z][a-z0-9]*(-[a-z0-9]+)*$", name))])
    error_message = "Name each API by its context, in lowercase letters, digits, and single hyphens, such as facility."
  }
}

variable "domain_name" {
  description = "The domain name of the site, such as `stg.example.com`. The module requests a certificate for it and points the name at the load balancer."
  type        = string
}

variable "hosted_zone_id" {
  description = "The ID of the public hosted zone in Amazon Route 53 that holds `domain_name`. The records of the name and of the validation of the certificate go there."
  type        = string
}

variable "certificate_arn" {
  description = "The ARN of a certificate in AWS Certificate Manager that covers `domain_name`, in the Region of the load balancer. By default the module requests a certificate and validates it through the hosted zone; name one here to use a certificate that exists, such as a wildcard certificate of the team."
  type        = string
  default     = null
}

variable "environment_variables" {
  description = <<-EOT
    The environment variables of the server, such as `FACILITY_API_URL = "http://facility:8080"`. Their values are plain in the task definition, so a secret belongs in `secrets`, not here. The module sets those of OpenTelemetry itself: OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_TRACES_SAMPLER, and OTEL_TRACES_SAMPLER_ARG.
    The unit passes those of the provider of OpenID Connect from the module identity, `WEB_ORIGIN` among them, which must be `https://<domain_name>`: the server builds the addresses of sign-in and sign-out from it, and the client at the provider allows those built from the same origin.
  EOT
  type        = map(string)

  validation {
    condition     = length(setintersection(keys(var.environment_variables), ["OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_TRACES_SAMPLER", "OTEL_TRACES_SAMPLER_ARG"])) == 0
    error_message = "The module sets OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_TRACES_SAMPLER, and OTEL_TRACES_SAMPLER_ARG itself, for the collector and trace_sampling_ratio."
  }

  validation {
    condition     = lookup(var.environment_variables, "WEB_ORIGIN", null) == "https://${var.domain_name}"
    error_message = "WEB_ORIGIN is ${jsonencode(lookup(var.environment_variables, "WEB_ORIGIN", null))}, and the load balancer serves the site at https://${var.domain_name}. The server builds the addresses of sign-in and sign-out from WEB_ORIGIN, and the client at the provider allows those built from the same origin, so pass the variables of the module identity, built from the domain name of the environment."
  }
}

variable "secrets" {
  description = <<-EOT
    The secrets of the server, from the name of a variable to what ECS reads into it when a task starts (`valueFrom`): the ARN of a secret of Secrets Manager, or `<ARN>:<key>::` for one key of a JSON secret, such as `{ SESSION_KEY_1 = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:stg/keys/session/1-AbCdEf" }`.
    The unit passes the secrets of the sessions and the private key with which the server signs its tokens, from the module keys (TPL-0030).
    The execution role may read exactly these secrets, and the task definition holds their ARNs, never their values. A secret must use the key that AWS manages for Secrets Manager: the role has no permission of AWS KMS.
  EOT
  type        = map(string)
  default     = {}

  validation {
    condition     = alltrue([for name in keys(var.secrets) : can(regex("^[A-Z_][A-Z0-9_]*$", name))])
    error_message = "Name each secret as the variable that the server reads, in uppercase letters, digits, and underscores, such as SESSION_KEY_1."
  }

  validation {
    condition     = alltrue([for value_from in values(var.secrets) : can(regex("^arn:[a-z-]+:secretsmanager:[a-z0-9-]+:[0-9]{12}:secret:[^:]+(:[^:]*:[^:]*:[^:]*)?$", value_from))])
    error_message = "Each secret is the ARN of a secret of Secrets Manager, or <ARN>:<key>:: for one key of a JSON secret: the execution role may read nothing else."
  }

  validation {
    condition     = length(setintersection(keys(var.secrets), keys(var.environment_variables))) == 0
    error_message = "A variable is either a secret or a plain environment variable: ${join(", ", sort(setintersection(keys(var.secrets), keys(var.environment_variables))))} is both."
  }
}

variable "desired_count" {
  description = "How many tasks run. With 0, the load balancer has no target and answers every request with 503, as it does outside the working hours of an environment that has them (TPL-0034)."
  type        = number
  default     = 1

  validation {
    condition     = var.desired_count >= 0 && floor(var.desired_count) == var.desired_count
    error_message = "The desired count of the site is a whole number, 0 or more."
  }
}

variable "working_hours" {
  description = <<-EOT
    The working hours of the environment (TPL-0034), or null for an environment whose services run all the time. The unit passes `working_hours` of env.hcl, and the variable has no default, so that no unit leaves it out.
    `days` are the days of the week on which the hours start, from `MON` to `SUN`; `start` and `end` are times of the same day, `HH:MM`; `time_zone` is the name of a time zone of the IANA database, such as `Asia/Tokyo`: Application Auto Scaling takes the canonical names that Joda-Time knows.
    The service `web` then gets a scalable target of Application Auto Scaling and two scheduled actions: `web-stop` sets it to no task at the end of the hours, every day, and `web-start` sets it back to `desired_count` at the start, on the days. In a time zone with daylight saving time, AWS moves the actions with the clock; the documentation does not say what an action does at a time that the change skips or repeats, so keep both times out of those hours.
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

variable "cpu" {
  description = "The CPU units of a task; 1024 is one vCPU. Fargate accepts certain pairs of CPU and memory."
  type        = number
  default     = 256
}

variable "memory" {
  description = "The memory of a task, in MiB."
  type        = number
  default     = 512
}

variable "cpu_architecture" {
  description = "The CPU architecture that the image is built for: `X86_64` or `ARM64`."
  type        = string
  default     = "X86_64"

  validation {
    condition     = contains(["X86_64", "ARM64"], var.cpu_architecture)
    error_message = "Choose X86_64 or ARM64."
  }
}

variable "deletion_protection" {
  description = "Whether the load balancer refuses to be deleted. Without it, the bucket of the access log goes with its objects when the environment is destroyed; with it, the bucket refuses while it holds one."
  type        = bool
  default     = true
}

variable "access_log_retention_days" {
  description = "For how many days the bucket keeps each object of the access log of the load balancer: `access_log_retention_days` of the env.hcl of the environment, which says why. A version that somebody deleted or overwrote goes a day later."
  type        = number
  nullable    = false

  validation {
    condition     = var.access_log_retention_days >= 1 && floor(var.access_log_retention_days) == var.access_log_retention_days
    error_message = "The bucket keeps the access log for a whole number of days, at least 1."
  }
}

variable "log_retention_days" {
  description = "How many days CloudWatch Logs keeps the logs of the server."
  type        = number
  default     = 30
}
