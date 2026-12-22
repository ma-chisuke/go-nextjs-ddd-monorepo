# What the module plans, without an AWS account: the provider is a mock, so
# `terraform test` needs no credentials and creates nothing. The mock makes
# up the values that AWS would compute, such as the URL of a queue, during
# the plan already, so that the assertions can read them.

mock_provider "aws" {
  override_during = plan

  mock_data "aws_region" {
    defaults = {
      region = "ap-northeast-1"
    }
  }

  mock_data "aws_caller_identity" {
    defaults = {
      account_id = "123456789012"
    }
  }

  mock_data "aws_partition" {
    defaults = {
      partition = "aws"
    }
  }

  mock_data "aws_iam_policy_document" {
    defaults = {
      json = "{}"
    }
  }

  mock_resource "aws_cloudwatch_log_group" {
    defaults = {
      arn = "arn:aws:logs:ap-northeast-1:123456789012:log-group:/test/reservation"
    }
  }

  mock_resource "aws_security_group" {
    defaults = {
      id = "sg-0context"
    }
  }

  mock_resource "aws_sqs_queue" {
    defaults = {
      url = "https://sqs.ap-northeast-1.amazonaws.com/123456789012/notification-events"
      arn = "arn:aws:sqs:ap-northeast-1:123456789012:notification-events"
    }
  }
}

# Reservation: an API, and the relay of its outbox, which publishes events.
variables {
  environment    = "test"
  name           = "reservation"
  image          = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/reservation:1.0.0"
  repository_arn = "arn:aws:ecr:ap-northeast-1:123456789012:repository/reservation"
  cluster_arn    = "arn:aws:ecs:ap-northeast-1:123456789012:cluster/test"
  namespace_arn  = "arn:aws:servicediscovery:ap-northeast-1:123456789012:namespace/ns-test"
  vpc_id         = "vpc-0test"
  subnet_ids     = ["subnet-0a", "subnet-0c"]

  services_security_group_id = "sg-0services"

  # The document of Facility names Reservation in x-callers (TPL-0033).
  calls = {
    facility = "sg-0facility"
  }

  database = {
    security_group_id = "sg-0database"
    secret_arn        = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf"
  }

  # The API signs its calls to Facility with the private key of Reservation,
  # and verifies the tokens of web, its one caller, with both public keys of
  # web while web replaces its key, as the module keys hands them on. The
  # relay neither signs nor verifies.
  api = {
    secrets = {
      API_TOKEN_SIGNING_KEY      = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/reservation/1/private-AbCdEf"
      API_TOKEN_PUBLIC_KEY_1_WEB = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/web/2/public-GhIjKl"
      API_TOKEN_PUBLIC_KEY_2_WEB = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/web/1/public-MnOpQr"
    }
  }
  workers = {
    relay = { command = ["relay"] }
  }

  environment_variables = {
    FACILITY_API_URL = "http://facility:8080"
  }

  event_bus = {
    name = "contexts"
    arn  = "arn:aws:events:ap-northeast-1:123456789012:event-bus/contexts"
  }
  publishes_events = true

  collector = {
    image          = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
    repository_arn = "arn:aws:ecr:ap-northeast-1:123456789012:repository/collector"
  }
  trace_sampling_ratio = 1

  # An environment whose services run all the time, as prd (TPL-0034).
  working_hours = null
}

run "an_api_and_a_worker_that_publishes" {
  command = plan

  assert {
    condition     = toset(keys(aws_ecs_service.this)) == toset(["reservation", "reservation-relay"])
    error_message = "The API is the service <name>, and each worker the service <name>-<key>."
  }

  assert {
    condition     = output.service_names == tolist(["reservation", "reservation-relay"])
    error_message = "service_names lists the services of the context."
  }

  assert {
    condition     = !contains(keys(jsondecode(aws_ecs_task_definition.this["reservation"].container_definitions)[0]), "command")
    error_message = "The API runs the image with no command."
  }

  assert {
    condition     = jsondecode(aws_ecs_task_definition.this["reservation-relay"].container_definitions)[0].command == ["relay"]
    error_message = "The relay runs the image with the argument relay."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[0].image == "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/reservation:1.0.0"
    ])
    error_message = "Every process runs the image of the context."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this : {
        for variable in jsondecode(definition.container_definitions)[0].environment : variable.name => variable.value
        } == {
        AWS_REGION                  = "ap-northeast-1"
        EVENT_BUS_NAME              = "contexts"
        FACILITY_API_URL            = "http://facility:8080"
        OTEL_EXPORTER_OTLP_ENDPOINT = "http://127.0.0.1:4318"
        OTEL_TRACES_SAMPLER         = "parentbased_traceidratio"
        OTEL_TRACES_SAMPLER_ARG     = "1"
      }
    ])
    error_message = "Every process gets the variables of the context, the Region, the name of the bus, and those of OpenTelemetry."
  }

  assert {
    condition     = output.api_url == "http://reservation:8080" && output.events_queue_url == null
    error_message = "The API is reached at http://<name>:8080, and a context without a subscription has no queue."
  }

  assert {
    condition     = output.relays == tolist(["reservation-relay"]) && output.subscription == null
    error_message = "The worker that runs relay in a context that publishes is the relay of its outbox, which the alarms watch; a context without a subscription has nothing of one to watch."
  }

  assert {
    condition     = length(module.jobs) == 0 && output.jobs == null
    error_message = "A context without jobs has no schedule, no dead-letter queue of schedules, and no role of Scheduler."
  }

  assert {
    condition     = keys(aws_ecs_task_definition.this) == keys(aws_ecs_service.this)
    error_message = "A context without a job of the way task has no task definition but those of its services."
  }
}

run "the_api_serves_through_service_connect" {
  command = plan

  assert {
    condition = (
      aws_ecs_service.this["reservation"].service_connect_configuration[0].enabled
      && aws_ecs_service.this["reservation"].service_connect_configuration[0].namespace == "arn:aws:servicediscovery:ap-northeast-1:123456789012:namespace/ns-test"
      && length(aws_ecs_service.this["reservation"].service_connect_configuration[0].service) == 1
    )
    error_message = "The API is a service of Service Connect in the namespace of the environment."
  }

  assert {
    condition = (
      aws_ecs_service.this["reservation"].service_connect_configuration[0].service[0].port_name == "http"
      && aws_ecs_service.this["reservation"].service_connect_configuration[0].service[0].discovery_name == "reservation"
      && aws_ecs_service.this["reservation"].service_connect_configuration[0].service[0].client_alias[0].dns_name == "reservation"
      && aws_ecs_service.this["reservation"].service_connect_configuration[0].service[0].client_alias[0].port == 8080
    )
    error_message = "The API serves under the name of the context, on 8080."
  }

  assert {
    condition = jsondecode(aws_ecs_task_definition.this["reservation"].container_definitions)[0].portMappings == [{
      name          = "http"
      containerPort = 8080
      protocol      = "tcp"
      appProtocol   = "http"
    }]
    error_message = "The container of the API names its port http, the name by which Service Connect knows it."
  }

  assert {
    condition = (
      aws_ecs_service.this["reservation-relay"].service_connect_configuration[0].enabled
      && length(aws_ecs_service.this["reservation-relay"].service_connect_configuration[0].service) == 0
      && !contains(keys(jsondecode(aws_ecs_task_definition.this["reservation-relay"].container_definitions)[0]), "portMappings")
    )
    error_message = "A worker is a client of Service Connect only, and publishes no port."
  }
}

