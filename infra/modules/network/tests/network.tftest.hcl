# What the module plans, without an AWS account: the provider is a mock, so
# `terraform test` needs no credentials and creates nothing.

mock_provider "aws" {
  override_during = plan

  # AWS gives an endpoint that names no policy the policy that lets
  # everything through. The mock gives it this one during the plan already,
  # which no assertion mistakes for a document of the module.
  mock_resource "aws_vpc_endpoint" {
    defaults = {
      policy = "{\"Id\":\"the default of AWS\"}"
    }
  }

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
}

# The mock renders no policy document, so each gets a JSON of its own, by
# which an assertion tells which document an endpoint holds. The statements
# of a document are its arguments, which the mock keeps.
override_data {
  target = data.aws_iam_policy_document.interface_endpoints
  values = {
    json = "{\"Id\":\"interface-endpoints\"}"
  }
}

override_data {
  target = data.aws_iam_policy_document.s3_endpoint
  values = {
    json = "{\"Id\":\"s3-endpoint\"}"
  }
}

variables {
  environment        = "test"
  availability_zones = ["ap-northeast-1a", "ap-northeast-1c"]
}

run "one_subnet_of_each_kind_in_each_zone" {
  command = plan

  assert {
    condition     = length(aws_subnet.public) == 2 && length(aws_subnet.private) == 2 && length(aws_subnet.database) == 2
    error_message = "Each zone needs one public, one private, and one database subnet."
  }

  assert {
    condition = length(distinct(concat(
      [for subnet in aws_subnet.public : subnet.cidr_block],
      [for subnet in aws_subnet.private : subnet.cidr_block],
      [for subnet in aws_subnet.database : subnet.cidr_block],
    ))) == 6
    error_message = "No two subnets may share an address range."
  }

  assert {
    condition     = alltrue([for subnet in aws_subnet.public : subnet.map_public_ip_on_launch == false])
    error_message = "A public subnet must not give a public address to what starts in it."
  }
}

run "no_route_to_the_internet_from_the_private_subnets_by_default" {
  command = plan

  assert {
    condition     = length(aws_nat_gateway.this) == 0 && length(aws_route.private_internet) == 0
    error_message = "By default, there is no NAT gateway, and no private subnet has a route to the internet."
  }
}

run "the_aws_services_are_reached_through_endpoints" {
  command = plan

  assert {
    condition     = aws_vpc_endpoint.s3.vpc_endpoint_type == "Gateway" && aws_vpc_endpoint.s3.service_name == "com.amazonaws.ap-northeast-1.s3"
    error_message = "Amazon S3 needs a gateway endpoint."
  }

  assert {
    condition = alltrue([
      for service in ["ecr.api", "ecr.dkr", "logs", "secretsmanager", "ecs-agent", "events", "sqs", "email", "xray", "monitoring"] :
      aws_vpc_endpoint.interface[service].service_name == "com.amazonaws.ap-northeast-1.${service}"
    ])
    error_message = "Each service that the tasks call needs an interface endpoint."
  }

  assert {
    condition     = alltrue([for endpoint in aws_vpc_endpoint.interface : endpoint.private_dns_enabled]) && length(local.endpoint_zones) == 2
    error_message = "An interface endpoint needs private DNS, and by default an interface in every zone."
  }

  assert {
    condition     = aws_vpc_security_group_ingress_rule.endpoints_https.cidr_ipv4 == "10.0.0.0/16" && aws_vpc_security_group_ingress_rule.endpoints_https.from_port == 443
    error_message = "The endpoints accept HTTPS from inside the VPC only."
  }
}

