# Everything of one bounded context on ECS (TPL-0014): the service of its API,
# if it has one, a service for each worker, the roles of its tasks, its logs,
# its security group, and its subscription to events (TPL-0013).
#
# The processes are those of compose.yaml, from the same image and with the
# same commands. The API runs the image as it is; a worker runs it with the
# name of its mode as its argument, such as `relay`, or as it is when the
# context has no API, as Notification does.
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
  module_variables = ["AWS_REGION", "DATABASE_URL", "DATABASE_READ_URL", "EVENT_BUS_NAME", "EVENTS_QUEUE_URL"]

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

  # The secrets of the processes, by the ARN of each: the execution role,
  # which every process of the context shares, reads these and that of the
  # database, and no other.
  process_secret_arns = sort(distinct(flatten([
    for process in values(local.processes) : [
      for value_from in values(process.secrets) : join(":", slice(split(":", value_from), 0, 7))
    ]
  ])))

  # Every process of the context gets the same configuration, as in
  # compose.yaml (platform/config). A variable that a process does not read
  # does no harm.
  environment = merge(
    var.environment_variables,
    { AWS_REGION = data.aws_region.current.region },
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
    for service, process in local.processes : service => {
      for key, value in {
        name        = var.name
        image       = var.image
        essential   = true
        command     = process.command
        stopTimeout = local.stop_timeout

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
        # too.
        healthCheck = {
          command     = ["CMD", "/service", "healthcheck"]
          interval    = 10
          timeout     = 3
          retries     = 3
          startPeriod = 30
        }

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
        sid       = "PullTheImage"
        actions   = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"]
        resources = [var.repository_arn]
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

  # The permissions of the processes: what they call in AWS, and nothing
  # else.
  task_statements = concat(
    # The relay checks at its start that the bus exists, then puts each event
    # on it (backend/internal/platform/awsevents).
    var.publishes_events ? [{
      sid       = "PublishEvents"
      actions   = ["events:DescribeEventBus", "events:PutEvents"]
      resources = [var.event_bus.arn]
    }] : [],
    # The consumer receives the messages of its queue and deletes each that
    # it handled (backend/internal/platform/awsevents). The queue is encrypted
    # with a key of SQS, which needs no permission of KMS.
    var.subscription == null ? [] : [{
      sid       = "ConsumeEvents"
      actions   = ["sqs:DeleteMessage", "sqs:ReceiveMessage"]
      resources = [module.subscription[0].queue_arn]
    }],
    [for statement in var.iam_statements : {
      sid       = null
      actions   = statement.actions
      resources = statement.resources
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
  count = length(local.task_statements) > 0 ? 1 : 0

  dynamic "statement" {
    for_each = local.task_statements

    content {
      sid       = statement.value.sid
      actions   = statement.value.actions
      resources = statement.value.resources
    }
  }
}

resource "aws_iam_role_policy" "task" {
  count = length(local.task_statements) > 0 ? 1 : 0

  name   = "run-the-context"
  role   = aws_iam_role.task.id
  policy = data.aws_iam_policy_document.task[0].json
}

# Services ------------------------------------------------------------------

resource "aws_ecs_task_definition" "this" {
  for_each = local.processes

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

  container_definitions = jsonencode([local.containers[each.key]])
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
