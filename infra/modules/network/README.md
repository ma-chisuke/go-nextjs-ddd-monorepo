# network

The network of one environment: a VPC with a public, a private, and a database subnet in each Availability Zone (TPL-0015).

| Subnet | What runs there | Route out of the VPC |
|---|---|---|
| public | The load balancer of the web front end | The internet gateway |
| private | The tasks of the contexts and of the web front end | The AWS services through VPC endpoints; the internet through a NAT gateway when `nat_gateways` asks for one |
| database | The Aurora cluster | None |

Only what sits in a public subnet can be reached from the internet, so the APIs of the contexts are private by where they run (TPL-0014).

## How the tasks reach AWS

By default, nothing in the private subnets can reach the internet.
The tasks reach the AWS services that they call through VPC endpoints (AWS PrivateLink): a gateway endpoint for Amazon S3, and an interface endpoint for each service in `interface_endpoints`.
The traffic stays inside the VPC, and the security group that every task joins allows no address outside it: it allows HTTPS to the security group of the endpoints (`endpoints_security_group_id`) and to the prefix list of Amazon S3 (`s3_prefix_list_id`).

AWS describes a NAT gateway as the easiest way to reach its services, and names its cost: a NAT gateway cannot limit the destinations that a task talks to.
The security pillar of the AWS Well-Architected Framework recommends VPC endpoints as the default way to reach managed services.
The template follows that recommendation.

- An interface endpoint is charged by the hour for each zone. `interface_endpoints_in_every_zone = false` keeps one interface for each endpoint, which costs less and fails with its zone; it suits an environment such as stg.
- A task that calls a service outside AWS needs a route to the internet: set `nat_gateways` to `single` or `per-zone`, and allow the traffic in the security group of that task. The environments of the template set `single` for the web tasks, which sign a person in at Amazon Cognito over the internet (TPL-0030): their group allows HTTPS out (the module [web](../web/README.md)), and the groups of the contexts still allow no address outside the VPC.
- A service that the tasks call and that is not in `interface_endpoints` cannot be reached. Add it to the list.
- The default security group of the VPC has no rules, and the flow logs of the VPC go to CloudWatch Logs.

Not yet applied to AWS: the endpoint for the API of Amazon SES, `email`, and those of AWS X-Ray and Amazon CloudWatch, `xray` and `monitoring`, through which the collector in every task sends the spans and the metrics (TPL-0035). The guide of Amazon SES names `email` where it describes endpoint policies; check the names with `aws ec2 describe-vpc-endpoint-services` when you first apply the module.

## What the endpoints let through

Each endpoint has a policy, which lets through a request of a principal of the account to a resource of the account, and nothing else (TPL-0033).
An endpoint policy grants nothing: it bounds what a request through the endpoint may do, on top of the policies of the role and of the resource.
So a task that is taken over can neither carry data to a bucket, a queue, or a secret of another account, nor use the credentials of another account from inside the VPC.

The module builds two policies with `data "aws_iam_policy_document"`, and takes the account from the provider (`data "aws_caller_identity"`), not from an input.

- `interface_endpoints`, the policy of every interface endpoint, also of a service added to `interface_endpoints`: the statement `ThisAccountAlone`, which allows any action to any principal under two conditions, `StringEquals` on `aws:PrincipalAccount` and on `aws:ResourceAccount`, each the account.
- `s3_endpoint`, the policy of the gateway endpoint of Amazon S3: the same statement, and `ReadTheLayersOfImages`, which allows `s3:GetObject` on `arn:aws:s3:::prod-<region>-starport-layer-bucket/*` alone. Amazon ECR keeps the layers of the images in this bucket of AWS, and a task downloads them with a URL that an account of Amazon ECR signed, so neither the principal nor the bucket is of the account.

The calls through the endpoints, and the statement that lets each through:

| Endpoint | Who calls through it | Statement |
|---|---|---|
| `ecr.api`, `ecr.dkr` | ECS, with the task execution role, for the token of the registry and the manifest of the image | `ThisAccountAlone` |
| `s3` | ECS, for the layers of the image, with the URL that Amazon ECR signed | `ReadTheLayersOfImages` |
| `logs` | ECS, with the task execution role, for the logs of the processes and of the proxy of Service Connect | `ThisAccountAlone` |
| `secretsmanager` | ECS, with the task execution role, for the secrets of the task | `ThisAccountAlone` |
| `ecs-agent` | The proxy of Service Connect, for its configuration (`ecs:Poll`), under a principal that the documentation does not name | `ThisAccountAlone`, if that principal is of the account |
| `events` | The relay of a context, with its task role | `ThisAccountAlone` |
| `sqs` | The worker of a context that consumes events, with its task role | `ThisAccountAlone` |
| `email` | A process that sends mail, with its task role | `ThisAccountAlone` |
| `xray` | The collector in every task, with its task role, for the spans (OTLP at `/v1/traces`) | `ThisAccountAlone` |
| `monitoring` | The collector in every task, with its task role, for the metrics (OTLP at `/v1/metrics`) | `ThisAccountAlone` |

