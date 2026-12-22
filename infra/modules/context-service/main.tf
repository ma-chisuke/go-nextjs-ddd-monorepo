# Everything of one bounded context on ECS (TPL-0014): the service of its API,
# if it has one, a service for each worker, the task definition of each job
# that runs as a task of its own, the schedules of its jobs (TPL-0036), the
# roles of its tasks, its logs, its security group, and its subscription to
# events (TPL-0013).
#
# The processes are those of compose.yaml, from the same image and with the
# same commands. The API runs the image as it is; a worker runs it with the
# name of its mode as its argument, such as `relay`, or as it is when the
# context has no API, as Notification does. A job of the way task runs it
# with the mode job and the name of the job, `job <name>`, which no service
# runs: the schedule of the job starts each task.
#
# Every task runs the collector of OpenTelemetry (infra/collector) as a
# second container, to which the process sends its spans and its metrics on
# the loopback address of the task; the collector sends them on to AWS X-Ray
# and Amazon CloudWatch with the role of the task (TPL-0035).
#
# Nothing here can be reached from outside the VPC: no task gets a public
# address, no service is behind a load balancer, and no variable could add
# either. Other contexts call the API through ECS Service Connect, at
# http://<name>:8080, the address that it has in Docker Compose too, and only
# those that its API document names reach it (TPL-0033). Only the web front
# end has a public entry, in a module of its own.