# The tasks of a context reach nothing outside the VPC but the AWS services,
# through the endpoints, also with the NAT gateway in place (TPL-0014,
# TPL-0030). The rehearsal reads every rule of the groups of the tasks of stg,
# whose network has the NAT gateway (tools/scripts/infra-egress.sh).
run "nothing_can_be_reached_from_outside" {
  command = plan

  assert {
    condition = alltrue([
      for service in aws_ecs_service.this :
      service.network_configuration[0].assign_public_ip == false
      && toset(service.network_configuration[0].subnets) == toset(["subnet-0a", "subnet-0c"])
      && length(service.load_balancer) == 0
    ])
    error_message = "A service runs in the private subnets, with no public address and no load balancer."
  }

  assert {
    condition = alltrue(concat(
      [
        for rule in [aws_vpc_security_group_egress_rule.database, aws_vpc_security_group_ingress_rule.database] :
        rule.cidr_ipv4 == null && rule.cidr_ipv6 == null && rule.prefix_list_id == null
      ],
      [
        for rule in values(aws_vpc_security_group_egress_rule.calls) :
        rule.cidr_ipv4 == null && rule.cidr_ipv6 == null && rule.prefix_list_id == null
      ],
      [
        for rule in values(aws_vpc_security_group_ingress_rule.calls) :
        rule.cidr_ipv4 == null && rule.cidr_ipv6 == null && rule.prefix_list_id == null
      ],
    ))
    error_message = "A rule of the context names a security group, never an address range: the private subnets have a route to the internet through the NAT gateway, for the web tasks, so the rules alone keep a context inside the VPC (TPL-0030)."
  }

  assert {
    condition = (
      aws_vpc_security_group_egress_rule.database.referenced_security_group_id == "sg-0database"
      && aws_vpc_security_group_egress_rule.database.from_port == 5432
      && aws_vpc_security_group_ingress_rule.database.security_group_id == "sg-0database"
      && aws_vpc_security_group_ingress_rule.database.from_port == 5432
    )
    error_message = "The tasks reach PostgreSQL, and the database accepts them."
  }

  assert {
    condition = alltrue([
      for service in aws_ecs_service.this :
      service.network_configuration[0].security_groups == toset(["sg-0context", "sg-0services"])
    ])
    error_message = "A task joins the group of its context and the group of the services."
  }
}

# Reservation calls Facility, whose document names it (TPL-0033): the group of
# Reservation may send to the group of Facility on 8080, the group of
# Facility accepts it, and nothing more.
run "the_context_reaches_the_apis_that_it_may_call_alone" {
  command = plan

  assert {
    condition = (
      toset(keys(aws_vpc_security_group_egress_rule.calls)) == toset(["facility"])
      && aws_vpc_security_group_egress_rule.calls["facility"].security_group_id == "sg-0context"
      && aws_vpc_security_group_egress_rule.calls["facility"].referenced_security_group_id == "sg-0facility"
      && aws_vpc_security_group_egress_rule.calls["facility"].from_port == 8080
      && aws_vpc_security_group_egress_rule.calls["facility"].to_port == 8080
      && aws_vpc_security_group_egress_rule.calls["facility"].ip_protocol == "tcp"
    )
    error_message = "The group of the context may send to the group of each API in calls, on 8080, and to no other API."
  }

  assert {
    condition = (
      toset(keys(aws_vpc_security_group_ingress_rule.calls)) == toset(["facility"])
      && aws_vpc_security_group_ingress_rule.calls["facility"].security_group_id == "sg-0facility"
      && aws_vpc_security_group_ingress_rule.calls["facility"].referenced_security_group_id == "sg-0context"
      && aws_vpc_security_group_ingress_rule.calls["facility"].from_port == 8080
      && aws_vpc_security_group_ingress_rule.calls["facility"].to_port == 8080
      && aws_vpc_security_group_ingress_rule.calls["facility"].ip_protocol == "tcp"
    )
    error_message = "The group of each API in calls accepts the group of the context on 8080, and the module lets the context into no other API."
  }

  assert {
    condition = (
      alltrue([for rule in values(aws_vpc_security_group_ingress_rule.calls) : rule.security_group_id != aws_security_group.this.id])
      && aws_vpc_security_group_ingress_rule.database.security_group_id != aws_security_group.this.id
    )
    error_message = "The module lets nothing into the group of its own context: the unit of each caller of the API adds the rule for that caller."
  }
}

run "the_tasks_are_hardened" {
  command = plan

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      definition.network_mode == "awsvpc" && definition.requires_compatibilities == toset(["FARGATE"])
    ])
    error_message = "A task runs on Fargate in the network mode awsvpc."
  }

  assert {
    condition = alltrue(flatten([
      for definition in aws_ecs_task_definition.this : [
        for container in jsondecode(definition.container_definitions) :
        container.readonlyRootFilesystem == true
        && container.linuxParameters.capabilities == { drop = ["ALL"] }
        && !contains(keys(container), "privileged")
      ]
    ]))
    error_message = "Every container, the process and the collector, has a read-only root file system and no Linux capability."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[0].healthCheck.command == ["CMD", "/service", "healthcheck"]
    ])
    error_message = "Every process, a worker too, is checked with the health check of the image."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[0].logConfiguration.options["awslogs-group"] == "/test/reservation"
    ])
    error_message = "Every process writes its logs to the log group of the context."
  }

  assert {
    condition = alltrue([
      for service in aws_ecs_service.this :
      service.enable_execute_command == false
      && service.deployment_circuit_breaker[0].enable && service.deployment_circuit_breaker[0].rollback
      && service.propagate_tags == "SERVICE"
    ])
    error_message = "A service has no ECS Exec, rolls a failed deployment back, and tags its tasks."
  }
}

