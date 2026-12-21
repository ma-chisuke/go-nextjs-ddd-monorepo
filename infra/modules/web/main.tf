# The web front end of an environment (TPL-0014): the server of Next.js as an
# ECS service on Fargate, behind the one load balancer that the internet can
# reach. Everything else of the system is private. The browser talks to this
# server alone, and the server calls the APIs of the contexts by name through
# Service Connect: those whose documents name web, and no other (TPL-0033).
#
# Only this module creates a public entry. Trivy reports a load balancer
# that faces the internet, and .trivyignore.yaml allows that finding for the
# files of this module alone, so a public load balancer anywhere else still
# fails `make check`.
#
# Every task runs the collector of OpenTelemetry (infra/collector) as a
# second container, as the tasks of the contexts do (the module
# context-service, TPL-0035). It sends to AWS X-Ray and Amazon CloudWatch
# through the endpoints of the VPC, never through the NAT gateway.
#
# Only this module lets a task send to the internet: the server signs a
# person in at the provider of OpenID Connect, whose endpoints are reachable
# over the internet alone (TPL-0030, the module identity). It may send HTTPS
# there, through the NAT gateway of the network, and nothing else. Trivy
# reports egress to any address, and .trivyignore.yaml allows that finding
# for this file alone, so such a rule anywhere else still fails `make check`.

locals {
  name           = "${var.environment}-web"
  container_name = "web"
  port           = 3000

  # The port on which the API of every context listens (the module
  # context-service).
  api_port = 8080

  # The collector of the task, the address of its receiver on the loopback
  # address, which the containers of a task share, and the stream of the
  # spans in the log group of the server (infra/collector/config.yaml). The
  # address is not localhost, which Node.js may resolve to the address of
  # IPv6 first, where the collector does not listen.
  collector_name    = "collector"
  collector_address = "http://127.0.0.1:4318"

  # The variables that the module sets for OpenTelemetry, which
  # environment_variables may not set again: the server sends to the
  # collector, and keeps the share of the traces that the environment names
  # (env.hcl). Most traces start in the server, at a request of a browser;
  # the sampler keeps such a trace at that ratio, and the APIs that it calls
  # follow its decision, so that a trace is kept whole or not at all
  # (TPL-0035).
  telemetry_variables = {
    OTEL_EXPORTER_OTLP_ENDPOINT = local.collector_address
    OTEL_TRACES_SAMPLER         = "parentbased_traceidratio"
    OTEL_TRACES_SAMPLER_ARG     = tostring(var.trace_sampling_ratio)
  }
}

data "aws_region" "current" {}

# TLS -----------------------------------------------------------------------

# Unless the caller names a certificate, the module requests one.
resource "aws_acm_certificate" "this" {
  count = var.certificate_arn == null ? 1 : 0

  domain_name       = var.domain_name
  validation_method = "DNS"

  # A new certificate is issued and attached before the old one goes.
  lifecycle {
    create_before_destroy = true
  }
}

# ACM proves the ownership of the name by a record that it asks for. The
# certificate holds one name, so it asks for one record.
locals {
  validation = var.certificate_arn == null ? one(aws_acm_certificate.this[0].domain_validation_options) : null

  # The certificate of the listener: the one given, or the one requested,
  # once ACM has issued it.
  certificate_arn = var.certificate_arn == null ? aws_acm_certificate_validation.this[0].certificate_arn : var.certificate_arn
}

resource "aws_route53_record" "validation" {
  count = var.certificate_arn == null ? 1 : 0

  zone_id         = var.hosted_zone_id
  name            = local.validation.resource_record_name
  type            = local.validation.resource_record_type
  records         = [local.validation.resource_record_value]
  ttl             = 60
  allow_overwrite = true
}

resource "aws_acm_certificate_validation" "this" {
  count = var.certificate_arn == null ? 1 : 0

  certificate_arn         = aws_acm_certificate.this[0].arn
  validation_record_fqdns = [aws_route53_record.validation[0].fqdn]
}