locals {
  # The port on which every process listens: HTTP_ADDR of the services, by
  # default (backend/internal/platform/httpserver). The API serves its
  # requests there, and every process its health check.
  port = 8080

  # The seconds that ECS waits after SIGTERM before it kills a process. A
  # process exits by itself once it has finished the work in hand
  # (backend/internal/platform): the API lets the requests in flight finish
  # for up to 20 seconds (shutdownTimeout of httpserver), the consumer of a
  # queue finishes the event in hand within 25 (DefaultHandleTimeout of
  # awsevents), and the relay of an outbox stops at once: the events of its
  # open batch stay unmarked, and are published again. The default of ECS,
  # 30, would leave 5 seconds to spare; 60 leaves room for a slow task, and
  # costs nothing when the process exits sooner. Raise it when one of those
  # timeouts grows past it; Fargate allows at most 120.
  stop_timeout = 60

  # The variables that the module sets itself, which no input may set again.
  module_variables = [
    "AWS_REGION", "DATABASE_URL", "DATABASE_READ_URL", "EVENT_BUS_NAME", "EVENTS_QUEUE_URL",
    "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_TRACES_SAMPLER", "OTEL_TRACES_SAMPLER_ARG",
  ]

  # The collector in every task, and the address of its receiver: the
  # loopback address, which the containers of a task share
  # (infra/collector/config.yaml). The address is not localhost, which may
  # resolve to the address of IPv6 first, where the collector does not
  # listen.
  collector_name    = "collector"
  collector_address = "http://127.0.0.1:4318"

  # The log stream of the spans of each process, in the log group of the
  # context, next to its lines: X-Ray writes the spans that the collector
  # sends there (infra/collector/config.yaml), so that one query of Logs
  # Insights finds the lines and the spans of a trace together.
  spans_stream_prefix = "spans/"

  # A secret of a process: the name of the variable, and the ARN of a secret
  # of Secrets Manager, with the key of a JSON secret and its version after
  # it, if `valueFrom` names them.
  secret_name_pattern  = "^[A-Z_][A-Z0-9_]*$"
  secret_value_pattern = "^arn:[a-z-]+:secretsmanager:[a-z0-9-]+:[0-9]{12}:secret:[^:]+(:[^:]*:[^:]*:[^:]*)?$"

  # The processes, by the name of their ECS service. The API is the service
  # <name>; each worker is the service <name>-<key>. Each has the secrets of
  # its own beyond that of the database, so a process that neither signs nor
  # verifies a token gets no key (TPL-0030).
  api = var.api == null ? {} : {
    (var.name) = {
      log_prefix    = "api"
      command       = null
      desired_count = var.api.desired_count
      cpu           = var.api.cpu
      memory        = var.api.memory
      serves        = true
      secrets       = var.api.secrets
    }
  }
  workers = {
    for key, worker in var.workers : "${var.name}-${key}" => {
      log_prefix    = key
      command       = length(worker.command) > 0 ? worker.command : null
      desired_count = worker.desired_count
      cpu           = worker.cpu
      memory        = worker.memory
      serves        = false
      secrets       = worker.secrets
    }
  }
  processes = merge(local.api, local.workers)

  # The jobs of the way task (TPL-0036), by the name of their task
  # definition, <name>-job-<job>: the second way. Each task runs the mode job
  # of the command of the context with the name of the job, which takes the
  # lock of the job for the whole run, and ends with the status 0 when the
  # work is done or another run holds the lock
  # (backend/internal/platform/job). No service runs it, so it has no
  # desired count, and the working hours do not stop it: it runs at the time
  # of its schedule, and wakes the database if it pauses (TPL-0034). Each
  # gets the secret of the database alone, and calls no API: ECS Service
  # Connect serves only the tasks that services create, so a task that
  # Scheduler starts cannot resolve the names at which the APIs answer
  # ("Only the tasks that services create are supported.", Amazon ECS
  # Service Connect components, read on 2026-12-23).
  job_processes = {
    for name, job in var.jobs : "${var.name}-job-${name}" => {
      log_prefix    = "job-${name}"
      command       = ["job", name]
      desired_count = 0
      cpu           = coalesce(job.cpu, 256)
      memory        = coalesce(job.memory, 512)
      serves        = false
      secrets       = {}
    }
    if job.way == "task"
  }

  # Every task definition of the context: those of its services, and those
  # of its jobs of the way task.
  definitions = merge(local.processes, local.job_processes)

  # The secrets of the processes, by the ARN of each: the execution role,
  # which every process of the context shares, reads these and that of the
  # database, and no other.
  process_secret_arns = sort(distinct(flatten([
    for process in values(local.definitions) : [
      for value_from in values(process.secrets) : join(":", slice(split(":", value_from), 0, 7))
    ]
  ])))

  # Every process of the context gets the same configuration, as in
  # compose.yaml (platform/config). A variable that a process does not read
  # does no harm.
  #
  # The process sends its telemetry to the collector beside it, and keeps the
  # share of the traces that the environment names (env.hcl): the sampler
  # keeps a trace that starts in the process at that ratio, and follows the
  # decision of the caller for a trace that comes with a parent, from a
  # request or an event, so that a trace is kept whole or not at all
  # (TPL-0035).
  environment = merge(
    var.environment_variables,
    {
      AWS_REGION                  = data.aws_region.current.region
      OTEL_EXPORTER_OTLP_ENDPOINT = local.collector_address
      OTEL_TRACES_SAMPLER         = "parentbased_traceidratio"
      OTEL_TRACES_SAMPLER_ARG     = tostring(var.trace_sampling_ratio)
    },
    var.publishes_events ? { EVENT_BUS_NAME = var.event_bus.name } : {},
    var.subscription == null ? {} : { EVENTS_QUEUE_URL = module.subscription[0].queue_url },
  )

  # The secrets come from Secrets Manager when a task starts, so the code
  # calls no AWS API to read them (TPL-0014), and the task definition holds
  # their ARNs, not their values. The secret of the database is JSON; ECS
  # takes the key `url` from it, and `read_url`, the reader endpoint, while
  # the cluster has a reader (TPL-0032). Without a reader, the reader
  # endpoint reaches the writer, and a second pool would only add
  # connections to it.
  secrets = merge(
    { DATABASE_URL = "${var.database.secret_arn}:url::" },
    var.database.has_reader ? { DATABASE_READ_URL = "${var.database.secret_arn}:read_url::" } : {},
  )

  # The container of each process. A key whose value is null is left out, so
  # that the definition says only what it sets.
  containers = {
    for service, process in local.definitions : service => {
      for key, value in {
        name        = var.name
        image       = var.image
        essential   = true
        command     = process.command
        stopTimeout = local.stop_timeout

        # The process starts once the collector has started, and stops before
        # the collector does, which sends on what the process sent while it
        # stopped. The collector has no health check to wait for: its image
        # holds no program that could ask it. Until its receiver listens, the
        # SDK of the process holds the telemetry and tries again.
        dependsOn = [{ containerName = local.collector_name, condition = "START" }]

        # The API gives its port a name, by which Service Connect knows it. A
        # worker publishes no port: its health check stays inside the task.
        portMappings = process.serves ? [{
          name          = "http"
          containerPort = local.port
          protocol      = "tcp"
          appProtocol   = "http"
        }] : null

        environment = [for name, value in local.environment : { name = name, value = value }]
        secrets     = [for name, value_from in merge(local.secrets, process.secrets) : { name = name, valueFrom = value_from }]

        # The command of the HEALTHCHECK of the image (backend/Dockerfile),
        # which ECS does not read, with the same timing. A worker answers it
        # too. A job does not: its mode serves no health check, and ends by
        # itself when its work is done.
        healthCheck = contains(keys(local.processes), service) ? {
          command     = ["CMD", "/service", "healthcheck"]
          interval    = 10
          timeout     = 3
          retries     = 3
          startPeriod = 30
        } : null

        # As in compose.yaml: the process writes no file, and needs no
        # Linux capability. The image runs it as a user other than root.
        readonlyRootFilesystem = true
        linuxParameters = {
          capabilities = {
            drop = ["ALL"]
          }
        }

        logConfiguration = {
          logDriver = "awslogs"
          options = {
            awslogs-group         = aws_cloudwatch_log_group.this.name
            awslogs-region        = data.aws_region.current.region
            awslogs-stream-prefix = process.log_prefix
          }
        }
      } : key => value if value != null
    }
  }

  # The collector of each task (infra/collector). It is essential, as the
  # process is: when it stops, ECS stops the task and the service starts
  # another, and a deployment whose collector cannot start fails like one
  # whose process cannot, and stops at the circuit breaker. A process without
  # its collector would run on and lose its telemetry unseen. The cost: a
  # collector that crashes stops the process beside it, which gets SIGTERM
  # and its stopTimeout to finish what it has in hand, and what the collector
  # still held is lost; the service then starts a new task.
  #
  # In the task of a job, the collector stops when the job has ended, since
  # the container of the job is essential too, and sends on what the job
  # sent before it ended.
  collectors = {
    for service, process in local.definitions : service => {
      name      = local.collector_name
      image     = var.collector.image
      essential = true

      # The memory that the container reserves, and the most that it may
      # use. The memory_limiter of the collector refuses data above 60 % of
      # the limit, and GOMEMLIMIT makes Go collect its garbage before 80 %,
      # so the collector stays below the limit, where ECS would stop it, and
      # its task with it. It reserves no CPU of its own: a share of CPU
      # weighs only against the other containers when all are busy, and
      # with a share for the collector alone, the process would get the
      # smaller part.
      memoryReservation = var.collector.memory_reservation
      memory            = var.collector.memory

      environment = [for name, value in {
        AWS_REGION       = data.aws_region.current.region
        GOMEMLIMIT       = "${floor(var.collector.memory * 0.8)}MiB"
        SPANS_LOG_GROUP  = aws_cloudwatch_log_group.this.name
        SPANS_LOG_STREAM = aws_cloudwatch_log_stream.spans[service].name
      } : { name = name, value = value }]

      # As the process: a user other than root, which the image names too,
      # no file written, and no Linux capability.
      user                   = "10001:10001"
      readonlyRootFilesystem = true
      linuxParameters = {
        capabilities = {
          drop = ["ALL"]
        }
      }

      # The collector logs warnings and errors alone, next to the lines of
      # its process, such as api-collector/collector/<task>.
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.this.name
          awslogs-region        = data.aws_region.current.region
          awslogs-stream-prefix = "${process.log_prefix}-${local.collector_name}"
        }
      }
    }
  }
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