# Every task runs the collector of OpenTelemetry beside its process
# (TPL-0035): the process first in the definition, the collector second.
run "every_task_runs_a_collector" {
  command = plan

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      [for container in jsondecode(definition.container_definitions) : container.name] == ["reservation", "collector"]
    ])
    error_message = "A task runs two containers: its process and the collector."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[1].image == "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
      && jsondecode(definition.container_definitions)[0].essential == true
      && jsondecode(definition.container_definitions)[1].essential == true
    ])
    error_message = "The collector runs the image of the collector, and both containers are essential: a task whose collector stopped is replaced."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[1].memoryReservation == 64
      && jsondecode(definition.container_definitions)[1].memory == 128
      && !contains(keys(jsondecode(definition.container_definitions)[1]), "cpu")
      && !contains(keys(jsondecode(definition.container_definitions)[0]), "cpu")
      && definition.cpu == "256" && definition.memory == "512"
    ])
    error_message = "The collector reserves 64 MiB and may use 128, neither container weighs its share of CPU, and the task keeps its size."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[1].user == "10001:10001"
    ])
    error_message = "The collector runs as the user of its image, not as root."
  }

  assert {
    condition = {
      for service, definition in aws_ecs_task_definition.this : service => {
        for variable in jsondecode(definition.container_definitions)[1].environment : variable.name => variable.value
      }
      } == {
      reservation = {
        AWS_REGION       = "ap-northeast-1"
        GOMEMLIMIT       = "102MiB"
        SPANS_LOG_GROUP  = "/test/reservation"
        SPANS_LOG_STREAM = "spans/api"
      }
      reservation-relay = {
        AWS_REGION       = "ap-northeast-1"
        GOMEMLIMIT       = "102MiB"
        SPANS_LOG_GROUP  = "/test/reservation"
        SPANS_LOG_STREAM = "spans/relay"
      }
    }
    error_message = "The collector gets the Region, a limit for Go at 80 % of its memory, and the log group and the stream of the spans of its process."
  }

  assert {
    condition = {
      for service, stream in aws_cloudwatch_log_stream.spans : service => [stream.log_group_name, stream.name]
      } == {
      reservation       = ["/test/reservation", "spans/api"]
      reservation-relay = ["/test/reservation", "spans/relay"]
    }
    error_message = "The module creates the stream of the spans of each process in the log group of the context."
  }

  assert {
    condition = {
      for service, definition in aws_ecs_task_definition.this :
      service => jsondecode(definition.container_definitions)[1].logConfiguration.options
      } == {
      reservation = {
        awslogs-group         = "/test/reservation"
        awslogs-region        = "ap-northeast-1"
        awslogs-stream-prefix = "api-collector"
      }
      reservation-relay = {
        awslogs-group         = "/test/reservation"
        awslogs-region        = "ap-northeast-1"
        awslogs-stream-prefix = "relay-collector"
      }
    }
    error_message = "The collector logs to the log group of the context, under a prefix of its own after that of its process."
  }
}

run "the_process_starts_after_its_collector_and_sends_to_it" {
  command = plan

  variables {
    trace_sampling_ratio = 0.1
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[0].dependsOn == [{ containerName = "collector", condition = "START" }]
      && !contains(keys(jsondecode(definition.container_definitions)[1]), "dependsOn")
    ])
    error_message = "The process starts once the collector has started, and so stops before it."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this : {
        for variable in jsondecode(definition.container_definitions)[0].environment : variable.name => variable.value
        if startswith(variable.name, "OTEL_")
        } == {
        OTEL_EXPORTER_OTLP_ENDPOINT = "http://127.0.0.1:4318"
        OTEL_TRACES_SAMPLER         = "parentbased_traceidratio"
        OTEL_TRACES_SAMPLER_ARG     = "0.1"
      }
    ])
    error_message = "The process sends to the receiver of the collector on the loopback address, and keeps the share of the traces of the environment, after the decision of its caller."
  }
}

# The role of the tasks may send spans and metrics through the collector, and
# nothing more of X-Ray, CloudWatch, or CloudWatch Logs.
run "the_role_may_send_spans_and_metrics_and_nothing_more" {
  command = plan

  assert {
    condition = {
      for statement in local.collector_statements : statement.sid => [statement.actions, statement.resources, statement.conditions]
      } == {
      SendSpans   = [["xray:PutTraceSegments"], ["*"], []]
      WriteSpans  = [["logs:PutLogEvents"], ["arn:aws:logs:ap-northeast-1:123456789012:log-group:/test/reservation:log-stream:spans/*"], []]
      SendMetrics = [["cloudwatch:PutMetricData"], ["*"], [{ test = "Null", variable = "cloudwatch:namespace", values = ["true"] }]]
    }
    error_message = "The collector may put spans into X-Ray and write them to the streams of the spans of the context, and put metrics without a namespace, the OTLP kind, into CloudWatch."
  }

  assert {
    condition = alltrue([
      for statement in local.task_statements : alltrue([
        for action in statement.actions :
        !can(regex("^(xray|cloudwatch|logs):", action)) || contains(local.collector_statements, statement)
      ])
    ])
    error_message = "No other statement names an action of X-Ray, CloudWatch, or CloudWatch Logs."
  }

  assert {
    condition = (
      length(data.aws_iam_policy_document.task.statement) == length(local.task_statements)
      && jsonencode([
        for condition in one([for statement in data.aws_iam_policy_document.task.statement : statement if statement.sid == "SendMetrics"]).condition :
        [condition.test, condition.variable, condition.values]
      ]) == jsonencode([["Null", "cloudwatch:namespace", ["true"]]])
    )
    error_message = "The policy of the role holds every statement, the condition on the namespace of the metrics with it."
  }
}

# ECS kills a process stopTimeout seconds after SIGTERM. The API needs up to
# 20 of them for the requests in flight, and the relay less.
run "a_process_gets_time_to_stop" {
  command = plan

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      jsondecode(definition.container_definitions)[0].stopTimeout == 60
    ])
    error_message = "ECS lets every process stop for 60 seconds before it kills it."
  }
}

# Without database.has_reader, no task names the key read_url of the
# secret: the reader endpoint reaches the writer, and a second pool would
# only add connections to it.
run "the_database_url_comes_from_the_secret" {
  command = plan

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      contains(jsondecode(definition.container_definitions)[0].secrets, {
        name      = "DATABASE_URL"
        valueFrom = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:url::"
      })
      && !contains([for secret in jsondecode(definition.container_definitions)[0].secrets : secret.name], "DATABASE_READ_URL")
      && !contains([for variable in jsondecode(definition.container_definitions)[0].environment : variable.name], "DATABASE_URL")
    ])
    error_message = "DATABASE_URL comes from the key url of the secret, and never as a plain variable; without a reader, no process gets DATABASE_READ_URL."
  }
}

# Each process gets the secrets of its own, beyond that of the database: the
# API its keys, and the relay, which neither signs nor verifies a token, none.
run "the_api_gets_its_keys_and_the_relay_none" {
  command = plan

  assert {
    condition = {
      for secret in jsondecode(aws_ecs_task_definition.this["reservation"].container_definitions)[0].secrets : secret.name => secret.valueFrom
      } == {
      DATABASE_URL               = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:url::"
      API_TOKEN_SIGNING_KEY      = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/reservation/1/private-AbCdEf"
      API_TOKEN_PUBLIC_KEY_1_WEB = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/web/2/public-GhIjKl"
      API_TOKEN_PUBLIC_KEY_2_WEB = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/web/1/public-MnOpQr"
    }
    error_message = "The API gets its private key and the public keys of its caller, each in its place, as secrets of ECS."
  }

  assert {
    condition = jsondecode(aws_ecs_task_definition.this["reservation-relay"].container_definitions)[0].secrets == [{
      name      = "DATABASE_URL"
      valueFrom = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:url::"
    }]
    error_message = "The relay, which neither signs nor verifies a token, gets the secret of the database alone."
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this :
      length(setintersection([for variable in jsondecode(definition.container_definitions)[0].environment : variable.name], keys(var.api.secrets))) == 0
    ])
    error_message = "No key is a plain environment variable."
  }
}