What the documentation of AWS does not settle, and the first apply of an environment shows ([Deploy to AWS](../../../docs/guides/deploy.md)):

- Under which principal the proxy of Service Connect calls through `ecs-agent` on Fargate. If that principal is not of the account, the policy refuses it, and the proxy gets no configuration.
- Whether the endpoints of `ecs-agent` and `events` accept a policy. The guide of Amazon ECS describes endpoint policies for Amazon ECS without naming each of its endpoints, and the guide of EventBridge names none for `events`; the guides of the other services each describe one. `aws ec2 describe-vpc-endpoint-services` answers in `VpcEndpointPolicySupported`.
- Whether the endpoint of `xray` carries the requests of OTLP at `/v1/traces`, as it carries the other requests of X-Ray. The guide of X-Ray describes the endpoint and its policies without naming the OTLP endpoint; the guide of CloudWatch says that the endpoint of `monitoring` carries the metrics of OTLP at `/v1/metrics`.
- Which account `aws:ResourceAccount` holds for an action that names no resource, such as `ecr:GetAuthorizationToken`, `xray:PutTraceSegments`, or `cloudwatch:PutMetricData`. The IAM User Guide lists the actions that lack the key, and no action of Amazon ECR is among them; the example policy that AWS publishes for `ecr.api` binds every action to the resources of an organization in the same way.

The documents that the policies follow, read on 2026-12-19:

