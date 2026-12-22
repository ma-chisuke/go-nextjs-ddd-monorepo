variable "environment" {
  description = "The name of the environment, such as `stg`. The name of every alarm starts with it and a hyphen, and the policies of the topic and of its key let the alarms of these names alone publish."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]*$", var.environment))
    error_message = "The name of the environment is in lowercase letters, digits, and hyphens, and starts with a letter, such as stg."
  }
}

variable "cluster_name" {
  description = "The name of the ECS cluster of the environment (infra/modules/platform). The rule of a failed deployment selects the services of this cluster, and the alarms on the tasks name it."
  type        = string
}

variable "services" {
  description = "The names of every ECS service of the cluster: the service of web, and those of each context. Each gets an alarm on fewer running tasks than it wants."
  type        = list(string)
}

variable "load_balancer" {
  description = "The load balancer of the site and the target group of the web tasks (infra/modules/web), by the last part of each ARN, which CloudWatch uses as the dimensions `LoadBalancer` and `TargetGroup`, and the ECS service of the web tasks by its name: the alarm on the 5xx of the site counts none while that service wants no task."
  type = object({
    arn_suffix              = string
    target_group_arn_suffix = string
    service_name            = string
  })
}

variable "event_bus_name" {
  description = "The name of the event bus of the contexts, on which the rules of `subscriptions` are."
  type        = string
}

variable "subscriptions" {
  description = "The subscription of each context that consumes events, by context (output `subscription` of infra/modules/context-service): its queue, its dead-letter queue, the queue of the events that the bus could not deliver, and its rule on the bus, by name. Each queue gets an alarm on the age of its oldest message, both dead-letter queues one on a message in them and one on its age, and each rule one on the events that it could neither deliver nor keep."
  type = map(object({
    queue_name             = string
    dead_letter_queue_name = string
    undelivered_queue_name = string
    rule_name              = string
  }))
  default = {}
}

variable "jobs" {
  description = "The jobs of each context, by context (output `jobs` of infra/modules/context-service, TPL-0036): the dead-letter queue of their schedules, the queue to which the jobs of the way queue send, null without such a job, and their schedule group, by name, and the families of the task definitions of the jobs of the way task. The dead-letter queue gets an alarm on a message in it and one on its age, as the dead-letter queues of a subscription do. With `tasks_stop_outside_working_hours`, the queue to which the jobs send gets no alarm on the age of its oldest message: the schedule puts an invocation on it all night, while its worker runs no task, so the alarm would fire every evening. The families of the jobs of the way task make the rule of the failed jobs, `<environment>-job-failed`, which sends each of their tasks that stopped with a status other than 0, or could not start its container, to the topic; an environment without such a job has no rule."
  type = map(object({
    undelivered_queue_name = string
    queue_name             = optional(string)
    schedule_group_name    = string
    task_families          = optional(list(string), [])
  }))
  default = {}
}

variable "relays" {
  description = "The names of the services that relay an outbox to the bus (output `relays` of infra/modules/context-service), such as `reservation-relay`. Each reports the gauge `outbox.oldest_event.age` over OTLP under that name as `@resource.service.name`, and gets a PromQL alarm on its value and one on its absence."
  type        = list(string)
  default     = []
}

variable "database" {
  description = "The instances of the database (infra/modules/database), by their identifiers, and whether they are Aurora Serverless v2. Each instance gets an alarm on its CPU and one on its connections, and an instance of Serverless v2 one on how close it is to the maximum capacity."
  type = object({
    instance_identifiers = list(string)
    serverless           = bool
  })
}

