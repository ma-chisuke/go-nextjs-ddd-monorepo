# The network of one environment (TPL-0015): a VPC with three kinds of subnet
# in each Availability Zone.
#
#   public     the load balancer of the web front end
#   private    the tasks of the contexts and of the web front end
#   database   the Aurora cluster
#
# Only what sits in a public subnet can be reached from the internet, so the
# APIs of the contexts stay private by where they run (TPL-0014).
#
# By default nothing in the private subnets can reach the internet either.
# The tasks reach the AWS services that they call through VPC endpoints (AWS
# PrivateLink), so their traffic stays inside the VPC. The policies of the
# endpoints let through the principals and the resources of the account alone
# (TPL-0033).
#
# A NAT gateway (var.nat_gateways) gives the private subnets a route to the
# internet, for a task that calls a service outside AWS. The environments of
# the template have one, for the web tasks, which sign a person in at the
# provider of OpenID Connect over the internet (TPL-0030). The security group
# of each task still decides what it reaches: that of the web tasks allows
# HTTPS out, and those of the contexts allow no address outside the VPC.

locals {
  zones = { for index, zone in var.availability_zones : zone => index }

  # The zones whose public subnet holds a NAT gateway.
  nat_zones = {
    none     = {}
    single   = { (var.availability_zones[0]) = 0 }
    per-zone = local.zones
  }[var.nat_gateways]

  # The zones whose private subnet holds a network interface of each
  # interface endpoint.
  endpoint_zones = var.interface_endpoints_in_every_zone ? var.availability_zones : [var.availability_zones[0]]
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

data "aws_region" "current" {}

resource "aws_vpc" "this" {
  cidr_block           = var.cidr_block
  enable_dns_support   = true
  enable_dns_hostnames = true

  tags = {
    Name = var.environment
  }
}

# The default security group of a VPC allows all traffic between its members.
# Managing it without rules closes it, so a resource that names no security
# group can talk to nothing.
resource "aws_default_security_group" "this" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "${var.environment}-default-unused"
  }
}

# Subnets -------------------------------------------------------------------

# The address range is cut into 16 parts: the public subnets take the parts
# from 0, the private ones from 4, and the database ones from 8, one for each
# of up to four zones.
resource "aws_subnet" "public" {
  for_each = local.zones

  vpc_id            = aws_vpc.this.id
  availability_zone = each.key
  cidr_block        = cidrsubnet(var.cidr_block, 4, each.value)

  # A load balancer and a NAT gateway get their public addresses themselves.
  map_public_ip_on_launch = false

  tags = {
    Name = "${var.environment}-public-${each.key}"
  }
}

resource "aws_subnet" "private" {
  for_each = local.zones

  vpc_id            = aws_vpc.this.id
  availability_zone = each.key
  cidr_block        = cidrsubnet(var.cidr_block, 4, 4 + each.value)

  tags = {
    Name = "${var.environment}-private-${each.key}"
  }
}

resource "aws_subnet" "database" {
  for_each = local.zones

  vpc_id            = aws_vpc.this.id
  availability_zone = each.key
  cidr_block        = cidrsubnet(var.cidr_block, 4, 8 + each.value)

  tags = {
    Name = "${var.environment}-database-${each.key}"
  }
}

# Routes --------------------------------------------------------------------

resource "aws_internet_gateway" "this" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = var.environment
  }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "${var.environment}-public"
  }
}

resource "aws_route" "public_internet" {
  route_table_id         = aws_route_table.public.id
  destination_cidr_block = "0.0.0.0/0"
  gateway_id             = aws_internet_gateway.this.id
}

resource "aws_route_table_association" "public" {
  for_each = local.zones

  subnet_id      = aws_subnet.public[each.key].id
  route_table_id = aws_route_table.public.id
}

# One route table for each zone, so that each zone can use the NAT gateway of
# its own zone when there is one. Without a NAT gateway, a private subnet has
# the local route and the route to Amazon S3 alone.
resource "aws_route_table" "private" {
  for_each = local.zones

  vpc_id = aws_vpc.this.id

  tags = {
    Name = "${var.environment}-private-${each.key}"
  }
}

resource "aws_route_table_association" "private" {
  for_each = local.zones

  subnet_id      = aws_subnet.private[each.key].id
  route_table_id = aws_route_table.private[each.key].id
}

# The database subnets have the local route alone.
resource "aws_route_table" "database" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "${var.environment}-database"
  }
}

resource "aws_route_table_association" "database" {
  for_each = local.zones

  subnet_id      = aws_subnet.database[each.key].id
  route_table_id = aws_route_table.database.id
}

# Endpoints -----------------------------------------------------------------

# What may pass through the endpoints (TPL-0033). An endpoint policy grants
# nothing: it bounds what a request through the endpoint may do, on top of
# the policies of the role and of the resource. These let through a request
# of a principal of this account to a resource of this account, so a task
# that is taken over can neither carry data to a bucket, a queue, or a secret
# of another account, nor bring in the credentials of another account.
#
# The tasks call through the endpoints as roles of this account: ECS pulls
# the image, writes the logs, and reads the secrets with the task execution
# role, and the processes call EventBridge, SQS, and Amazon SES with the task
# role. aws:PrincipalAccount is in the context of every request, and
# aws:ResourceAccount in that of most actions; the actions that lack it are
# none that the tasks call (the IAM User Guide, "AWS global condition context
# keys").
#
# The layers of an image are the exception. Amazon ECR keeps them in a
# bucket of AWS in each Region, and the task downloads them with a URL that
# an account of Amazon ECR signed, so neither the principal nor the bucket
# is of this account (the Amazon ECR User Guide, "Minimum Amazon S3 Bucket
# Permissions for Amazon ECR").
#
# The README lists what the documentation of AWS does not settle, such as the
# principal with which the proxy of Service Connect calls through ecs-agent.
locals {
  account_id = data.aws_caller_identity.current.account_id
  ecr_layers = "arn:${data.aws_partition.current.partition}:s3:::prod-${data.aws_region.current.region}-starport-layer-bucket/*"
}