# A worker that calls an API signs its calls, and gets the private key of the
# context.
run "a_worker_that_calls_an_api_gets_its_private_key" {
  command = plan

  variables {
    name           = "notification"
    image          = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/notification:1.0.0"
    repository_arn = "arn:aws:ecr:ap-northeast-1:123456789012:repository/notification"
    api            = null
    workers = {
      worker = {
        command = []
        secrets = {
          API_TOKEN_SIGNING_KEY = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/notification/1/private-StUvWx"
        }
      }
    }
    publishes_events = false
  }

  assert {
    condition = {
      for secret in jsondecode(aws_ecs_task_definition.this["notification-worker"].container_definitions)[0].secrets : secret.name => secret.valueFrom
      } == {
      DATABASE_URL          = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:url::"
      API_TOKEN_SIGNING_KEY = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/notification/1/private-StUvWx"
    }
    error_message = "A worker gets the secrets that its unit gives it."
  }

  assert {
    condition = toset(one([for statement in local.execution_statements : statement.resources if statement.sid == "ReadTheSecrets"])) == toset([
      "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf",
      "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/notification/1/private-StUvWx",
    ])
    error_message = "The execution role reads the secret of the database and the secrets of the worker."
  }
}

run "the_read_url_comes_from_the_secret_with_a_reader" {
  command = plan

  variables {
    database = {
      security_group_id = "sg-0database"
      secret_arn        = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf"
      has_reader        = true
    }
  }

  assert {
    condition = alltrue([
      for definition in aws_ecs_task_definition.this : {
        for secret in jsondecode(definition.container_definitions)[0].secrets : secret.name => secret.valueFrom
        if startswith(secret.name, "DATABASE_")
        } == {
        DATABASE_URL      = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:url::"
        DATABASE_READ_URL = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:read_url::"
      }
      && !contains([for variable in jsondecode(definition.container_definitions)[0].environment : variable.name], "DATABASE_READ_URL")
    ])
    error_message = "With a reader, every process, the API and the relay alike, gets DATABASE_READ_URL from the key read_url of the same secret, next to DATABASE_URL, and never as a plain variable."
  }

  assert {
    condition     = contains(one([for statement in local.execution_statements : statement.resources if statement.sid == "ReadTheSecrets"]), "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf") && length(one([for statement in local.execution_statements : statement.resources if statement.sid == "ReadTheSecrets"])) == 4
    error_message = "The reader needs no other secret: the execution role reads the one secret of the database, besides the keys of the API."
  }
}

run "the_execution_role_starts_the_tasks_of_this_context_alone" {
  command = plan

  assert {
    condition = {
      for statement in local.execution_statements : statement.sid => toset(statement.resources)
      } == {
      SignInToTheRegistry = toset(["*"])
      PullTheImages = toset([
        "arn:aws:ecr:ap-northeast-1:123456789012:repository/reservation",
        "arn:aws:ecr:ap-northeast-1:123456789012:repository/collector",
      ])
      WriteTheLogs = toset(["arn:aws:logs:ap-northeast-1:123456789012:log-group:/test/reservation:*"])
      ReadTheSecrets = toset([
        "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf",
        "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/reservation/1/private-AbCdEf",
        "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/web/2/public-GhIjKl",
        "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/web/1/public-MnOpQr",
      ])
    }
    error_message = "The execution role may pull the images of the context and of the collector, write its logs, and read exactly the secrets of its tasks, by the ARN of each: no private key of another signer, and no public key that no process of the context reads. Only the token of the registry takes no resource."
  }

  assert {
    condition     = length(data.aws_iam_policy_document.execution.statement) == length(local.execution_statements)
    error_message = "The policy of the execution role holds the statements of local.execution_statements."
  }
}

run "a_secret_under_a_key_of_the_team_needs_that_key" {
  command = plan

  variables {
    database = {
      security_group_id = "sg-0database"
      secret_arn        = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf"
      kms_key_arn       = "arn:aws:kms:ap-northeast-1:123456789012:key/0123abcd-0123-abcd-0123-0123456789ab"
    }
  }

  assert {
    condition = toset(one([
      for statement in local.execution_statements : statement.resources
      if statement.sid == "DecryptTheSecrets"
    ])) == toset(["arn:aws:kms:ap-northeast-1:123456789012:key/0123abcd-0123-abcd-0123-0123456789ab"])
    error_message = "With database.kms_key_arn, the execution role may decrypt with that key alone."
  }
}

run "the_role_of_a_publisher_may_put_events_on_the_bus" {
  command = plan

  assert {
    condition     = [for statement in local.task_statements : statement.sid] == ["SendSpans", "WriteSpans", "SendMetrics", "PublishEvents"]
    error_message = "A context that publishes and consumes nothing may use the bus alone, beside what its collectors send."
  }

  assert {
    condition = (
      toset(local.task_statements[3].actions) == toset(["events:DescribeEventBus", "events:PutEvents"])
      && toset(local.task_statements[3].resources) == toset(["arn:aws:events:ap-northeast-1:123456789012:event-bus/contexts"])
    )
    error_message = "The relay may describe the bus and put events on it, on that bus alone."
  }

  assert {
    condition     = aws_iam_role_policy.task.name == "run-the-context"
    error_message = "The role of the tasks has its policy."
  }
}