# Load balancer -------------------------------------------------------------

resource "aws_security_group" "load_balancer" {
  name        = "${local.name}-lb"
  description = "The load balancer of the web front end: the public entry."
  vpc_id      = var.vpc_id

  tags = {
    Name = "${local.name}-lb"
  }
}

resource "aws_vpc_security_group_ingress_rule" "https" {
  security_group_id = aws_security_group.load_balancer.id
  description       = "HTTPS from the internet."
  cidr_ipv4         = "0.0.0.0/0"
  from_port         = 443
  to_port           = 443
  ip_protocol       = "tcp"
}

# Port 80 only answers with a redirect to HTTPS.
resource "aws_vpc_security_group_ingress_rule" "http" {
  security_group_id = aws_security_group.load_balancer.id
  description       = "HTTP from the internet, to redirect it to HTTPS."
  cidr_ipv4         = "0.0.0.0/0"
  from_port         = 80
  to_port           = 80
  ip_protocol       = "tcp"
}

resource "aws_vpc_security_group_egress_rule" "to_tasks" {
  security_group_id            = aws_security_group.load_balancer.id
  description                  = "To the tasks of the web front end."
  referenced_security_group_id = aws_security_group.tasks.id
  from_port                    = local.port
  to_port                      = local.port
  ip_protocol                  = "tcp"
}

resource "aws_lb" "this" {
  name               = local.name
  load_balancer_type = "application"
  internal           = false
  subnets            = var.public_subnet_ids
  security_groups    = [aws_security_group.load_balancer.id]

  drop_invalid_header_fields = true
  enable_deletion_protection = var.deletion_protection
}

resource "aws_lb_target_group" "this" {
  name        = local.name
  vpc_id      = var.vpc_id
  target_type = "ip"
  port        = local.port
  protocol    = "HTTP"

  # A task that stops gets this long to finish the requests that it has.
  deregistration_delay = 30

  # The health check of the frontend calls no API: a context that is down
  # must not take the site out of the load balancer.
  health_check {
    path                = "/healthz"
    matcher             = "200"
    interval            = 10
    timeout             = 5
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}

resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.this.arn
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-2021-06"
  certificate_arn   = local.certificate_arn

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.this.arn
  }
}

resource "aws_lb_listener" "http" {
  load_balancer_arn = aws_lb.this.arn
  port              = 80
  protocol          = "HTTP"

  default_action {
    type = "redirect"

    redirect {
      port        = "443"
      protocol    = "HTTPS"
      status_code = "HTTP_301"
    }
  }
}

resource "aws_route53_record" "site" {
  zone_id = var.hosted_zone_id
  name    = var.domain_name
  type    = "A"

  alias {
    name                   = aws_lb.this.dns_name
    zone_id                = aws_lb.this.zone_id
    evaluate_target_health = true
  }
}

# Tasks ---------------------------------------------------------------------

# The tasks accept requests from the load balancer alone. They reach AWS
# through the security group of the services, which they also join, and the
# APIs of `calls` through the rules below.
resource "aws_security_group" "tasks" {
  name        = local.name
  description = "The tasks of the web front end."
  vpc_id      = var.vpc_id

  tags = {
    Name = local.name
  }
}

resource "aws_vpc_security_group_ingress_rule" "from_load_balancer" {
  security_group_id            = aws_security_group.tasks.id
  description                  = "From the load balancer."
  referenced_security_group_id = aws_security_group.load_balancer.id
  from_port                    = local.port
  to_port                      = local.port
  ip_protocol                  = "tcp"
}

# The APIs that the server may call, and only those: the APIs whose
# documents name web in x-callers, which `make gen` writes for the unit of
# web (TPL-0033). This module creates both rules of each call, because the
# units of the APIs are applied first and cannot know the group of the
# tasks. The proxy of Service Connect in the task connects to the proxy in a
# task of the API on the container port of the API.
resource "aws_vpc_security_group_egress_rule" "calls" {
  for_each = var.calls

  security_group_id            = aws_security_group.tasks.id
  description                  = "The API of the context ${each.key}."
  referenced_security_group_id = each.value
  from_port                    = local.api_port
  to_port                      = local.api_port
  ip_protocol                  = "tcp"
}