- [Control access to VPC endpoints using endpoint policies](https://docs.aws.amazon.com/vpc/latest/privatelink/vpc-endpoints-access.html): a gateway endpoint takes the principal `*` alone, and a policy has at most 20,480 characters.
- [AWS global condition context keys](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_condition-keys.html): `aws:PrincipalAccount` is in every request, and `aws:ResourceAccount` in those of most actions.
- [Amazon ECR interface VPC endpoints](https://docs.aws.amazon.com/AmazonECR/latest/userguide/vpc-endpoints.html): the bucket of the layers, and `s3:GetObject` on it.
- [Amazon ECS task execution IAM role](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/task_execution_IAM_role.html): the role with which Fargate pulls the image, writes the logs, and reads the secrets.
- [Amazon ECS interface VPC endpoints](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/vpc-endpoints.html): the endpoint of the proxy of Service Connect, and the action `ecs:Poll` through it.
- [Setting up VPC endpoints with Amazon SES](https://docs.aws.amazon.com/ses/latest/dg/send-email-set-up-vpc-endpoints.html): endpoint policies on `email`, with `aws:PrincipalAccount`.
- [Using AWS X-Ray with VPC endpoints](https://docs.aws.amazon.com/xray/latest/devguide/xray-security-vpc-endpoint.html): the endpoint `xray`, in Asia Pacific (Tokyo) too, with endpoint policies; read on 2026-12-20.
- [Using CloudWatch and CloudWatch Synthetics with interface VPC endpoints](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/cloudwatch-and-interface-VPC.html): the endpoint `monitoring`, in Asia Pacific (Tokyo) too, with endpoint policies; read on 2026-12-20.
- [OTLP Endpoints](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch-OTLPEndpoint.html) of CloudWatch: the metrics of OTLP through the endpoint `monitoring`, with private DNS; read on 2026-12-20.
- The [data perimeter policy examples](https://github.com/aws-samples/data-perimeter-policy-examples) of AWS: the policies for `ecr.api` and Amazon S3, and the URL that an account of Amazon ECR signs for the layers.

The tests in `tests/` plan the module against a mock of the AWS provider, so `make check-all` runs them without an AWS account (`validate-terraform`).
They assert that each endpoint has its policy, that each statement that allows names the account of the provider, and that the gateway endpoint allows reading the bucket of the layers alone beyond that.
The mock renders no policy, so they read the statements as the module writes them, and assert that no document that a policy merges replaces or adds a statement.
The rehearsal applies the policies to AWS Emulator, which keeps them and enforces none ([Deploy to AWS](../../../docs/guides/deploy.md#without-an-aws-account)).

<!-- BEGIN_TF_DOCS -->
## Requirements

| Name | Version |
| ---- | ------- |
| terraform | >= 1.17 |
| aws | >= 6.0 |

## Providers

| Name | Version |
| ---- | ------- |
| aws | >= 6.0 |

## Modules

No modules.

## Resources

| Name | Type |
| ---- | ---- |
| [aws_cloudwatch_log_group.flow](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_group) | resource |
| [aws_default_security_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/default_security_group) | resource |
| [aws_eip.nat](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/eip) | resource |
| [aws_flow_log.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/flow_log) | resource |
| [aws_iam_role.flow](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role) | resource |
| [aws_iam_role_policy.flow](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role_policy) | resource |
| [aws_internet_gateway.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/internet_gateway) | resource |
| [aws_nat_gateway.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/nat_gateway) | resource |
| [aws_route.private_internet](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route) | resource |
| [aws_route.public_internet](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route) | resource |
| [aws_route_table.database](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route_table) | resource |
| [aws_route_table.private](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route_table) | resource |
| [aws_route_table.public](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route_table) | resource |
| [aws_route_table_association.database](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route_table_association) | resource |
| [aws_route_table_association.private](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route_table_association) | resource |
| [aws_route_table_association.public](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route_table_association) | resource |
| [aws_security_group.endpoints](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/security_group) | resource |
| [aws_subnet.database](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/subnet) | resource |
| [aws_subnet.private](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/subnet) | resource |
| [aws_subnet.public](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/subnet) | resource |
| [aws_vpc.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc) | resource |
| [aws_vpc_endpoint.interface](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_endpoint) | resource |
| [aws_vpc_endpoint.s3](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_endpoint) | resource |
| [aws_vpc_security_group_ingress_rule.endpoints_https](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.flow_assume](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.flow_write](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.interface_endpoints](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.s3_endpoint](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| availability\_zones | The Availability Zones of the subnets, such as `["ap-northeast-1a", "ap-northeast-1c"]`. Each zone gets one public, one private, and one database subnet. Two zones are the least that a load balancer and an Aurora cluster accept. | `list(string)` | n/a | yes |
| cidr\_block | The address range of the VPC. It needs a prefix of /20 or shorter: the module cuts it into 16 equal parts and gives one part to each subnet. | `string` | `"10.0.0.0/16"` | no |
| environment | The name of the environment, such as `stg`. Every resource is named after it. | `string` | n/a | yes |
| flow\_log\_retention\_days | How many days CloudWatch Logs keeps the flow logs of the VPC. | `number` | `30` | no |
| interface\_endpoints | The AWS services that the tasks in the private subnets reach through an interface endpoint (AWS PrivateLink), as the part of the service name after the Region: `ecr.api` stands for `com.amazonaws.<region>.ecr.api`. The default is what the services of the template call: Amazon ECR and CloudWatch Logs and Secrets Manager to start a task, the ECS agent for Service Connect, EventBridge, SQS, and the API of Amazon SES for the events and the mail, and AWS X-Ray (`xray`) and Amazon CloudWatch (`monitoring`) for the spans and the metrics that the collector in every task sends (TPL-0035). | `set(string)` | ```[ "ecr.api", "ecr.dkr", "logs", "secretsmanager", "ecs-agent", "events", "sqs", "email", "xray", "monitoring" ]``` | no |
| interface\_endpoints\_in\_every\_zone | Whether each interface endpoint has a network interface in every zone. An endpoint is charged for each zone by the hour; `false` keeps one interface, in the first zone, which the other zones reach across zones and which fails with its zone. | `bool` | `true` | no |
| nat\_gateways | The NAT gateways that give the private subnets a route to the internet: `none`, `single` (one gateway that every zone shares), or `per-zone`. The default is `none`: the tasks reach AWS through the endpoints and cannot reach the internet. A task that calls a service outside AWS needs a NAT gateway, and a rule in its security group that allows the traffic: the web tasks have both, for the provider of OpenID Connect (TPL-0030), so the environments of the template set `single`. | `string` | `"none"` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| availability\_zones | The Availability Zones of the subnets, in the order given. |
| database\_subnet\_ids | The IDs of the database subnets, one for each zone, in the order of the zones: for the Aurora cluster. |
| endpoints\_security\_group\_id | The ID of the security group of the interface endpoints. A task reaches the AWS services when its security group allows HTTPS to this group. |
| private\_subnet\_ids | The IDs of the private subnets, one for each zone, in the order of the zones: for the tasks of the contexts and of the web front end. |
| public\_subnet\_ids | The IDs of the public subnets, one for each zone, in the order of the zones: for the load balancer of the web front end. |
| s3\_prefix\_list\_id | The ID of the prefix list of Amazon S3 in this Region. A task pulls the layers of its image when its security group allows HTTPS to this prefix list. |
| vpc\_id | The ID of the VPC. |
<!-- END_TF_DOCS -->