# Notification: a worker alone, which runs the image as it is and reads the
# queue of the context.
run "a_worker_alone_that_consumes" {
  command = plan

  variables {
    name           = "notification"
    image          = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/notification:1.0.0"
    repository_arn = "arn:aws:ecr:ap-northeast-1:123456789012:repository/notification"
    api            = null
    workers = {
      worker = { command = [] }
    }
    environment_variables = {
      SMTP_ADDR = "email-smtp.ap-northeast-1.amazonaws.com:587"
    }
    publishes_events = false
    calls            = {}
    subscription = {
      sources     = ["/contexts/reservation"]
      event_types = ["reservation.ReservationConfirmed.v1", "reservation.ReservationCancelled.v1"]
    }
    iam_statements = [{
      actions   = ["ses:SendEmail"]
      resources = ["arn:aws:ses:ap-northeast-1:123456789012:identity/example.com"]
    }]
  }

  assert {
    condition     = keys(aws_ecs_service.this) == ["notification-worker"]
    error_message = "A context without an API runs its worker alone."
  }

  assert {
    condition     = !contains(keys(jsondecode(aws_ecs_task_definition.this["notification-worker"].container_definitions)[0]), "command")
    error_message = "A worker with an empty command runs the image as it is."
  }

  assert {
    condition     = jsondecode(aws_ecs_task_definition.this["notification-worker"].container_definitions)[0].stopTimeout == 60
    error_message = "The consumer gets 60 seconds after SIGTERM to finish the event in hand, which takes up to 25."
  }

  assert {
    condition = {
      for variable in jsondecode(aws_ecs_task_definition.this["notification-worker"].container_definitions)[0].environment : variable.name => variable.value
      } == {
      AWS_REGION                  = "ap-northeast-1"
      EVENTS_QUEUE_URL            = "https://sqs.ap-northeast-1.amazonaws.com/123456789012/notification-events"
      SMTP_ADDR                   = "email-smtp.ap-northeast-1.amazonaws.com:587"
      OTEL_EXPORTER_OTLP_ENDPOINT = "http://127.0.0.1:4318"
      OTEL_TRACES_SAMPLER         = "parentbased_traceidratio"
      OTEL_TRACES_SAMPLER_ARG     = "1"
    }
    error_message = "The worker gets the URL of its queue, and no name of a bus."
  }

  assert {
    condition     = output.api_url == null && output.events_queue_url == "https://sqs.ap-northeast-1.amazonaws.com/123456789012/notification-events"
    error_message = "A context without an API has no URL, and a subscriber has a queue."
  }

  assert {
    condition = (
      length(output.relays) == 0
      && output.subscription.queue_name == "notification-events"
      && output.subscription.dead_letter_queue_name == "notification-events-dlq"
      && output.subscription.undelivered_queue_name == "notification-events-undelivered"
      && output.subscription.rule_name == "notification-events"
    )
    error_message = "A context that does not publish has no relay, and the alarms watch the queue, both dead-letter queues, and the rule of a subscriber by their names."
  }

  assert {
    condition = (
      module.subscription[0].queue_url == output.events_queue_url
      && length(aws_ecs_service.this["notification-worker"].service_connect_configuration[0].service) == 0
    )
    error_message = "The subscription is the queue of the context, and the worker serves nothing."
  }

  assert {
    condition     = length(aws_vpc_security_group_egress_rule.calls) == 0 && length(aws_vpc_security_group_ingress_rule.calls) == 0
    error_message = "A context that may call no API has no rule on 8080, and nothing lets a task into its group: it has no API."
  }

  assert {
    condition     = [for statement in local.task_statements : statement.sid] == ["SendSpans", "WriteSpans", "SendMetrics", "ConsumeEvents", null]
    error_message = "A context that consumes and does not publish may use its queue, and what iam_statements add, beside what its collectors send; not the bus."
  }

  assert {
    condition = (
      toset(local.task_statements[3].actions) == toset(["sqs:DeleteMessage", "sqs:ReceiveMessage"])
      && toset(local.task_statements[3].resources) == toset(["arn:aws:sqs:ap-northeast-1:123456789012:notification-events"])
      && toset(local.task_statements[4].actions) == toset(["ses:SendEmail"])
    )
    error_message = "The worker may receive and delete the messages of its own queue alone."
  }

  assert {
    condition     = length(module.jobs) == 0 && output.jobs == null
    error_message = "A context without jobs has no schedule, no dead-letter queue of schedules, and no role of Scheduler."
  }

  assert {
    condition     = keys(aws_ecs_task_definition.this) == keys(aws_ecs_service.this)
    error_message = "A context without a job of the way task has no task definition but those of its services."
  }

  assert {
    condition     = aws_cloudwatch_log_stream.spans["notification-worker"].name == "spans/worker"
    error_message = "The spans of the worker go to the stream spans/worker."
  }
}

# Reservation with its consumer and a job of the first way of TPL-0036: the
# schedule sends to the queue of the subscription, with its own retry policy
# and dead-letter queue, and with a role that may send to that queue alone,
# beside the dead-letter queue.
run "a_consumer_with_a_job_through_its_queue" {
  command = plan

  variables {
    workers = {
      relay    = { command = ["relay"] }
      consumer = { command = ["consumer"] }
    }
    subscription = {
      sources     = ["/contexts/facility"]
      event_types = ["facility.RoomRetired.v1"]
    }
    jobs = {
      remind-organizers = {
        schedule = "rate(5 minutes)"
        way      = "queue"
      }
    }
  }

  assert {
    condition = (
      length(module.jobs) == 1
      && keys(module.jobs[0].schedules) == ["remind-organizers"]
      && module.jobs[0].schedules["remind-organizers"].group_name == "test-reservation"
      && module.jobs[0].schedules["remind-organizers"].expression == "rate(5 minutes)"
      && module.jobs[0].schedules["remind-organizers"].target_arn == module.subscription[0].queue_arn
    )
    error_message = "The job has a schedule in the group of the context, at its expression, that sends to the queue of the subscription."
  }

  assert {
    condition = (
      module.jobs[0].schedules["remind-organizers"].retry_maximum_event_age_seconds == 3600
      && module.jobs[0].schedules["remind-organizers"].retry_maximum_attempts == 185
      && module.jobs[0].schedules["remind-organizers"].dead_letter_arn == module.jobs[0].undelivered_queue_arn
      && module.jobs[0].undelivered_queue_name == "reservation-jobs-undelivered"
    )
    error_message = "The schedule sets its retry policy, and keeps what it cannot hand over in reservation-jobs-undelivered."
  }

  assert {
    condition = jsonencode(module.jobs[0].role_statements) == jsonencode([
      {
        sid        = "SendTheInvocations"
        actions    = ["sqs:SendMessage"]
        resources  = [module.subscription[0].queue_arn]
        conditions = []
      },
      {
        sid        = "KeepWhatCannotBeSent"
        actions    = ["sqs:SendMessage"]
        resources  = ["arn:aws:sqs:ap-northeast-1:123456789012:reservation-jobs-undelivered"]
        conditions = []
      },
    ])
    error_message = "The role of Scheduler may send to the queue of the context, and to the dead-letter queue of the schedules, and nothing else."
  }

  assert {
    condition = (
      output.jobs.undelivered_queue_name == "reservation-jobs-undelivered"
      && output.jobs.queue_name == "reservation-events"
      && output.jobs.schedule_group_name == "test-reservation"
      && length(output.jobs.task_families) == 0
    )
    error_message = "The alarms watch the dead-letter queue of the schedules, and know the queue to which the jobs send; no job runs as a task."
  }

  assert {
    condition     = keys(aws_ecs_task_definition.this) == keys(aws_ecs_service.this) && module.jobs[0].schedules["remind-organizers"].task == null
    error_message = "A job of the way queue has no task definition, and its schedule starts no task."
  }

  assert {
    condition     = [for statement in local.task_statements : statement.sid] == ["SendSpans", "WriteSpans", "SendMetrics", "PublishEvents", "ConsumeEvents"]
    error_message = "A job adds nothing to the role of the tasks: the consumer receives its invocations as it receives the events."
  }
}

run "a_job_of_a_context_without_a_consumer_is_rejected" {
  command = plan

  variables {
    jobs = {
      remind-organizers = {
        schedule = "rate(5 minutes)"
        way      = "queue"
      }
    }
  }

  expect_failures = [var.jobs]
}