resource "aws_vpc_security_group_ingress_rule" "calls" {
  for_each = var.calls

  security_group_id            = each.value
  description                  = "The API, from the tasks of the web front end."
  referenced_security_group_id = aws_security_group.tasks.id
  from_port                    = local.api_port
  to_port                      = local.api_port
  ip_protocol                  = "tcp"
}

# The provider of OpenID Connect: its discovery document, its keys, and its
# token endpoint. Amazon Cognito serves a user pool domain through no VPC
# endpoint and publishes no list of its addresses, so the rule names every
# address, on HTTPS alone (TPL-0030).
resource "aws_vpc_security_group_egress_rule" "provider" {
  security_group_id = aws_security_group.tasks.id
  description       = "HTTPS to the provider of OpenID Connect, through the NAT gateway."
  cidr_ipv4         = "0.0.0.0/0"
  from_port         = 443
  to_port           = 443
  ip_protocol       = "tcp"
}

resource "aws_cloudwatch_log_group" "this" {
  name              = "/${var.environment}/web"
  retention_in_days = var.log_retention_days
}

# The stream of the spans of the server, next to its lines. X-Ray would
# create a stream that is missing only if the role of the task may create
# streams; the module creates it, and the role may only write to it.
resource "aws_cloudwatch_log_stream" "spans" {
  name           = "spans/${local.container_name}"
  log_group_name = aws_cloudwatch_log_group.this.name
}

data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

locals {
  # The secrets that a task reads, by the ARN of each: `valueFrom` may add the
  # key of a JSON secret, and its version, after the seven fields of the ARN.
  secret_arns = sort(distinct([for value_from in values(var.secrets) : join(":", slice(split(":", value_from), 0, 7))]))

  # What ECS needs to start a task: the image, the log stream, and exactly
  # the secrets that become its environment. The secrets use the key that AWS
  # manages for Secrets Manager, which a role may use through Secrets Manager
  # without a grant of its own.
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
    ],
    length(local.secret_arns) == 0 ? [] : [{
      sid       = "ReadTheSecrets"
      actions   = ["secretsmanager:GetSecretValue"]
      resources = local.secret_arns
    }],
  )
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
  name               = "${local.name}-execution"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

resource "aws_iam_role_policy" "execution" {
  name   = "start-the-task"
  role   = aws_iam_role.execution.id
  policy = data.aws_iam_policy_document.execution.json
}