data "aws_region" "current" {}

# Logs ----------------------------------------------------------------------

# One log group for every process of the context, the proxies of Service
# Connect included. The streams start with the name of the process, such as
# api/ or relay/.
resource "aws_cloudwatch_log_group" "this" {
  name              = "/${var.environment}/${var.name}"
  retention_in_days = var.log_retention_days
}

# The stream of the spans of each process, such as spans/api or
# spans/job-<job>. X-Ray would create a stream that is missing only if the
# role of the task may create streams; the module creates them, and the role
# may only write to them.
resource "aws_cloudwatch_log_stream" "spans" {
  for_each = local.definitions

  name           = "${local.spans_stream_prefix}${each.value.log_prefix}"
  log_group_name = aws_cloudwatch_log_group.this.name
}

# Events --------------------------------------------------------------------

# The queue of the context, and the rule that selects its events on the bus.
# They belong to the consumer, so the publisher does not know them (TPL-0013).
module "subscription" {
  source = "../event-subscription"
  count  = var.subscription == null ? 0 : 1

  name           = var.name
  event_bus_name = var.event_bus.name
  sources        = var.subscription.sources
  event_types    = var.subscription.event_types
  retention_days = var.subscription.retention_days
}

# Jobs ----------------------------------------------------------------------

locals {
  # The jobs that the module job-schedules schedules (TPL-0036): every job of
  # the way task, and every job of the way queue once the context has a
  # subscription, whose queue the schedule sends to. The validation of the
  # input jobs refuses a job of the way queue without one.
  scheduled_jobs = {
    for name, job in var.jobs : name => { schedule = job.schedule, time_zone = job.time_zone, way = job.way }
    if job.way == "task" || var.subscription != null
  }
  task_jobs = { for name, job in var.jobs : name => job if job.way == "task" }
}

