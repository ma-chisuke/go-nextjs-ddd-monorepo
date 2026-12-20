# What the module plans, without an AWS account: the provider is a mock, so
# `terraform test` needs no credentials and creates nothing.

mock_provider "aws" {
  mock_data "aws_region" {
    defaults = {
      region = "ap-northeast-1"
    }
  }

  mock_data "aws_iam_policy_document" {
    defaults = {
      json = "{}"
    }
  }
}

# The group of the tasks and the log group, which AWS would name during the
# apply.
override_resource {
  target          = aws_security_group.tasks
  override_during = plan
  values = {
    id = "sg-0web"
  }
}

override_resource {
  target          = aws_cloudwatch_log_group.this
  override_during = plan
  values = {
    arn = "arn:aws:logs:ap-northeast-1:111111111111:log-group:/test/web"
  }
}

variables {
  environment                = "test"
  image                      = "111111111111.dkr.ecr.ap-northeast-1.amazonaws.com/web:0123456789abcdef"
  repository_arn             = "arn:aws:ecr:ap-northeast-1:111111111111:repository/web"
  cluster_arn                = "arn:aws:ecs:ap-northeast-1:111111111111:cluster/test"
  namespace_arn              = "arn:aws:servicediscovery:ap-northeast-1:111111111111:namespace/ns-0000000000000000"
  vpc_id                     = "vpc-00000000000000000"
  public_subnet_ids          = ["subnet-00000000000000001", "subnet-00000000000000002"]
  subnet_ids                 = ["subnet-00000000000000003", "subnet-00000000000000004"]
  services_security_group_id = "sg-00000000000000001"
  domain_name                = "test.example.com"
  hosted_zone_id             = "Z00000000000000000000"

  # The addresses of the APIs, and the origin of the site, as the module
  # identity hands it on with the variables of the provider.
  environment_variables = {
    RESERVATION_API_URL = "http://reservation:8080"
    FACILITY_API_URL    = "http://facility:8080"
    WEB_ORIGIN          = "https://test.example.com"
  }

  # The documents of both APIs name web in x-callers (TPL-0033).
  calls = {
    facility    = "sg-0facility"
    reservation = "sg-0reservation"
  }

  # The secrets of the sessions while one is replaced, and the private key of
  # web, as the module keys hands them on.
  secrets = {
    SESSION_KEY_1         = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/session/2-AbCdEf"
    SESSION_KEY_2         = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/session/1-GhIjKl"
    API_TOKEN_SIGNING_KEY = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/api-token/web/1/private-MnOpQr"
  }

  collector = {
    image          = "111111111111.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
    repository_arn = "arn:aws:ecr:ap-northeast-1:111111111111:repository/collector"
  }
  trace_sampling_ratio = 0.25
}

run "the_load_balancer_serves_https_and_redirects_http" {
  command = plan

  assert {
    condition     = aws_lb.this.internal == false && aws_lb.this.drop_invalid_header_fields == true
    error_message = "The load balancer is the public entry, and drops invalid header fields."
  }

  assert {
    condition     = aws_lb_listener.https.protocol == "HTTPS" && aws_lb_listener.https.ssl_policy == "ELBSecurityPolicy-TLS13-1-2-2021-06"
    error_message = "The site is served over HTTPS, with TLS 1.2 or later."
  }

  assert {
    condition     = aws_lb_listener.http.default_action[0].type == "redirect" && aws_lb_listener.http.default_action[0].redirect[0].protocol == "HTTPS"
    error_message = "Port 80 only redirects to HTTPS."
  }

  assert {
    condition     = aws_lb_target_group.this.health_check[0].path == "/healthz"
    error_message = "The load balancer checks the health endpoint, which calls no API."
  }
}

run "the_tasks_are_private" {
  command = plan

  assert {
    condition     = aws_ecs_service.this.network_configuration[0].assign_public_ip == false
    error_message = "A task has no public address."
  }

  assert {
    condition     = aws_ecs_service.this.network_configuration[0].subnets == toset(["subnet-00000000000000003", "subnet-00000000000000004"])
    error_message = "The tasks run in the private subnets."
  }

  assert {
    condition     = aws_vpc_security_group_ingress_rule.from_load_balancer.cidr_ipv4 == null && aws_vpc_security_group_ingress_rule.from_load_balancer.from_port == 3000
    error_message = "The tasks accept requests from the load balancer alone."
  }

  assert {
    condition     = aws_vpc_security_group_egress_rule.to_tasks.cidr_ipv4 == null
    error_message = "The load balancer sends to the tasks alone."
  }
}