# Reservation with a job of the second way of TPL-0036 beside one of the
# first: the job of the way task has a task definition of its own, which runs
# the mode job of the command, and its schedule starts a task of it on the
# cluster, in the subnets and the groups of the services of the context, with
# the retry policy and the dead-letter queue of the other schedule. The role
# of Scheduler may start that task definition alone, and pass the two roles
# of the context alone. No service runs it, and the working hours leave it
# alone.
run "a_job_of_the_way_task_runs_as_a_task_of_its_own" {
  command = plan

  # The values that AWS computes, which the mock would leave unknown.
  override_resource {
    target          = aws_iam_role.execution
    override_during = plan
    values          = { arn = "arn:aws:iam::123456789012:role/test-reservation-execution" }
  }

  override_resource {
    target          = aws_iam_role.task
    override_during = plan
    values          = { arn = "arn:aws:iam::123456789012:role/test-reservation-task" }
  }

  override_resource {
    target          = aws_ecs_task_definition.this["reservation-job-close-the-day"]
    override_during = plan
    values          = { arn = "arn:aws:ecs:ap-northeast-1:123456789012:task-definition/test-reservation-job-close-the-day:4" }
  }

  variables {
    workers = {
      relay    = { command = ["relay"] }
      consumer = { command = ["consumer"] }
    }
    subscription = {
      sources     = ["/contexts/facility"]
      event_types = ["facility.RoomRetired.v1"]
    }
    jobs = {
      remind-organizers = {
        schedule = "rate(5 minutes)"
        way      = "queue"
      }
      close-the-day = {
        schedule  = "cron(0 3 * * ? *)"
        time_zone = "Asia/Tokyo"
        way       = "task"
        memory    = 1024
      }
    }
    job_secrets = {
      API_TOKEN_SIGNING_KEY = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/reservation/1/private-AbCdEf"
    }
    working_hours = {
      days      = ["MON", "TUE", "WED", "THU", "FRI"]
      start     = "09:00"
      end       = "19:00"
      time_zone = "Asia/Tokyo"
    }
  }

  assert {
    condition = (
      aws_ecs_task_definition.this["reservation-job-close-the-day"].family == "test-reservation-job-close-the-day"
      && aws_ecs_task_definition.this["reservation-job-close-the-day"].cpu == "256"
      && aws_ecs_task_definition.this["reservation-job-close-the-day"].memory == "1024"
      && aws_ecs_task_definition.this["reservation-job-close-the-day"].requires_compatibilities == toset(["FARGATE"])
      && aws_ecs_task_definition.this["reservation-job-close-the-day"].execution_role_arn == "arn:aws:iam::123456789012:role/test-reservation-execution"
      && aws_ecs_task_definition.this["reservation-job-close-the-day"].task_role_arn == "arn:aws:iam::123456789012:role/test-reservation-task"
      && !contains(keys(aws_ecs_task_definition.this), "reservation-job-remind-organizers")
    )
    error_message = "The job close-the-day has the task definition test-reservation-job-close-the-day, with the default CPU and its memory, the roles of the context, on Fargate; the job of the way queue has none."
  }

  assert {
    condition = (
      local.containers["reservation-job-close-the-day"].command == ["job", "close-the-day"]
      && local.containers["reservation-job-close-the-day"].image == "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/reservation:1.0.0"
      && local.containers["reservation-job-close-the-day"].essential
      && !contains(keys(local.containers["reservation-job-close-the-day"]), "healthCheck")
      && !contains(keys(local.containers["reservation-job-close-the-day"]), "portMappings")
      && local.containers["reservation-job-close-the-day"].dependsOn == [{ containerName = "collector", condition = "START" }]
      && local.containers["reservation-job-close-the-day"].logConfiguration.options.awslogs-stream-prefix == "job-close-the-day"
      && local.containers["reservation-job-close-the-day"].readonlyRootFilesystem
    )
    error_message = "The task of close-the-day runs the image of the context with the mode job and the name of the job, without a health check or a port, after its collector, read-only, and writes its lines under job-close-the-day/."
  }

  assert {
    condition = (
      { for secret in local.containers["reservation-job-close-the-day"].secrets : secret.name => secret.valueFrom } == {
        DATABASE_URL          = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/reservation-AbCdEf:url::"
        API_TOKEN_SIGNING_KEY = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/reservation/1/private-AbCdEf"
      }
      && !contains([for secret in local.containers["reservation-consumer"].secrets : secret.name], "API_TOKEN_SIGNING_KEY")
      && contains(local.execution_statements[3].resources, "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/keys/api-token/reservation/1/private-AbCdEf")
    )
    error_message = "The job gets the database and the secrets of the jobs, which the execution role may read; the consumer does not get them."
  }

  assert {
    condition = (
      local.collectors["reservation-job-close-the-day"].name == "collector"
      && aws_cloudwatch_log_stream.spans["reservation-job-close-the-day"].name == "spans/job-close-the-day"
      && local.collectors["reservation-job-close-the-day"].logConfiguration.options.awslogs-stream-prefix == "job-close-the-day-collector"
    )
    error_message = "The task of the job runs a collector, which writes its spans to spans/job-close-the-day."
  }

  assert {
    condition = (
      !contains(keys(aws_ecs_service.this), "reservation-job-close-the-day")
      && !contains(keys(aws_appautoscaling_target.this), "reservation-job-close-the-day")
    )
    error_message = "No service runs the job, so the working hours do not stop it: its schedule starts it at its time (TPL-0034)."
  }

  assert {
    condition = (
      keys(module.jobs[0].schedules) == ["close-the-day", "remind-organizers"]
      && module.jobs[0].schedules["close-the-day"].way == "task"
      && module.jobs[0].schedules["close-the-day"].target_arn == "arn:aws:ecs:ap-northeast-1:123456789012:cluster/test"
      && module.jobs[0].schedules["close-the-day"].expression == "cron(0 3 * * ? *)"
      && module.jobs[0].schedules["close-the-day"].time_zone == "Asia/Tokyo"
      && jsonencode(module.jobs[0].schedules["close-the-day"].task) == jsonencode({
        task_definition_arn = "arn:aws:ecs:ap-northeast-1:123456789012:task-definition/test-reservation-job-close-the-day:4"
        launch_type         = "FARGATE"
        task_count          = 1
        subnet_ids          = ["subnet-0a", "subnet-0c"]
        security_group_ids  = ["sg-0context", "sg-0services"]
        assign_public_ip    = false
      })
    )
    error_message = "The schedule of close-the-day starts one task of its task definition on the cluster, on Fargate, in the private subnets and the groups of the services of the context, without a public address."
  }

  assert {
    condition = (
      module.jobs[0].schedules["close-the-day"].retry_maximum_event_age_seconds == 3600
      && module.jobs[0].schedules["close-the-day"].retry_maximum_attempts == 185
      && module.jobs[0].schedules["close-the-day"].dead_letter_arn == module.jobs[0].undelivered_queue_arn
      && module.jobs[0].schedules["remind-organizers"].target_arn == module.subscription[0].queue_arn
    )
    error_message = "The schedule of the job of the way task has the retry policy and the dead-letter queue of the other schedule, which still sends to the queue."
  }

  # The role of Scheduler may start the task definition of the job alone, and
  # pass the roles of the context alone: a statement on every task
  # definition, or on every role, fails here.
  assert {
    condition = (
      [for statement in module.jobs[0].role_statements : statement.sid] == ["SendTheInvocations", "StartTheTasksOfTheJobs", "TagTheTasksAsTheyStart", "PassTheRolesOfTheTasks", "KeepWhatCannotBeSent"]
      && jsonencode(module.jobs[0].role_statements[1].actions) == jsonencode(["ecs:RunTask"])
      && jsonencode(module.jobs[0].role_statements[1].resources) == jsonencode(["arn:aws:ecs:ap-northeast-1:123456789012:task-definition/test-reservation-job-close-the-day:*"])
      && jsonencode(module.jobs[0].role_statements[1].conditions[0].values) == jsonencode(["arn:aws:ecs:ap-northeast-1:123456789012:cluster/test"])
      && jsonencode(module.jobs[0].role_statements[3].resources) == jsonencode(["arn:aws:iam::123456789012:role/test-reservation-execution", "arn:aws:iam::123456789012:role/test-reservation-task"])
      && jsonencode(module.jobs[0].role_statements[3].conditions[0].values) == jsonencode(["ecs-tasks.amazonaws.com"])
    )
    error_message = "The role of Scheduler may start the task definition of close-the-day alone, on the cluster of the environment, and pass the execution role and the role of the tasks of the context to ECS alone."
  }

  assert {
    condition = (
      output.jobs.undelivered_queue_name == "reservation-jobs-undelivered"
      && output.jobs.queue_name == "reservation-events"
      && output.jobs.schedule_group_name == "test-reservation"
      && jsonencode(output.jobs.task_families) == jsonencode(["test-reservation-job-close-the-day"])
    )
    error_message = "The alarms know the family of the task definition of the job, whose failed tasks the rule of the failed jobs sends to the topic."
  }

  assert {
    condition     = keys(aws_ecs_service.this) == ["reservation", "reservation-consumer", "reservation-relay"]
    error_message = "A job of the way task adds no service."
  }
}