# The schedules of the jobs. That of a job of the way queue puts its
# invocations on the queue of the subscription, from which the consumer of
# the context reads its events. That of a job of the way task starts a task
# of the task definition of the job on the cluster, on Fargate, in the
# subnets and the security groups of the services of the context, with the
# execution role and the role of the tasks of the context, which the role of
# Scheduler may pass to ECS, and no other role.
module "jobs" {
  source = "../job-schedules"
  count  = length(local.scheduled_jobs) > 0 ? 1 : 0

  environment = var.environment
  name        = var.name
  jobs        = local.scheduled_jobs
  queue_arn   = var.subscription == null ? null : module.subscription[0].queue_arn

  tasks = length(local.task_jobs) == 0 ? null : {
    cluster_arn = var.cluster_arn
    task_definitions = {
      for name in keys(local.task_jobs) : name => {
        arn    = aws_ecs_task_definition.this["${var.name}-job-${name}"].arn
        family = aws_ecs_task_definition.this["${var.name}-job-${name}"].family
      }
    }
    subnet_ids         = var.subnet_ids
    security_group_ids = [aws_security_group.this.id, var.services_security_group_id]
    role_arns          = [aws_iam_role.execution.arn, aws_iam_role.task.arn]
  }
}

# Network -------------------------------------------------------------------

# The group of the context, which its API and its workers share: what its
# tasks reach beyond what every task reaches (the group of the services, from
# the module platform), which is the database and the APIs that the context
# calls, and, for a context with an API, who reaches it. No rule of this
# module lets anything into this group: the unit of each caller of the API
# adds the rule for that caller (the rules of `calls` below, in the unit of
# the caller).
resource "aws_security_group" "this" {
  name        = "${var.environment}-${var.name}"
  description = "The tasks of the context ${var.name}."
  vpc_id      = var.vpc_id

  tags = {
    Name = "${var.environment}-${var.name}"
  }
}

resource "aws_vpc_security_group_egress_rule" "database" {
  security_group_id            = aws_security_group.this.id
  description                  = "PostgreSQL of the database."
  referenced_security_group_id = var.database.security_group_id
  from_port                    = 5432
  to_port                      = 5432
  ip_protocol                  = "tcp"
}

# The database accepts the tasks of this context. The rule lives here, with
# the context, so that a new context needs no change to the database.
resource "aws_vpc_security_group_ingress_rule" "database" {
  security_group_id            = var.database.security_group_id
  description                  = "PostgreSQL from the tasks of the context ${var.name}."
  referenced_security_group_id = aws_security_group.this.id
  from_port                    = 5432
  to_port                      = 5432
  ip_protocol                  = "tcp"
}