# The server calls no AWS service; the collector beside it sends the spans
# and the metrics of the server, with the role of the task, and nothing more
# of X-Ray or CloudWatch (infra/collector/config.yaml):
# - X-Ray takes the spans at its OTLP endpoint with PutTraceSegments, which
#   names no resource, and writes them to the stream of the spans with the
#   identity that signed the request: so the role may put log events into
#   that stream, and create none.
# - CloudWatch takes the metrics at its OTLP endpoint with PutMetricData. An
#   OTLP request names no namespace, and so carries no cloudwatch:namespace:
#   the condition lets that request through and refuses every PutMetricData
#   that names a namespace.
locals {
  task_statements = [
    {
      sid        = "SendSpans"
      actions    = ["xray:PutTraceSegments"]
      resources  = ["*"]
      conditions = []
    },
    {
      sid        = "WriteSpans"
      actions    = ["logs:PutLogEvents"]
      resources  = ["${aws_cloudwatch_log_group.this.arn}:log-stream:${aws_cloudwatch_log_stream.spans.name}"]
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

resource "aws_iam_role" "task" {
  name               = "${local.name}-task"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

resource "aws_iam_role_policy" "task" {
  name   = "send-the-telemetry"
  role   = aws_iam_role.task.id
  policy = data.aws_iam_policy_document.task.json
}

resource "aws_ecs_task_definition" "this" {
  family                   = local.name
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.cpu
  memory                   = var.memory
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = var.cpu_architecture
  }

  container_definitions = jsonencode([
    {
      name      = local.container_name
      image     = var.image
      essential = true

      # The seconds that ECS waits after SIGTERM before it kills the server.
      # ECS sends SIGTERM only after the load balancer has drained the task
      # (deregistration_delay), and the server of Next.js then finishes the
      # requests still in flight before it exits, with no limit of its own;
      # each call that such a request makes to an API gives up after 5
      # seconds (frontend/src/lib/api/server/clients.ts). 60, as for the
      # processes of the contexts, leaves room for a request that makes
      # several calls in turn, and costs nothing when the server exits
      # sooner. Fargate allows at most 120.
      stopTimeout = 60

      readonlyRootFilesystem = true
      linuxParameters = {
        capabilities = {
          drop = ["ALL"]
        }
      }

      portMappings = [
        {
          name          = "http"
          containerPort = local.port
          protocol      = "tcp"
          appProtocol   = "http"
        }
      ]

      environment = [
        for name, value in merge(var.environment_variables, local.telemetry_variables) : {
          name  = name
          value = value
        }
      ]

      # ECS reads each secret from Secrets Manager into a variable when the
      # task starts, so the server calls no AWS API for it, and the task
      # definition holds the ARN alone (TPL-0014).
      secrets = [
        for name in sort(keys(var.secrets)) : {
          name      = name
          valueFrom = var.secrets[name]
        }
      ]

      # The command of the image's HEALTHCHECK, which ECS does not read
      # (frontend/Dockerfile).
      healthCheck = {
        command     = ["CMD", "/nodejs/bin/node", "/app/healthcheck.mjs"]
        interval    = 10
        timeout     = 3
        retries     = 3
        startPeriod = 30
      }

      # The server starts once the collector has started, and stops before
      # the collector does, which sends on what the server sent while it
      # stopped. The collector has no health check to wait for: its image
      # holds no program that could ask it. Until its receiver listens, the
      # SDK of the server holds the telemetry and tries again.
      dependsOn = [{ containerName = local.collector_name, condition = "START" }]

      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.this.name
          awslogs-region        = data.aws_region.current.region
          awslogs-stream-prefix = local.container_name
        }
      }
    },

    # The collector (infra/collector), as in the tasks of the contexts. It is
    # essential, as the server is: when it stops, ECS stops the task and the
    # service starts another, and a deployment whose collector cannot start
    # fails like one whose server cannot, and stops at the circuit breaker. A
    # server without its collector would run on and lose its telemetry
    # unseen. The cost: a collector that crashes stops the server beside it,
    # which gets SIGTERM and its stopTimeout to finish the requests in flight,
    # and a request that the load balancer still sends to the task until it
    # deregisters it can fail; the service then starts a new task.
    {
      name      = local.collector_name
      image     = var.collector.image
      essential = true

      # The memory that the container reserves, and the most that it may
      # use. The memory_limiter of the collector refuses data above 60 % of
      # the limit, and GOMEMLIMIT makes Go collect its garbage before 80 %.
      # It reserves no CPU of its own: with a share for the collector alone,
      # the server would get the smaller part when both are busy.
      memoryReservation = var.collector.memory_reservation
      memory            = var.collector.memory

      environment = [for name, value in {
        AWS_REGION       = data.aws_region.current.region
        GOMEMLIMIT       = "${floor(var.collector.memory * 0.8)}MiB"
        SPANS_LOG_GROUP  = aws_cloudwatch_log_group.this.name
        SPANS_LOG_STREAM = aws_cloudwatch_log_stream.spans.name
      } : { name = name, value = value }]

      user                   = "10001:10001"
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
          awslogs-stream-prefix = "${local.container_name}-${local.collector_name}"
        }
      }
    },
  ])
}