# A context with a job of the way task alone, beside its API: no subscription
# and no consumer are needed, and the role of Scheduler sends to no queue.
run "a_job_of_the_way_task_needs_no_consumer" {
  command = plan

  variables {
    jobs = {
      close-the-day = {
        schedule = "cron(0 3 * * ? *)"
        way      = "task"
      }
    }
  }

  assert {
    condition = (
      length(module.subscription) == 0
      && [for statement in module.jobs[0].role_statements : statement.sid] == ["StartTheTasksOfTheJobs", "TagTheTasksAsTheyStart", "PassTheRolesOfTheTasks", "KeepWhatCannotBeSent"]
      && output.jobs.queue_name == null
      && aws_ecs_task_definition.this["reservation-job-close-the-day"].memory == "512"
    )
    error_message = "A job of the way task needs no queue: the context has no subscription, and the role of Scheduler sends to no queue of it."
  }
}

# A context of jobs of the way task alone: no API and no worker.
run "a_context_of_jobs_alone" {
  command = plan

  variables {
    api              = null
    workers          = {}
    publishes_events = false
    jobs = {
      close-the-day = {
        schedule = "cron(0 3 * * ? *)"
        way      = "task"
      }
    }
  }

  assert {
    condition     = length(aws_ecs_service.this) == 0 && keys(aws_ecs_task_definition.this) == ["reservation-job-close-the-day"] && length(module.jobs) == 1
    error_message = "A context of jobs alone has no service, and the task definition and the schedule of its job."
  }
}

run "a_job_of_another_way_is_rejected" {
  command = plan

  variables {
    jobs = {
      close-the-day = {
        schedule = "cron(0 3 * * ? *)"
        way      = "lambda"
      }
    }
  }

  expect_failures = [var.jobs]
}

run "a_size_for_a_job_of_the_way_queue_is_rejected" {
  command = plan

  variables {
    workers = {
      consumer = { command = ["consumer"] }
    }
    subscription = {
      sources     = ["/contexts/facility"]
      event_types = ["facility.RoomRetired.v1"]
    }
    jobs = {
      remind-organizers = {
        schedule = "rate(5 minutes)"
        way      = "queue"
        memory   = 1024
      }
    }
  }

  expect_failures = [var.jobs]
}

run "a_job_of_a_size_that_fargate_does_not_run_is_rejected" {
  command = plan

  variables {
    jobs = {
      close-the-day = {
        schedule = "cron(0 3 * * ? *)"
        way      = "task"
        cpu      = 256
        memory   = 4096
      }
    }
  }

  expect_failures = [var.jobs]
}

run "a_worker_named_after_a_job_of_the_way_task_is_rejected" {
  command = plan

  variables {
    workers = {
      relay             = { command = ["relay"] }
      job-close-the-day = { command = ["relay"] }
    }
    jobs = {
      close-the-day = {
        schedule = "cron(0 3 * * ? *)"
        way      = "task"
      }
    }
  }

  expect_failures = [var.jobs]
}

run "a_plain_secret_of_the_jobs_is_rejected" {
  command = plan

  variables {
    job_secrets = {
      API_TOKEN_SIGNING_KEY = "-----BEGIN PRIVATE KEY-----"
    }
  }

  expect_failures = [var.job_secrets]
}

# Facility: an API alone, which neither publishes nor consumes.
run "an_api_alone_calls_no_aws_service_but_through_its_collector" {
  command = plan

  variables {
    name                  = "facility"
    workers               = {}
    publishes_events      = false
    environment_variables = {}
    calls                 = {}
  }

  assert {
    condition     = keys(aws_ecs_service.this) == ["facility"]
    error_message = "A context with an API alone runs one service."
  }

  assert {
    condition     = local.task_statements == local.collector_statements
    error_message = "The role of a context whose process calls no AWS service has the permissions of its collector alone."
  }

  assert {
    condition     = length(module.subscription) == 0
    error_message = "A context without a subscription has no queue."
  }
}

run "a_call_of_the_own_api_is_rejected" {
  command = plan

  variables {
    calls = {
      reservation = "sg-0context"
    }
  }

  expect_failures = [var.calls]
}

run "a_plain_database_url_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      DATABASE_URL = "postgres://reservation_runtime:secret@db:5432/app"
    }
  }

  expect_failures = [var.environment_variables]
}

run "a_plain_database_read_url_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      DATABASE_READ_URL = "postgres://reservation_runtime:secret@db-ro:5432/app"
    }
  }

  expect_failures = [var.environment_variables]
}

run "a_secret_outside_secrets_manager_is_rejected" {
  command = plan

  variables {
    api = {
      secrets = {
        API_TOKEN_SIGNING_KEY = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/test/reservation/private"
      }
    }
  }

  expect_failures = [var.api]
}

run "a_secret_with_the_name_of_a_variable_of_the_module_is_rejected" {
  command = plan

  variables {
    api = {
      secrets = {
        DATABASE_URL = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/other-AbCdEf:url::"
      }
    }
  }

  expect_failures = [var.api]
}