# The APIs that the context may call, and only those: the APIs whose
# documents name it in x-callers, which `make gen` writes for the unit of the
# context (TPL-0033). The context creates both rules of each call, as it
# creates both rules of the database: the unit of an API is applied before
# the units of its callers, which read its address, so it cannot know their
# groups. The proxy of Service Connect in the task of the caller connects to
# the proxy in a task of the API on the container port, 8080, and no other
# port is needed between the tasks.
resource "aws_vpc_security_group_egress_rule" "calls" {
  for_each = var.calls

  security_group_id            = aws_security_group.this.id
  description                  = "The API of the context ${each.key}."
  referenced_security_group_id = each.value
  from_port                    = local.port
  to_port                      = local.port
  ip_protocol                  = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "calls" {
  for_each = var.calls

  security_group_id            = each.value
  description                  = "The API, from the tasks of the context ${var.name}."
  referenced_security_group_id = aws_security_group.this.id
  from_port                    = local.port
  to_port                      = local.port
  ip_protocol                  = "tcp"
}

# Roles ---------------------------------------------------------------------

locals {
  # The permissions with which ECS starts a task of the context.
  execution_statements = concat(
    [
      # The token of ECR is for the whole registry; the action takes no
      # resource.
      {
        sid       = "SignInToTheRegistry"
        actions   = ["ecr:GetAuthorizationToken"]
        resources = ["*"]
      },
      {
        sid       = "PullTheImages"
        actions   = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"]
        resources = [var.repository_arn, var.collector.repository_arn]
      },
      {
        sid       = "WriteTheLogs"
        actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        resources = ["${aws_cloudwatch_log_group.this.arn}:*"]
      },
      {
        sid       = "ReadTheSecrets"
        actions   = ["secretsmanager:GetSecretValue"]
        resources = distinct(concat([var.database.secret_arn], local.process_secret_arns))
      },
    ],
    # A secret under a key of the team's own is unreadable without that key.
    # The key that AWS manages for Secrets Manager needs no statement; the
    # secrets of the processes use it, as those of the module keys do.
    var.database.kms_key_arn == null ? [] : [{
      sid       = "DecryptTheSecrets"
      actions   = ["kms:Decrypt"]
      resources = [var.database.kms_key_arn]
    }],
  )

  # What the collector of every task calls (infra/collector/config.yaml),
  # and nothing more of X-Ray or CloudWatch.
  # - X-Ray takes the spans at its OTLP endpoint with PutTraceSegments, which
  #   names no resource, and writes them to the stream of the spans with the
  #   identity that signed the request: so the role may put log events into
  #   those streams, and create none.
  # - CloudWatch takes the metrics at its OTLP endpoint with PutMetricData.
  #   An OTLP request names no namespace, and so carries no
  #   cloudwatch:namespace: the condition lets that request through and
  #   refuses every PutMetricData that names a namespace, so the role may
  #   write no metric of the classic kind.
  collector_statements = [
    {
      sid        = "SendSpans"
      actions    = ["xray:PutTraceSegments"]
      resources  = ["*"]
      conditions = []
    },
    {
      sid        = "WriteSpans"
      actions    = ["logs:PutLogEvents"]
      resources  = ["${aws_cloudwatch_log_group.this.arn}:log-stream:${local.spans_stream_prefix}*"]
      conditions = []
    },
    {
      sid       = "SendMetrics"
      actions   = ["cloudwatch:PutMetricData"]
      resources = ["*"]
      conditions = [{
        test     = "Null"
        variable = "cloudwatch:namespace"
        values   = ["true"]
      }]
    },
  ]

  # The permissions of the processes: what they call in AWS, and nothing
  # else, and those of the collector beside them, with which they share the
  # role of the task.
  task_statements = concat(
    local.collector_statements,
    # The relay checks at its start that the bus exists, then puts each event
    # on it (backend/internal/platform/awsevents).
    var.publishes_events ? [{
      sid        = "PublishEvents"
      actions    = ["events:DescribeEventBus", "events:PutEvents"]
      resources  = [var.event_bus.arn]
      conditions = []
    }] : [],
    # The consumer receives the messages of its queue and deletes each that
    # it handled (backend/internal/platform/awsevents). The queue is encrypted
    # with a key of SQS, which needs no permission of KMS.
    var.subscription == null ? [] : [{
      sid        = "ConsumeEvents"
      actions    = ["sqs:DeleteMessage", "sqs:ReceiveMessage"]
      resources  = [module.subscription[0].queue_arn]
      conditions = []
    }],
    [for statement in var.iam_statements : {
      sid        = null
      actions    = statement.actions
      resources  = statement.resources
      conditions = []
    }],
  )
}

# The role with which ECS starts a task: it pulls the image, writes the logs,
# and reads the secrets. The processes never get its permissions.
data "aws_iam_policy_document" "execution_assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "execution" {
  dynamic "statement" {
    for_each = local.execution_statements

    content {
      sid       = statement.value.sid
      actions   = statement.value.actions
      resources = statement.value.resources
    }
  }
}