resource "aws_ecs_service" "this" {
  name            = "web"
  cluster         = var.cluster_arn
  task_definition = aws_ecs_task_definition.this.arn
  desired_count   = var.desired_count
  launch_type     = "FARGATE"

  enable_execute_command = false

  # The tasks carry the tags of their service, such as the default tags of
  # the environment, for the bill.
  enable_ecs_managed_tags = true
  propagate_tags          = "SERVICE"

  # A deployment that does not become healthy is rolled back.
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  network_configuration {
    subnets          = var.subnet_ids
    security_groups  = [aws_security_group.tasks.id, var.services_security_group_id]
    assign_public_ip = false
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.this.arn
    container_name   = local.container_name
    container_port   = local.port
  }

  # A client of Service Connect: the server resolves the names of the
  # contexts, and offers no name itself. The rules of `calls` let it reach
  # the APIs that it may call alone.
  service_connect_configuration {
    enabled   = true
    namespace = var.namespace_arn

    # The proxy of Service Connect logs next to the server.
    log_configuration {
      log_driver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.this.name
        awslogs-region        = data.aws_region.current.region
        awslogs-stream-prefix = "service-connect"
      }
    }
  }

  # The target group must belong to a listener before a service may use it.
  # The tasks of a new task definition start once the execution role may read
  # their secrets, such as the private key of a new generation
  # (docs/guides/replace-a-key.md).
  depends_on = [aws_lb_listener.https, aws_iam_role_policy.execution]
}

# Working hours --------------------------------------------------------------
#
# In an environment with working hours (TPL-0034), Application Auto Scaling
# stops the service at the end of the hours and starts it again at their
# start, as the module context-service does for every service of a context,
# where the comment gives the sources. A scheduled action sets the minimum
# and the maximum capacity of a scalable target, and Application Auto Scaling
# moves the desired count inside them. Outside the hours the load balancer
# has no target and answers 503; the alarm on the 5xx of the site does not
# count them while the service wants no task (infra/modules/monitoring).
#
# Terraform still owns the desired count: the target has it as its minimum
# and its maximum, and no lifecycle block ignores a change of either. Outside
# the hours, a plan shows the service and its target going from 0 back to
# `desired_count`, and an apply sets both, so a deployment outside the hours
# starts the tasks. The end recurs every day, the start on the days of the
# hours.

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
  count = var.working_hours == null ? 0 : 1

  service_namespace  = "ecs"
  scalable_dimension = "ecs:service:DesiredCount"
  resource_id        = "service/${local.cluster_name}/${aws_ecs_service.this.name}"
  min_capacity       = var.desired_count
  max_capacity       = var.desired_count
}

resource "aws_appautoscaling_scheduled_action" "stop" {
  count = length(aws_appautoscaling_target.this)

  name               = "${aws_ecs_service.this.name}-stop"
  service_namespace  = aws_appautoscaling_target.this[0].service_namespace
  resource_id        = aws_appautoscaling_target.this[0].resource_id
  scalable_dimension = aws_appautoscaling_target.this[0].scalable_dimension
  schedule           = local.hours_schedules.stop
  timezone           = var.working_hours.time_zone

  scalable_target_action {
    min_capacity = 0
    max_capacity = 0
  }
}

resource "aws_appautoscaling_scheduled_action" "start" {
  count = length(aws_appautoscaling_target.this)

  name               = "${aws_ecs_service.this.name}-start"
  service_namespace  = aws_appautoscaling_target.this[0].service_namespace
  resource_id        = aws_appautoscaling_target.this[0].resource_id
  scalable_dimension = aws_appautoscaling_target.this[0].scalable_dimension
  schedule           = local.hours_schedules.start
  timezone           = var.working_hours.time_zone

  scalable_target_action {
    min_capacity = aws_appautoscaling_target.this[0].min_capacity
    max_capacity = aws_appautoscaling_target.this[0].max_capacity
  }
}