# The server reaches the APIs whose documents name web, and each of them
# accepts it, on 8080, by group (TPL-0033).
run "the_server_reaches_the_apis_that_it_may_call_alone" {
  command = plan

  assert {
    condition = (
      toset(keys(aws_vpc_security_group_egress_rule.calls)) == toset(["facility", "reservation"])
      && alltrue([
        for name, rule in aws_vpc_security_group_egress_rule.calls :
        rule.security_group_id == "sg-0web" && rule.referenced_security_group_id == "sg-0${name}"
        && rule.from_port == 8080 && rule.to_port == 8080 && rule.ip_protocol == "tcp"
      ])
    )
    error_message = "The group of the tasks may send to the group of each API in calls, on 8080, and to no other API."
  }

  assert {
    condition = (
      toset(keys(aws_vpc_security_group_ingress_rule.calls)) == toset(["facility", "reservation"])
      && alltrue([
        for name, rule in aws_vpc_security_group_ingress_rule.calls :
        rule.security_group_id == "sg-0${name}" && rule.referenced_security_group_id == "sg-0web"
        && rule.from_port == 8080 && rule.to_port == 8080 && rule.ip_protocol == "tcp"
        && rule.cidr_ipv4 == null && rule.cidr_ipv6 == null && rule.prefix_list_id == null
      ])
    )
    error_message = "The group of each API in calls accepts the group of the tasks on 8080, by group, and the module lets the server into no other API."
  }

  assert {
    condition = alltrue([
      for rule in aws_vpc_security_group_egress_rule.calls :
      rule.cidr_ipv4 == null && rule.cidr_ipv6 == null && rule.prefix_list_id == null
    ])
    error_message = "A rule of the server to an API names a security group, never an address range."
  }
}

# The server signs a person in at the provider of OpenID Connect, which the
# internet alone reaches (TPL-0030): HTTPS to any address, and no other port.
# Every other rule of the group names a security group.
run "the_server_sends_https_to_the_internet_and_nothing_else" {
  command = plan

  assert {
    condition = (
      aws_vpc_security_group_egress_rule.provider.security_group_id == "sg-0web"
      && aws_vpc_security_group_egress_rule.provider.ip_protocol == "tcp"
      && aws_vpc_security_group_egress_rule.provider.from_port == 443
      && aws_vpc_security_group_egress_rule.provider.to_port == 443
      && aws_vpc_security_group_egress_rule.provider.cidr_ipv4 == "0.0.0.0/0"
      && aws_vpc_security_group_egress_rule.provider.cidr_ipv6 == null
      && aws_vpc_security_group_egress_rule.provider.prefix_list_id == null
      && aws_vpc_security_group_egress_rule.provider.referenced_security_group_id == null
    )
    error_message = "The group of the tasks may send TCP on port 443 to any IPv4 address, and no other port."
  }

  assert {
    condition = alltrue([
      for rule in concat(
        [aws_vpc_security_group_ingress_rule.from_load_balancer],
        values(aws_vpc_security_group_egress_rule.calls),
        values(aws_vpc_security_group_ingress_rule.calls),
      ) :
      rule.cidr_ipv4 == null && rule.cidr_ipv6 == null && rule.prefix_list_id == null
    ])
    error_message = "Every other rule of the tasks names a security group, never an address range."
  }
}

run "a_server_that_calls_no_api_gets_no_rule" {
  command = plan

  variables {
    calls = {}
  }

  assert {
    condition     = length(aws_vpc_security_group_egress_rule.calls) == 0 && length(aws_vpc_security_group_ingress_rule.calls) == 0
    error_message = "Without an API to call, the server gets no rule on 8080."
  }
}

run "the_server_gets_its_settings_and_can_be_rolled_back" {
  command = plan

  assert {
    condition = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].environment == [
      { name = "FACILITY_API_URL", value = "http://facility:8080" },
      { name = "OTEL_EXPORTER_OTLP_ENDPOINT", value = "http://127.0.0.1:4318" },
      { name = "OTEL_TRACES_SAMPLER", value = "parentbased_traceidratio" },
      { name = "OTEL_TRACES_SAMPLER_ARG", value = "0.25" },
      { name = "RESERVATION_API_URL", value = "http://reservation:8080" },
      { name = "WEB_ORIGIN", value = "https://test.example.com" },
    ]
    error_message = "The server gets the environment variables, and the address of the collector and the share of the traces, in the order of their names."
  }

  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].readonlyRootFilesystem == true
    error_message = "The root file system of the container is read-only."
  }

  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].stopTimeout == 60
    error_message = "ECS lets the server finish its requests for 60 seconds after SIGTERM before it kills it."
  }

  assert {
    condition     = aws_ecs_service.this.deployment_circuit_breaker[0].rollback == true
    error_message = "A deployment that fails is rolled back."
  }

  assert {
    condition     = aws_ecs_service.this.service_connect_configuration[0].enabled == true && length(aws_ecs_service.this.service_connect_configuration[0].service) == 0
    error_message = "The service is a client of Service Connect and offers no name."
  }
}