resource "aws_iam_role" "execution" {
  name               = "${var.environment}-${var.name}-execution"
  description        = "ECS starts the tasks of the context ${var.name} with this role."
  assume_role_policy = data.aws_iam_policy_document.execution_assume.json
}

resource "aws_iam_role_policy" "execution" {
  name   = "start-tasks"
  role   = aws_iam_role.execution.id
  policy = data.aws_iam_policy_document.execution.json
}

# The role of the processes: the AWS SDK in a task gets its credentials. Only
# ECS of this account and Region may take it on, so that no other account can
# have ECS act with it (the confused deputy problem).
data "aws_iam_policy_document" "task_assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = ["arn:${data.aws_partition.current.partition}:ecs:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:*"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }
  }
}

resource "aws_iam_role" "task" {
  name               = "${var.environment}-${var.name}-task"
  description        = "The processes of the context ${var.name} call AWS with this role."
  assume_role_policy = data.aws_iam_policy_document.task_assume.json
}

data "aws_iam_policy_document" "task" {
  dynamic "statement" {
    for_each = local.task_statements

    content {
      sid       = statement.value.sid
      actions   = statement.value.actions
      resources = statement.value.resources

      dynamic "condition" {
        for_each = statement.value.conditions

        content {
          test     = condition.value.test
          variable = condition.value.variable
          values   = condition.value.values
        }
      }
    }
  }
}

resource "aws_iam_role_policy" "task" {
  name   = "run-the-context"
  role   = aws_iam_role.task.id
  policy = data.aws_iam_policy_document.task.json
}

# Services ------------------------------------------------------------------

# The task definition of each service, and of each job of the way task, whose
# tasks its schedule starts.
resource "aws_ecs_task_definition" "this" {
  for_each = local.definitions

  family                   = "${var.environment}-${each.key}"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = each.value.cpu
  memory                   = each.value.memory
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = var.cpu_architecture
  }

  container_definitions = jsonencode([local.containers[each.key], local.collectors[each.key]])
}

resource "aws_ecs_service" "this" {
  for_each = local.processes

  name                   = each.key
  cluster                = var.cluster_arn
  task_definition        = aws_ecs_task_definition.this[each.key].arn
  desired_count          = each.value.desired_count
  launch_type            = "FARGATE"
  enable_execute_command = false

  # The tasks carry the tags of their service, such as the default tags of
  # the environment, for the bill.
  enable_ecs_managed_tags = true
  propagate_tags          = "SERVICE"

  # In a private subnet, without a public address: a task reaches AWS through
  # the endpoints of the VPC, and nothing outside the VPC reaches the task.
  network_configuration {
    subnets          = var.subnet_ids
    security_groups  = [aws_security_group.this.id, var.services_security_group_id]
    assign_public_ip = false
  }

  # A deployment whose tasks do not become healthy stops, and the service
  # goes back to the last deployment that worked.
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  # Every process is a client of Service Connect, so it resolves the name of
  # every API in the namespace; the rules of `calls` let it reach those that
  # its context may call alone. The API also serves under the name of the
  # context: its callers reach it at http://<name>:8080.
  service_connect_configuration {
    enabled   = true
    namespace = var.namespace_arn

    log_configuration {
      log_driver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.this.name
        awslogs-region        = data.aws_region.current.region
        awslogs-stream-prefix = each.value.log_prefix
      }
    }

    dynamic "service" {
      for_each = each.value.serves ? ["http"] : []

      content {
        port_name      = service.value
        discovery_name = var.name

        client_alias {
          dns_name = var.name
          port     = local.port
        }
      }
    }
  }

  # The tasks of a new task definition start once the execution role may read
  # their secrets, such as a public key of a new generation
  # (docs/guides/replace-a-key.md).
  depends_on = [aws_iam_role_policy.execution]
}