# TPL-0033: an endpoint lets through the principals and the resources of the
# account alone, and the gateway endpoint the layers of the images as well.
run "the_endpoints_let_through_this_account_alone" {
  command = plan

  assert {
    condition     = alltrue([for endpoint in aws_vpc_endpoint.interface : endpoint.policy == data.aws_iam_policy_document.interface_endpoints.json])
    error_message = "Each interface endpoint needs the policy of the interface endpoints; without one, AWS lets every principal and every resource through (TPL-0033)."
  }

  assert {
    condition     = aws_vpc_endpoint.s3.policy == data.aws_iam_policy_document.s3_endpoint.json
    error_message = "The gateway endpoint of Amazon S3 needs the policy of the gateway endpoint; without one, AWS lets every principal and every bucket through (TPL-0033)."
  }

  assert {
    condition     = data.aws_iam_policy_document.s3_endpoint.source_policy_documents == tolist([data.aws_iam_policy_document.interface_endpoints.json])
    error_message = "The policy of the gateway endpoint starts from the policy of the interface endpoints."
  }

  # A document merges the documents that it names by Sid: its own statement
  # replaces a statement of a source with the same Sid, and an override
  # replaces any. So the statements below are all that the policies hold.
  assert {
    condition = (
      try(length(data.aws_iam_policy_document.interface_endpoints.source_policy_documents), 0) == 0
      && try(length(data.aws_iam_policy_document.interface_endpoints.override_policy_documents), 0) == 0
      && try(length(data.aws_iam_policy_document.s3_endpoint.override_policy_documents), 0) == 0
      && alltrue([
        for statement in data.aws_iam_policy_document.s3_endpoint.statement :
        statement.sid == null || statement.sid == "" || !contains([for other in data.aws_iam_policy_document.interface_endpoints.statement : other.sid if other.sid != null], statement.sid)
      ])
    )
    error_message = "The policy of the gateway endpoint keeps every statement of the interface endpoints: the policy of the interface endpoints merges no other document, the gateway endpoint overrides none, and its own statement has a Sid of its own (TPL-0033)."
  }

  # Every statement that allows names the account of the caller identity,
  # for the principal and for the resource, and lets any principal through
  # only under these conditions.
  assert {
    condition = length(data.aws_iam_policy_document.interface_endpoints.statement) > 0 && alltrue([
      for statement in data.aws_iam_policy_document.interface_endpoints.statement :
      statement.effect == "Deny" || (
        alltrue([
          for key in ["aws:PrincipalAccount", "aws:ResourceAccount"] :
          contains([for condition in statement.condition : "${condition.test} ${condition.variable} ${join(",", condition.values)}"], "StringEquals ${key} ${data.aws_caller_identity.current.account_id}")
        ])
        && [for principal in statement.principals : "${principal.type} ${join(",", principal.identifiers)}"] == ["* *"]
        && try(length(statement.not_principals), 0) == 0
      )
    ])
    error_message = "Each statement that allows binds the principal and the resource to the account of the caller identity, with StringEquals on aws:PrincipalAccount and on aws:ResourceAccount (TPL-0033)."
  }

  # The one statement of the gateway endpoint beyond those: any principal may
  # read the objects of the bucket of Amazon ECR in the Region, and do
  # nothing else.
  assert {
    condition = length(data.aws_iam_policy_document.s3_endpoint.statement) == 1 && alltrue([
      for statement in data.aws_iam_policy_document.s3_endpoint.statement :
      statement.effect == "Allow"
      && toset(statement.actions) == toset(["s3:GetObject"])
      && toset(statement.resources) == toset(["arn:aws:s3:::prod-ap-northeast-1-starport-layer-bucket/*"])
      && try(length(statement.not_actions), 0) == 0
      && try(length(statement.not_resources), 0) == 0
      && [for principal in statement.principals : "${principal.type} ${join(",", principal.identifiers)}"] == ["* *"]
    ])
    error_message = "Beyond the statement of the interface endpoints, the gateway endpoint lets s3:GetObject alone through, on the bucket from which Amazon ECR serves the layers of the images in the Region of the provider (TPL-0033)."
  }
}

run "a_service_added_to_the_endpoints_gets_the_policy" {
  command = plan

  variables {
    interface_endpoints = ["ecr.api", "kms"]
  }

  assert {
    condition     = length(aws_vpc_endpoint.interface) == 2 && alltrue([for endpoint in aws_vpc_endpoint.interface : endpoint.policy == data.aws_iam_policy_document.interface_endpoints.json])
    error_message = "An endpoint of a service added to interface_endpoints gets the policy of the interface endpoints, with no other change."
  }
}

run "the_endpoints_can_stay_in_one_zone" {
  command = plan

  variables {
    interface_endpoints_in_every_zone = false
  }

  assert {
    condition     = length(local.endpoint_zones) == 1 && local.endpoint_zones[0] == "ap-northeast-1a"
    error_message = "With interface_endpoints_in_every_zone = false, an endpoint has one interface."
  }
}

run "one_nat_gateway_on_request" {
  command = plan

  variables {
    nat_gateways = "single"
  }

  assert {
    condition     = length(aws_nat_gateway.this) == 1 && length(aws_route.private_internet) == 2
    error_message = "With nat_gateways = single, the private subnets of every zone share one NAT gateway."
  }
}

run "one_nat_gateway_for_each_zone_on_request" {
  command = plan

  variables {
    nat_gateways = "per-zone"
  }

  assert {
    condition     = length(aws_nat_gateway.this) == 2 && length(aws_route.private_internet) == 2
    error_message = "With nat_gateways = per-zone, each zone needs a NAT gateway of its own."
  }
}

run "the_database_subnets_have_no_route_out" {
  command = plan

  assert {
    condition     = length(aws_route_table_association.database) == 2
    error_message = "Each database subnet needs the route table of the database subnets."
  }
}

run "one_zone_is_rejected" {
  command = plan

  variables {
    availability_zones = ["ap-northeast-1a"]
  }

  expect_failures = [var.availability_zones]
}

run "a_small_address_range_is_rejected" {
  command = plan

  variables {
    cidr_block = "10.0.0.0/24"
  }

  expect_failures = [var.cidr_block]
}

run "an_unknown_kind_of_nat_gateway_is_rejected" {
  command = plan

  variables {
    nat_gateways = "two"
  }

  expect_failures = [var.nat_gateways]
}