run "a_secret_of_a_worker_that_is_also_a_plain_variable_is_rejected" {
  command = plan

  variables {
    workers = {
      relay = {
        command = ["relay"]
        secrets = {
          FACILITY_API_URL = "arn:aws:secretsmanager:ap-northeast-1:123456789012:secret:test/facility-AbCdEf"
        }
      }
    }
  }

  expect_failures = [var.workers]
}

run "a_context_that_runs_nothing_is_rejected" {
  command = plan

  variables {
    api     = null
    workers = {}
  }

  expect_failures = [var.jobs]
}

run "a_size_that_fargate_does_not_run_is_rejected" {
  command = plan

  variables {
    api = { cpu = 256, memory = 4096 }
  }

  expect_failures = [var.api]
}

run "an_image_without_a_tag_is_rejected" {
  command = plan

  variables {
    image = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/reservation"
  }

  expect_failures = [var.image]
}

run "a_share_of_traces_above_one_is_rejected" {
  command = plan

  variables {
    trace_sampling_ratio = 10
  }

  expect_failures = [var.trace_sampling_ratio]
}

run "a_variable_of_opentelemetry_in_the_environment_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      OTEL_EXPORTER_OTLP_ENDPOINT = "https://elsewhere.example.com"
    }
  }

  expect_failures = [var.environment_variables]
}

run "a_collector_as_large_as_its_task_is_rejected" {
  command = plan

  variables {
    collector = {
      image          = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
      repository_arn = "arn:aws:ecr:ap-northeast-1:123456789012:repository/collector"
      memory         = 512
    }
  }

  expect_failures = [var.collector]
}

run "a_collector_that_reserves_its_limit_is_rejected" {
  command = plan

  variables {
    collector = {
      image              = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
      repository_arn     = "arn:aws:ecr:ap-northeast-1:123456789012:repository/collector"
      memory_reservation = 128
      memory             = 128
    }
  }

  expect_failures = [var.collector]
}

# The working hours of an environment (TPL-0034): every service of the
# context, the API and each worker, gets a scalable target and two
# scheduled actions, at the times and in the time zone of the hours.
run "working_hours_stop_and_start_every_service" {
  command = plan

  variables {
    workers = {
      relay  = { command = ["relay"] }
      mailer = { command = ["mailer"], desired_count = 2 }
    }
    working_hours = {
      days      = ["MON", "TUE", "WED", "THU", "FRI"]
      start     = "08:00"
      end       = "20:30"
      time_zone = "Asia/Tokyo"
    }
  }

  assert {
    condition = (
      keys(aws_ecs_service.this) == ["reservation", "reservation-mailer", "reservation-relay"]
      && keys(aws_appautoscaling_target.this) == keys(aws_ecs_service.this)
      && keys(aws_appautoscaling_scheduled_action.stop) == keys(aws_ecs_service.this)
      && keys(aws_appautoscaling_scheduled_action.start) == keys(aws_ecs_service.this)
    )
    error_message = "Every service of the context has a scalable target, an action that stops it, and one that starts it."
  }

  assert {
    condition = alltrue([
      for service, target in aws_appautoscaling_target.this :
      target.service_namespace == "ecs" && target.scalable_dimension == "ecs:service:DesiredCount"
      && target.resource_id == "service/test/${service}"
      && target.min_capacity == aws_ecs_service.this[service].desired_count
      && target.max_capacity == aws_ecs_service.this[service].desired_count
    ])
    error_message = "The target of each service has its desired count as its minimum and its maximum, so that an apply sets the count back outside the hours."
  }

  assert {
    condition = alltrue([
      for service, action in aws_appautoscaling_scheduled_action.stop :
      action.name == "${service}-stop" && action.resource_id == "service/test/${service}"
      && action.schedule == "cron(30 20 * * ? *)" && action.timezone == "Asia/Tokyo"
      && action.scalable_target_action[0].min_capacity == "0" && action.scalable_target_action[0].max_capacity == "0"
    ])
    error_message = "At the end of the hours, 20:30 in Tokyo, every day, each service goes to no task."
  }

  assert {
    condition = alltrue([
      for service, action in aws_appautoscaling_scheduled_action.start :
      action.name == "${service}-start" && action.resource_id == "service/test/${service}"
      && action.schedule == "cron(0 8 ? * MON,TUE,WED,THU,FRI *)" && action.timezone == "Asia/Tokyo"
      && action.scalable_target_action[0].min_capacity == tostring(aws_ecs_service.this[service].desired_count)
      && action.scalable_target_action[0].max_capacity == tostring(aws_ecs_service.this[service].desired_count)
    ])
    error_message = "At the start of the hours, 08:00 in Tokyo, on the days of the hours, each service goes back to its desired count."
  }

  assert {
    condition     = aws_appautoscaling_scheduled_action.start["reservation-mailer"].scalable_target_action[0].min_capacity == "2"
    error_message = "A worker that runs two tasks starts two again."
  }
}

# Without working hours, as in prd, the services have no target and no
# action, and run all the time.
run "without_working_hours_nothing_stops" {
  command = plan

  assert {
    condition = (
      length(aws_appautoscaling_target.this) == 0
      && length(aws_appautoscaling_scheduled_action.stop) == 0
      && length(aws_appautoscaling_scheduled_action.start) == 0
    )
    error_message = "An environment without working hours has no scalable target and no scheduled action."
  }
}

run "a_day_that_does_not_exist_is_rejected" {
  command = plan

  variables {
    working_hours = {
      days      = ["MON", "FRIDAY"]
      start     = "08:00"
      end       = "20:00"
      time_zone = "Asia/Tokyo"
    }
  }

  expect_failures = [var.working_hours]
}

run "a_day_named_twice_is_rejected" {
  command = plan

  variables {
    working_hours = {
      days      = ["MON", "MON"]
      start     = "08:00"
      end       = "20:00"
      time_zone = "Asia/Tokyo"
    }
  }

  expect_failures = [var.working_hours]
}

run "working_hours_on_no_day_are_rejected" {
  command = plan

  variables {
    working_hours = {
      days      = []
      start     = "08:00"
      end       = "20:00"
      time_zone = "Asia/Tokyo"
    }
  }

  expect_failures = [var.working_hours]
}

run "a_time_outside_the_day_is_rejected" {
  command = plan

  variables {
    working_hours = {
      days      = ["MON"]
      start     = "08:00"
      end       = "24:00"
      time_zone = "Asia/Tokyo"
    }
  }

  expect_failures = [var.working_hours]
}

run "working_hours_that_end_before_they_start_are_rejected" {
  command = plan

  variables {
    working_hours = {
      days      = ["MON"]
      start     = "20:00"
      end       = "08:00"
      time_zone = "Asia/Tokyo"
    }
  }

  expect_failures = [var.working_hours]
}

run "a_time_zone_that_is_not_a_name_is_rejected" {
  command = plan

  variables {
    working_hours = {
      days      = ["MON"]
      start     = "08:00"
      end       = "20:00"
      time_zone = "JST"
    }
  }

  expect_failures = [var.working_hours]
}