# Working hours --------------------------------------------------------------
#
# In an environment with working hours (TPL-0034), Application Auto Scaling
# stops every service of the context at the end of the hours and starts it
# again at their start. A scheduled action sets the minimum and the maximum
# capacity of a scalable target, and Application Auto Scaling then moves the
# desired count of the service inside them: down to the maximum, 0, at the
# end, and up to the minimum, the desired count of the service, at the start
# ("Scheduled scaling for Application Auto Scaling", read on 2026-12-21). An
# ECS service may have a minimum of 0 (RegisterScalableTarget, read on
# 2026-12-21).
#
# Terraform still owns the desired count: the target has the desired count of
# the service as its minimum and its maximum, and no lifecycle block ignores a
# change of either.
# Outside the hours, a plan therefore shows each service and its target going
# from 0 back to their count, and an apply sets both, so a deployment outside
# the hours starts the tasks, and its last step waits for them
# (tools/scripts/infra.sh). The provider sends the desired count of a service
# and the range of a target whenever they differ from what AWS holds
# (hashicorp/aws 6.74.0), and RegisterScalableTarget moves the capacity into
# a new range by itself. The tasks stop again at the next end of the hours.
#
# The end recurs every day, also on a day without hours: tasks that a
# deployment or `make infra-start` started outside the hours run until the
# next end of the hours at most. The start recurs on the days of the hours.
#
# The first scalable target of an ECS service in the account creates the
# service-linked role AWSServiceRoleForApplicationAutoScaling_ECSService,
# which takes iam:CreateServiceLinkedRole: the role that deploys has it
# (infra/modules/github-oidc).

locals {
  # The schedules of the actions, as cron expressions of Application Auto
  # Scaling: minutes, hours, day of the month, month, day of the week, and
  # year, in the time zone of the hours.
  hours_schedules = var.working_hours == null ? null : {
    start = format(
      "cron(%d %d ? * %s *)",
      tonumber(split(":", var.working_hours.start)[1]), tonumber(split(":", var.working_hours.start)[0]),
      join(",", var.working_hours.days),
    )
    stop = format(
      "cron(%d %d * * ? *)",
      tonumber(split(":", var.working_hours.end)[1]), tonumber(split(":", var.working_hours.end)[0]),
    )
  }

  # The name of the cluster, the last part of its ARN, by which Application
  # Auto Scaling names a service: service/<cluster>/<service>.
  cluster_name = reverse(split("/", var.cluster_arn))[0]
}

resource "aws_appautoscaling_target" "this" {
  # The desired count of each service, by its name.
  for_each = { for service, process in local.processes : service => process.desired_count if var.working_hours != null }

  service_namespace  = "ecs"
  scalable_dimension = "ecs:service:DesiredCount"
  resource_id        = "service/${local.cluster_name}/${aws_ecs_service.this[each.key].name}"
  min_capacity       = each.value
  max_capacity       = each.value
}

resource "aws_appautoscaling_scheduled_action" "stop" {
  for_each = aws_appautoscaling_target.this

  name               = "${each.key}-stop"
  service_namespace  = each.value.service_namespace
  resource_id        = each.value.resource_id
  scalable_dimension = each.value.scalable_dimension
  schedule           = local.hours_schedules.stop
  timezone           = var.working_hours.time_zone

  scalable_target_action {
    min_capacity = 0
    max_capacity = 0
  }
}

resource "aws_appautoscaling_scheduled_action" "start" {
  for_each = aws_appautoscaling_target.this

  name               = "${each.key}-start"
  service_namespace  = each.value.service_namespace
  resource_id        = each.value.resource_id
  scalable_dimension = each.value.scalable_dimension
  schedule           = local.hours_schedules.start
  timezone           = var.working_hours.time_zone

  scalable_target_action {
    min_capacity = each.value.min_capacity
    max_capacity = each.value.max_capacity
  }
}