variable "subscribers" {
  description = <<-EOT
    Who receives the notifications of the topic: a protocol of Amazon SNS and an endpoint each, such as `{ protocol = "email", endpoint = "team@example.com" }`. The env.hcl of each environment names them. An empty list is valid: the topic and the alarms exist, and nobody is told.
    A subscription by email or HTTP waits until its endpoint confirms it, from the message that SNS sends it; Terraform cannot confirm it, and cannot delete it while it waits. A subscriber that receives through another service of AWS, such as an SQS queue or a Lambda function, may need a permission of that service, which this module does not grant.
  EOT
  type = list(object({
    protocol = string
    endpoint = string
  }))
  default = []

  validation {
    condition     = alltrue([for subscriber in var.subscribers : contains(["email", "email-json", "http", "https", "sms", "sqs", "lambda", "firehose", "application"], subscriber.protocol)])
    error_message = "A subscriber has a protocol of Amazon SNS: email, email-json, http, https, sms, sqs, lambda, firehose, or application."
  }

  validation {
    condition     = length(distinct([for subscriber in var.subscribers : "${subscriber.protocol}:${subscriber.endpoint}"])) == length(var.subscribers)
    error_message = "Each subscriber comes once."
  }
}

variable "tasks_stop_outside_working_hours" {
  description = "Whether the services of the environment run no task outside its working hours (TPL-0034): the unit sets it from `working_hours` of env.hcl. When true, the module leaves out the alarms on a relay that reports nothing, which cannot tell a relay that the schedule stopped from one that stopped reporting, and the alarm on the age of the queue to which a job sends (`jobs`), which cannot tell the invocations of a night from a worker that stopped receiving. The other alarms follow the hours by themselves: a service that wants no task runs as many as it wants, the 5xx of the site count for nothing while the service of the web tasks wants none, a target group without a task reports no unhealthy target, and a relay that does not run reports no age."
  type        = bool
  default     = false
}

variable "retry_maximum_event_age_seconds" {
  description = "For how long, in seconds, EventBridge tries again to deliver a notification of a failed deployment to the topic before it keeps the notification in the queue `<environment>-deployment-failed-undelivered`: from 60 to 86400. The default is a day, what EventBridge does for a target without a policy: a notification that arrives late still tells of the failure, while one in the queue reaches a person only through the alarm on the queue, which notifies the same topic."
  type        = number
  default     = 86400
  nullable    = false

  validation {
    condition     = var.retry_maximum_event_age_seconds >= 60 && var.retry_maximum_event_age_seconds <= 86400 && floor(var.retry_maximum_event_age_seconds) == var.retry_maximum_event_age_seconds
    error_message = "EventBridge tries again for a whole number of seconds, from 60 to 86400."
  }
}

variable "retry_maximum_attempts" {
  description = "How often, at most, EventBridge tries again to deliver a notification of a failed deployment to the topic, from 0 to 185. The default is the most that EventBridge allows, with an exponential back-off and jitter, so that `retry_maximum_event_age_seconds` ends the tries. An error that no retry cures, such as a policy that refuses EventBridge, skips the retries."
  type        = number
  default     = 185
  nullable    = false

  validation {
    condition     = var.retry_maximum_attempts >= 0 && var.retry_maximum_attempts <= 185 && floor(var.retry_maximum_attempts) == var.retry_maximum_attempts
    error_message = "EventBridge tries again a whole number of times, from 0 to 185."
  }
}