# The task runs the collector of OpenTelemetry beside the server (TPL-0035).
run "the_task_runs_a_collector" {
  command = plan

  assert {
    condition     = [for container in jsondecode(aws_ecs_task_definition.this.container_definitions) : container.name] == ["web", "collector"]
    error_message = "The task runs two containers: the server and the collector."
  }

  assert {
    condition = (
      jsondecode(aws_ecs_task_definition.this.container_definitions)[1].image == "111111111111.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[0].essential == true
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[1].essential == true
    )
    error_message = "The collector runs the image of the collector, and both containers are essential: a task whose collector stopped is replaced."
  }

  assert {
    condition = (
      jsondecode(aws_ecs_task_definition.this.container_definitions)[0].dependsOn == [{ containerName = "collector", condition = "START" }]
      && !contains(keys(jsondecode(aws_ecs_task_definition.this.container_definitions)[1]), "dependsOn")
    )
    error_message = "The server starts once the collector has started, and so stops before it."
  }

  assert {
    condition = (
      jsondecode(aws_ecs_task_definition.this.container_definitions)[1].memoryReservation == 64
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[1].memory == 128
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[1].user == "10001:10001"
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[1].readonlyRootFilesystem == true
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[1].linuxParameters.capabilities == { drop = ["ALL"] }
      && aws_ecs_task_definition.this.cpu == "256" && aws_ecs_task_definition.this.memory == "512"
    )
    error_message = "The collector reserves 64 MiB and may use 128, runs as the user of its image with a read-only root file system and no Linux capability, and the task keeps its size."
  }

  assert {
    condition = {
      for variable in jsondecode(aws_ecs_task_definition.this.container_definitions)[1].environment : variable.name => variable.value
      } == {
      AWS_REGION       = "ap-northeast-1"
      GOMEMLIMIT       = "102MiB"
      SPANS_LOG_GROUP  = "/test/web"
      SPANS_LOG_STREAM = "spans/web"
    }
    error_message = "The collector gets the Region, a limit for Go at 80 % of its memory, and the log group and the stream of the spans of the server."
  }

  assert {
    condition = (
      aws_cloudwatch_log_stream.spans.name == "spans/web"
      && jsondecode(aws_ecs_task_definition.this.container_definitions)[1].logConfiguration.options["awslogs-stream-prefix"] == "web-collector"
    )
    error_message = "The module creates the stream of the spans, and the collector logs under a prefix of its own."
  }
}

# The role of the task may send spans and metrics through the collector, and
# nothing more.
run "the_role_may_send_spans_and_metrics_and_nothing_more" {
  command = plan

  assert {
    condition = {
      for statement in local.task_statements : statement.sid => [statement.actions, statement.resources, statement.conditions]
      } == {
      SendSpans   = [["xray:PutTraceSegments"], ["*"], []]
      WriteSpans  = [["logs:PutLogEvents"], ["arn:aws:logs:ap-northeast-1:111111111111:log-group:/test/web:log-stream:spans/web"], []]
      SendMetrics = [["cloudwatch:PutMetricData"], ["*"], [{ test = "Null", variable = "cloudwatch:namespace", values = ["true"] }]]
    }
    error_message = "The collector may put spans into X-Ray and write them to the stream of the spans of the server, and put metrics without a namespace, the OTLP kind, into CloudWatch; the server itself calls no AWS service."
  }

  assert {
    condition = (
      length(data.aws_iam_policy_document.task.statement) == length(local.task_statements)
      && aws_iam_role_policy.task.name == "send-the-telemetry"
    )
    error_message = "The role of the task holds those statements."
  }
}

run "a_variable_of_opentelemetry_in_the_environment_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      WEB_ORIGIN          = "https://test.example.com"
      OTEL_TRACES_SAMPLER = "always_on"
    }
  }

  expect_failures = [var.environment_variables]
}

run "a_share_of_traces_below_zero_is_rejected" {
  command = plan

  variables {
    trace_sampling_ratio = -0.5
  }

  expect_failures = [var.trace_sampling_ratio]
}

run "a_collector_as_large_as_its_task_is_rejected" {
  command = plan

  variables {
    collector = {
      image          = "111111111111.dkr.ecr.ap-northeast-1.amazonaws.com/collector:0123456789abcdef"
      repository_arn = "arn:aws:ecr:ap-northeast-1:111111111111:repository/collector"
      memory         = 512
    }
  }

  expect_failures = [var.collector]
}