# The policy of every interface endpoint, of a service added to
# interface_endpoints too.
data "aws_iam_policy_document" "interface_endpoints" {
  statement {
    sid       = "ThisAccountAlone"
    effect    = "Allow"
    actions   = ["*"]
    resources = ["*"]

    # Any principal, which the conditions bind to this account. A gateway
    # endpoint takes no other form of the principal.
    principals {
      type        = "*"
      identifiers = ["*"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:PrincipalAccount"
      values   = [local.account_id]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:ResourceAccount"
      values   = [local.account_id]
    }
  }
}

# The policy of the gateway endpoint of Amazon S3: the statement of the
# interface endpoints, and the reading of the layers of the images.
data "aws_iam_policy_document" "s3_endpoint" {
  source_policy_documents = [data.aws_iam_policy_document.interface_endpoints.json]

  statement {
    sid       = "ReadTheLayersOfImages"
    effect    = "Allow"
    actions   = ["s3:GetObject"]
    resources = [local.ecr_layers]

    principals {
      type        = "*"
      identifiers = ["*"]
    }
  }
}

# The layers of a container image come from Amazon S3, through a gateway
# endpoint, which costs nothing. A security group names Amazon S3 by the
# prefix list of this endpoint.
resource "aws_vpc_endpoint" "s3" {
  vpc_id            = aws_vpc.this.id
  service_name      = "com.amazonaws.${data.aws_region.current.region}.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = [for table in aws_route_table.private : table.id]
  policy            = data.aws_iam_policy_document.s3_endpoint.json

  tags = {
    Name = "${var.environment}-s3"
  }
}

# The interface endpoints accept HTTPS from inside the VPC. A task reaches
# them when its own security group allows HTTPS to this group.
resource "aws_security_group" "endpoints" {
  name        = "${var.environment}-endpoints"
  description = "The interface endpoints of the AWS services."
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${var.environment}-endpoints"
  }
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_https" {
  security_group_id = aws_security_group.endpoints.id
  description       = "HTTPS from inside the VPC."
  cidr_ipv4         = aws_vpc.this.cidr_block
  from_port         = 443
  to_port           = 443
  ip_protocol       = "tcp"
}

# With private DNS, the usual name of a service, such as
# logs.<region>.amazonaws.com, resolves to the endpoint inside the VPC, so
# the SDKs and the ECS agent need no setting.
resource "aws_vpc_endpoint" "interface" {
  for_each = var.interface_endpoints

  vpc_id              = aws_vpc.this.id
  service_name        = "com.amazonaws.${data.aws_region.current.region}.${each.key}"
  vpc_endpoint_type   = "Interface"
  subnet_ids          = [for zone in local.endpoint_zones : aws_subnet.private[zone].id]
  security_group_ids  = [aws_security_group.endpoints.id]
  private_dns_enabled = true
  policy              = data.aws_iam_policy_document.interface_endpoints.json

  tags = {
    Name = "${var.environment}-${each.key}"
  }
}

# NAT gateways (optional) ---------------------------------------------------

resource "aws_eip" "nat" {
  for_each = local.nat_zones

  domain = "vpc"

  tags = {
    Name = "${var.environment}-nat-${each.key}"
  }
}

resource "aws_nat_gateway" "this" {
  for_each = local.nat_zones

  allocation_id = aws_eip.nat[each.key].id
  subnet_id     = aws_subnet.public[each.key].id

  tags = {
    Name = "${var.environment}-${each.key}"
  }

  # A NAT gateway needs the internet gateway of its VPC.
  depends_on = [aws_internet_gateway.this]
}

resource "aws_route" "private_internet" {
  for_each = var.nat_gateways == "none" ? {} : local.zones

  route_table_id         = aws_route_table.private[each.key].id
  destination_cidr_block = "0.0.0.0/0"
  nat_gateway_id         = aws_nat_gateway.this[var.nat_gateways == "single" ? var.availability_zones[0] : each.key].id
}

# Flow logs -----------------------------------------------------------------

# What the network accepted and rejected, for the day someone asks who talked
# to whom.
resource "aws_cloudwatch_log_group" "flow" {
  name              = "/${var.environment}/vpc/flow"
  retention_in_days = var.flow_log_retention_days
}

data "aws_iam_policy_document" "flow_assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["vpc-flow-logs.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "flow_write" {
  statement {
    actions = [
      "logs:CreateLogStream",
      "logs:PutLogEvents",
      "logs:DescribeLogStreams",
    ]
    resources = ["${aws_cloudwatch_log_group.flow.arn}:*"]
  }
}

resource "aws_iam_role" "flow" {
  name               = "${var.environment}-vpc-flow-logs"
  assume_role_policy = data.aws_iam_policy_document.flow_assume.json
}

resource "aws_iam_role_policy" "flow" {
  name   = "write-flow-logs"
  role   = aws_iam_role.flow.id
  policy = data.aws_iam_policy_document.flow_write.json
}

resource "aws_flow_log" "this" {
  vpc_id               = aws_vpc.this.id
  traffic_type         = "ALL"
  log_destination_type = "cloud-watch-logs"
  log_destination      = aws_cloudwatch_log_group.flow.arn
  iam_role_arn         = aws_iam_role.flow.arn

  tags = {
    Name = var.environment
  }
}