variable "thresholds" {
  description = <<-EOT
    When each alarm fires. Every default is a guess until an environment has run under its load: change one after the metric has shown what is normal (docs/guides/alarms.md).
    - `server_errors_percent` (5): the share of the requests of the site, in percent, answered with a 5xx by the load balancer or the web server, in each of five minutes in a row. A deployment or a database that resumes makes the odd 5xx and stays below; a broken page that most visits load goes above. A minute without requests counts as below, so a site with few visits needs errors in five minutes in a row.
    - `unhealthy_targets` (0): how many web tasks fail the health check of the load balancer, seen from every node of it, for five minutes in a row. A task that starts passes the check within a minute (two checks ten seconds apart); one that fails it for five minutes does not start, or hangs.
    - `missing_tasks_minutes` (10): for how many minutes a service runs fewer tasks than it wants before the alarm fires, a multiple of 5. A task of Fargate takes one to three minutes to pull its image, start, and pass its check; a deployment or the replacement of a stopped task stays within 10.
    - `queue_age_seconds` (900): the age of the oldest message in the queue of a consumer, for five minutes in a row. The worker handles an event within seconds, and an event that fails comes again up to five times, a visibility timeout (60 seconds by default) apart, before it moves to the dead-letter queue; one that waits 15 minutes is not being received.
    - `dead_letter_messages` (0): how many messages wait in a dead-letter queue, that of a consumer or that of the target of a rule. Any message there is an event that its consumer gave up on, or one that the bus could not deliver, and a person decides what becomes of it.
    - `dead_letter_age_seconds` (86400): for how long a message waits in a dead-letter queue, counted from when it arrived there, before a second notification. The alarm on a message there notifies once; this one notifies again a day later, while the message is still there to read. SQS deletes it when the retention of the queue runs out, which for the dead-letter queue of a consumer counts from the first send.
    - `lost_events` (0): how many events a rule could neither deliver to its target nor keep in the dead-letter queue of the target, in five minutes (`InvocationsFailedToBeSentToDlq`). Each is lost to its consumer, and the archive of the bus is the one place that still holds it.
    - `outbox_age_seconds` (300): the age of the oldest event that waits in an outbox, for five minutes in a row. The relay publishes an event within seconds of its commit; one that waits five minutes means that the bus refuses the events, or that an event holds up its aggregate (TPL-0031).
    - `outbox_silent_seconds` (600): for how long a relay may report no age before the alarm fires, beyond the time for which PromQL still sees the last sample (five minutes in Prometheus). A deployment or the replacement of the task of a relay takes a few minutes; ten more is a relay that is gone, or one that cannot query its outbox.
    - `database_cpu_percent` (90): the CPU of an instance of the database, for five minutes in a row, which AWS recommends for Aurora (Recommended alarms, read on 2026-12-21). A paused instance reports 0.
    - `database_connections` (350): the connections to an instance, for five minutes in a row. AWS recommends 90 % of the maximum of the instance. Aurora PostgreSQL allows 189 connections at a maximum of 1 ACU and 823 at 4 (Performance and scaling for Aurora Serverless v2, read on 2026-12-21), so about 400 at the 2 ACU of stg, and about 1,800 on the db.r8g.large of prd. A process opens 4 connections at most to each of its one or two pools, so 350 is a leak, or far more tasks than planned, long before the limit; raise it with the capacity.
    - `database_capacity_percent` (90): how close an instance of Aurora Serverless v2 is to the maximum capacity of the cluster (`ACUUtilization`), for fifteen minutes in a row. AWS advises to keep it below 100; an instance that stays near the maximum needs a higher maximum, or a reader.
  EOT
  type = object({
    server_errors_percent     = optional(number, 5)
    unhealthy_targets         = optional(number, 0)
    missing_tasks_minutes     = optional(number, 10)
    queue_age_seconds         = optional(number, 900)
    dead_letter_messages      = optional(number, 0)
    dead_letter_age_seconds   = optional(number, 86400)
    lost_events               = optional(number, 0)
    outbox_age_seconds        = optional(number, 300)
    outbox_silent_seconds     = optional(number, 600)
    database_cpu_percent      = optional(number, 90)
    database_connections      = optional(number, 350)
    database_capacity_percent = optional(number, 90)
  })
  default = {}

  validation {
    condition     = var.thresholds.missing_tasks_minutes >= 5 && var.thresholds.missing_tasks_minutes <= 60 && var.thresholds.missing_tasks_minutes % 5 == 0
    error_message = "missing_tasks_minutes is a multiple of 5, from 5 to 60: the alarm reads the tasks in periods of five minutes."
  }

  validation {
    condition     = var.thresholds.outbox_silent_seconds >= 60 && var.thresholds.outbox_silent_seconds <= 86400 && var.thresholds.outbox_silent_seconds % 60 == 0
    error_message = "outbox_silent_seconds is whole minutes, from 60 to 86400: the pending period of a PromQL alarm."
  }
}