# ECS reads each secret into the environment of a task when it starts, and
# the execution role may read those secrets and no other: no private key of
# another signer, and no public key that the server does not need.
run "the_server_gets_its_secrets_from_secrets_manager_alone" {
  command = plan

  assert {
    condition = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].secrets == [
      { name = "API_TOKEN_SIGNING_KEY", valueFrom = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/api-token/web/1/private-MnOpQr" },
      { name = "SESSION_KEY_1", valueFrom = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/session/2-AbCdEf" },
      { name = "SESSION_KEY_2", valueFrom = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/session/1-GhIjKl" },
    ]
    error_message = "The server gets each secret as a secret of ECS, from its ARN, in the order of the names."
  }

  assert {
    condition     = length(setintersection([for variable in jsondecode(aws_ecs_task_definition.this.container_definitions)[0].environment : variable.name], keys(var.secrets))) == 0
    error_message = "No secret is a plain environment variable."
  }

  assert {
    condition = {
      for statement in local.execution_statements : statement.sid => toset(statement.resources)
      } == {
      SignInToTheRegistry = toset(["*"])
      PullTheImages = toset([
        "arn:aws:ecr:ap-northeast-1:111111111111:repository/web",
        "arn:aws:ecr:ap-northeast-1:111111111111:repository/collector",
      ])
      WriteTheLogs = toset(["arn:aws:logs:ap-northeast-1:111111111111:log-group:/test/web:*"])
      ReadTheSecrets = toset([
        "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/api-token/web/1/private-MnOpQr",
        "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/session/1-GhIjKl",
        "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/keys/session/2-AbCdEf",
      ])
    }
    error_message = "The execution role may pull the images of the server and of the collector, write the logs, and read exactly the secrets of the task; only the token of the registry takes no resource."
  }

  assert {
    condition     = length(data.aws_iam_policy_document.execution.statement) == length(local.execution_statements)
    error_message = "The policy of the execution role holds the statements of local.execution_statements."
  }
}

# A secret that is one key of a JSON secret: the role reads the secret.
run "the_role_reads_the_secret_of_a_key_of_json" {
  command = plan

  variables {
    secrets = {
      SESSION_KEY_1 = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/web-AbCdEf:session::"
    }
  }

  assert {
    condition     = toset(one([for statement in local.execution_statements : statement.resources if statement.sid == "ReadTheSecrets"])) == toset(["arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:test/web-AbCdEf"])
    error_message = "The execution role reads the secret whose key the task names, by the ARN of the secret."
  }
}

run "a_server_without_secrets_reads_none" {
  command = plan

  variables {
    secrets = {}
  }

  assert {
    condition     = !contains([for statement in local.execution_statements : statement.sid], "ReadTheSecrets")
    error_message = "Without secrets, the execution role reads no secret."
  }
}

run "a_secret_outside_secrets_manager_is_rejected" {
  command = plan

  variables {
    secrets = {
      SESSION_KEY_1 = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/test/session"
    }
  }

  expect_failures = [var.secrets]
}

run "a_secret_that_is_also_a_plain_variable_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      SESSION_KEY_1 = "a secret in plain text"
      WEB_ORIGIN    = "https://test.example.com"
    }
  }

  expect_failures = [var.secrets]
}

# The client at the provider allows the addresses that are built from the
# origin of the module identity; the server builds them from WEB_ORIGIN.
run "an_origin_other_than_that_of_the_site_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      WEB_ORIGIN = "https://www.example.com"
    }
  }

  expect_failures = [var.environment_variables]
}

run "a_server_without_its_origin_is_rejected" {
  command = plan

  variables {
    environment_variables = {
      FACILITY_API_URL = "http://facility:8080"
    }
  }

  expect_failures = [var.environment_variables]
}

run "no_task_is_rejected" {
  command = plan

  variables {
    desired_count = 0
  }

  expect_failures = [var.desired_count]
}

run "an_unknown_architecture_is_rejected" {
  command = plan

  variables {
    cpu_architecture = "arm"
  }

  expect_failures = [var.cpu_architecture]
}

run "a_certificate_is_requested_by_default" {
  command = plan

  assert {
    condition     = length(aws_acm_certificate.this) == 1 && aws_acm_certificate.this[0].domain_name == "test.example.com" && length(aws_acm_certificate_validation.this) == 1
    error_message = "Without certificate_arn, the module requests a certificate for the domain name and waits until it is issued."
  }
}

run "a_given_certificate_is_used" {
  command = plan

  variables {
    certificate_arn = "arn:aws:acm:ap-northeast-1:111111111111:certificate/00000000-0000-0000-0000-000000000000"
  }

  assert {
    condition     = length(aws_acm_certificate.this) == 0 && length(aws_route53_record.validation) == 0
    error_message = "With certificate_arn, the module requests no certificate."
  }

  assert {
    condition     = aws_lb_listener.https.certificate_arn == "arn:aws:acm:ap-northeast-1:111111111111:certificate/00000000-0000-0000-0000-000000000000"
    error_message = "The listener serves the certificate that was given."
  }
}
