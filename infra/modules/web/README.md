# web

The web front end of one environment: the server of Next.js as an ECS service on Fargate, behind the one load balancer that the internet can reach (TPL-0014).

- The load balancer sits in the public subnets and serves HTTPS with TLS 1.2 or later. Port 80 only redirects to HTTPS.
- The tasks sit in the private subnets, without public addresses, and accept requests from the load balancer alone.
- The server calls the APIs of the contexts by name, such as `http://facility:8080`, as a client of Service Connect. The addresses arrive in `environment_variables`, so one image runs in every environment.
- The server reaches the APIs of `calls` alone (TPL-0033). For each, the module lets the group of the tasks send to port 8080 of the group of that API, and adds the rule to the group of that API that accepts it. The unit passes the APIs that `infra/callers/web.gen.json` lists, which `make gen` writes from `x-callers` of the API documents: an API is there when its document names `web`. The tasks also join the group of the services, from the module [platform](../platform/README.md), through which they reach AWS.
- The module requests a certificate for `domain_name` and validates it through the hosted zone, unless `certificate_arn` names one that exists. It points the domain name at the load balancer.
- The server holds secrets: the secrets of the sessions, and the private key with which it signs a token for each call of an API (TPL-0030). The unit passes them in `secrets`, from the module [keys](../keys/README.md), and ECS reads them from Secrets Manager into the environment of a task when it starts. The execution role may read exactly those secrets; the task definition holds their ARNs, never their values.
- The server signs a person in at the provider of OpenID Connect, which the unit names in `environment_variables` from the module [identity](../identity/README.md), with `WEB_ORIGIN`, the origin from which the server builds the addresses of sign-in and sign-out (TPL-0030). The module refuses a `WEB_ORIGIN` other than `https://<domain_name>`, the origin at which the load balancer serves the site: the client at the provider allows the addresses built from that origin alone.
- The tasks may send HTTPS to any address, through the NAT gateway of the network, and nothing else outside the VPC: the provider is reachable over the internet alone ([The one way out](#the-one-way-out)).
- The server calls no AWS service. The collector of OpenTelemetry runs beside it, as in the tasks of the contexts, and the role of the task has what the collector needs and nothing more ([The collector](#the-collector)).
- The health check of the load balancer and of the container, `/healthz`, calls no API, so a context that is down does not take the site down.

## The one public entry

Only this module creates something that the internet can reach.
Trivy reports a load balancer that faces the internet (`AWS-0053`), and [.trivyignore.yaml](../../../.trivyignore.yaml) allows that finding for `infra/modules/web/main.tf` alone.
A public load balancer in any other file still fails `make check`.

## The one way out

Only this module lets a task send to the internet.
The server reaches the discovery document, the keys, and the token endpoint of the provider of OpenID Connect, and Amazon Cognito serves the domain of a user pool through no VPC endpoint and publishes no list of its addresses (TPL-0030).
So the group of the tasks allows TCP on port 443 to `0.0.0.0/0`, and no other port; the private subnets reach the internet through the NAT gateway of the module [network](../network/README.md).
Trivy reports egress to any address (`AWS-0104`), and [.trivyignore.yaml](../../../.trivyignore.yaml) allows that finding for `infra/modules/web/main.tf` alone.
Such a rule in any other file, such as one of a context, still fails `make check`, and the rehearsal fails on a rule of a group of the tasks of stg that names an address range other than this one (`tools/scripts/infra-egress.sh`).

## The collector

The task runs the collector of OpenTelemetry (`infra/collector`, TPL-0035) as a second container, `collector`, from the image `collector.image`, as the module [context-service](../context-service/README.md#the-collector) does for every process of a context:

- The server gets `OTEL_EXPORTER_OTLP_ENDPOINT`, `http://127.0.0.1:4318`, and sends its spans and its metrics there over OTLP/HTTP. It gets `OTEL_TRACES_SAMPLER`, `parentbased_traceidratio`, and `OTEL_TRACES_SAMPLER_ARG`, `trace_sampling_ratio`, which the unit passes from `env.hcl`. The module rejects the three variables in `environment_variables`.
- The collector sends them on, signed with the task role, to AWS X-Ray and Amazon CloudWatch through the interface endpoints `xray` and `monitoring` of the module [network](../network/README.md), not through the NAT gateway: the group of the tasks reaches the internet on port 443, but the private DNS of the endpoints answers for the names of those services inside the VPC.
- X-Ray stores the spans in the log group of the server, `/<environment>/web`, in the stream `spans/web` that the module creates.
- The task role may do three things, and nothing more: `xray:PutTraceSegments`, `logs:PutLogEvents` on the stream `spans/web`, and `cloudwatch:PutMetricData` on the condition that the request names no namespace. The execution role may also pull from the repository `collector.repository_arn`.
- The server waits for the collector to start, and the collector is essential: when it stops, the task stops. The cost: a collector that crashes stops the server beside it, and a request that the load balancer still sends to the task until it deregisters it can fail.
- The collector runs as the user of its image, with a read-only root file system and no Linux capability, and its logs go to the log group of the server, in streams that start with `web-collector/`. It reserves `collector.memory_reservation` MiB (64 by default) of the memory of the task and may use `collector.memory` MiB (128); the task keeps its size.

## Working hours

With `working_hours`, which the unit passes from `env.hcl` (TPL-0034), the service `web` gets a scalable target of Application Auto Scaling and two scheduled actions, as each service of a context does ([context-service](../context-service/README.md#working-hours)): `web-stop` sets it to no task at `end`, every day, and `web-start` sets it back to `desired_count` at `start`, on each of `days`.
Outside the hours the target group has no target, and the load balancer answers every request with 503; the alarm on the 5xx of the site counts none of them while the service wants no task ([monitoring](../monitoring/README.md#working-hours)).
`desired_count` may be 0 for the same reason.
Terraform still owns the desired count, so a deployment outside the hours starts the task, which stops again at the next end of the hours.

## Not yet applied to AWS

`make check-all` applies this module to AWS Emulator with a certificate that the rehearsal requests itself, because the emulator never issues one. The default path, a certificate that ACM issues after the DNS validation, runs only in the tests of `tests/`, against a mock of the AWS provider.

AWS Emulator delivers no access log, because no request reaches its load balancer: the first apply shows the first object in the bucket ([Deploy](../../../docs/guides/deploy.md#what-the-first-apply-must-confirm)).

## The access log

The load balancer writes a line for every request to the bucket `<environment>-web-access-logs-<account>` (TPL-0035, [Observe](../../../docs/guides/observe.md#the-access-log-of-the-load-balancer)):

- CloudWatch Logs delivers the lines, as the vended log `ALB_ACCESS_LOGS` of the load balancer, a JSON object a line, compressed with gzip. The attribute `access_logs` of the load balancer, the older way, writes only to a bucket encrypted with keys that Amazon S3 manages, and Trivy requires a customer managed key for a bucket (`AWS-0132`); CloudWatch Logs writes to a bucket encrypted with a key of the account, so the bucket needs no exception.
- The bucket blocks every public access, has no ACL (`BucketOwnerEnforced`), keeps versions, and is encrypted with the key `alias/<environment>-web-access-logs`, which rotates, through a bucket key.
- The policy of the bucket lets the log delivery of CloudWatch Logs write under `AWSLogs/<account>/`, for a delivery source of the account and the Region, and nothing else, and refuses every request without TLS. It is the statement that CloudWatch Logs would add to the bucket itself, so that it adds none. The policy of the key lets the log delivery encrypt, on the same conditions.
- An object expires after `access_log_retention_days`, and a version that somebody deleted or overwrote a day later. Without `deletion_protection`, the bucket goes with its objects when the environment is destroyed.
- The delivery leaves no field out, and the documentation of AWS does not say whether one can be left out: the URL of each request is there with its query, also the code of a sign-in at `/auth/callback`, which signs nobody in without the verifier of PKCE that the server keeps (TPL-0030).
- A role reads the log only with `s3:GetObject` on the bucket and `kms:Decrypt` on the key: the role that plans the pull requests, with `ReadOnlyAccess`, cannot decrypt it.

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
| [aws_acm_certificate.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/acm_certificate) | resource |
| [aws_acm_certificate_validation.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/acm_certificate_validation) | resource |
| [aws_appautoscaling_scheduled_action.start](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/appautoscaling_scheduled_action) | resource |
| [aws_appautoscaling_scheduled_action.stop](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/appautoscaling_scheduled_action) | resource |
| [aws_appautoscaling_target.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/appautoscaling_target) | resource |
| [aws_cloudwatch_log_delivery.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_delivery) | resource |
| [aws_cloudwatch_log_delivery_destination.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_delivery_destination) | resource |
| [aws_cloudwatch_log_delivery_source.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_delivery_source) | resource |
| [aws_cloudwatch_log_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_group) | resource |
| [aws_cloudwatch_log_stream.spans](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_stream) | resource |
| [aws_ecs_service.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/ecs_service) | resource |
| [aws_ecs_task_definition.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/ecs_task_definition) | resource |
| [aws_iam_role.execution](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role) | resource |
| [aws_iam_role.task](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role) | resource |
| [aws_iam_role_policy.execution](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role_policy) | resource |
| [aws_iam_role_policy.task](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role_policy) | resource |
| [aws_kms_alias.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/kms_alias) | resource |
| [aws_kms_key.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/kms_key) | resource |
| [aws_lb.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/lb) | resource |
| [aws_lb_listener.http](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/lb_listener) | resource |
| [aws_lb_listener.https](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/lb_listener) | resource |
| [aws_lb_target_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/lb_target_group) | resource |
| [aws_route53_record.site](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route53_record) | resource |
| [aws_route53_record.validation](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/route53_record) | resource |
| [aws_s3_bucket.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket) | resource |
| [aws_s3_bucket_lifecycle_configuration.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket_lifecycle_configuration) | resource |
| [aws_s3_bucket_ownership_controls.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket_ownership_controls) | resource |
| [aws_s3_bucket_policy.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket_policy) | resource |
| [aws_s3_bucket_public_access_block.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket_public_access_block) | resource |
| [aws_s3_bucket_server_side_encryption_configuration.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket_server_side_encryption_configuration) | resource |
| [aws_s3_bucket_versioning.access_log](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/s3_bucket_versioning) | resource |
| [aws_security_group.load_balancer](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/security_group) | resource |
| [aws_security_group.tasks](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/security_group) | resource |
| [aws_vpc_security_group_egress_rule.calls](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_egress_rule) | resource |
| [aws_vpc_security_group_egress_rule.provider](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_egress_rule) | resource |
| [aws_vpc_security_group_egress_rule.to_tasks](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_egress_rule) | resource |
| [aws_vpc_security_group_ingress_rule.calls](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_vpc_security_group_ingress_rule.from_load_balancer](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_vpc_security_group_ingress_rule.http](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_vpc_security_group_ingress_rule.https](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.access_log_bucket](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.access_log_key](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.assume](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.execution](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.task](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| access\_log\_retention\_days | For how many days the bucket keeps each object of the access log of the load balancer: `access_log_retention_days` of the env.hcl of the environment, which says why. A version that somebody deleted or overwrote goes a day later. | `number` | n/a | yes |
| calls | The APIs of the contexts that the server may call, by the name of their context, each with the ID of the security group of that context: `security_group_id` of its unit, such as `{ facility = "sg-0123456789abcdef0" }`. The unit passes the APIs that `infra/callers/web.gen.json` lists: `make gen` writes it from `x-callers` of the API documents, and an API is there when its document names web (TPL-0033). For each, the module lets the group of the tasks send to port 8080 of the group of that API, and the group of that API accept port 8080 from the group of the tasks. No other rule lets the server reach an API. | `map(string)` | `{}` | no |
| certificate\_arn | The ARN of a certificate in AWS Certificate Manager that covers `domain_name`, in the Region of the load balancer. By default the module requests a certificate and validates it through the hosted zone; name one here to use a certificate that exists, such as a wildcard certificate of the team. | `string` | `null` | no |
| cluster\_arn | The ARN of the ECS cluster. | `string` | n/a | yes |
| collector | The collector of OpenTelemetry that runs beside the server in every task, as a second container (TPL-0035). `image` is its image with a tag or a digest, built from `infra/collector/` and pushed to the repository `collector` of the module registry, and `repository_arn` the ARN of that repository: `repository_arns` of the module registry. `memory_reservation` is the MiB of memory that the container reserves, and `memory` the most that it may use, from which the collector takes its limits (infra/collector/config.yaml). The collector of the contrib distribution holds about 40 MiB at rest; 64 and 128 leave room for the spans of a burst. Both come out of the memory of the task, beside the server and the proxy of ECS Service Connect. | ```object({ image = string repository_arn = string memory_reservation = optional(number, 64) memory = optional(number, 128) })``` | n/a | yes |
| cpu | The CPU units of a task; 1024 is one vCPU. Fargate accepts certain pairs of CPU and memory. | `number` | `256` | no |
| cpu\_architecture | The CPU architecture that the image is built for: `X86_64` or `ARM64`. | `string` | `"X86_64"` | no |
| deletion\_protection | Whether the load balancer refuses to be deleted. Without it, the bucket of the access log goes with its objects when the environment is destroyed; with it, the bucket refuses while it holds one. | `bool` | `true` | no |
| desired\_count | How many tasks run. With 0, the load balancer has no target and answers every request with 503, as it does outside the working hours of an environment that has them (TPL-0034). | `number` | `1` | no |
| domain\_name | The domain name of the site, such as `stg.example.com`. The module requests a certificate for it and points the name at the load balancer. | `string` | n/a | yes |
| environment | The name of the environment, such as `stg`. Every resource is named after it. | `string` | n/a | yes |
| environment\_variables | The environment variables of the server, such as `FACILITY_API_URL = "http://facility:8080"`. Their values are plain in the task definition, so a secret belongs in `secrets`, not here. The module sets those of OpenTelemetry itself: OTEL\_EXPORTER\_OTLP\_ENDPOINT, OTEL\_TRACES\_SAMPLER, and OTEL\_TRACES\_SAMPLER\_ARG. The unit passes those of the provider of OpenID Connect from the module identity, `WEB_ORIGIN` among them, which must be `https://<domain_name>`: the server builds the addresses of sign-in and sign-out from it, and the client at the provider allows those built from the same origin. | `map(string)` | n/a | yes |
| hosted\_zone\_id | The ID of the public hosted zone in Amazon Route 53 that holds `domain_name`. The records of the name and of the validation of the certificate go there. | `string` | n/a | yes |
| image | The image of the frontend, with its tag, such as `111111111111.dkr.ecr.ap-northeast-1.amazonaws.com/web:0123456789abcdef`. | `string` | n/a | yes |
| log\_retention\_days | How many days CloudWatch Logs keeps the logs of the server. | `number` | `30` | no |
| memory | The memory of a task, in MiB. | `number` | `512` | no |
| namespace\_arn | The ARN of the Service Connect namespace of the cluster. Through it the server of Next.js calls the APIs of the contexts by name, such as `http://facility:8080`. | `string` | n/a | yes |
| public\_subnet\_ids | The IDs of the public subnets, for the load balancer. | `list(string)` | n/a | yes |
| repository\_arn | The ARN of the Amazon ECR repository of the image. The task may pull from this repository and from that of the collector, and from no other. | `string` | n/a | yes |
| secrets | The secrets of the server, from the name of a variable to what ECS reads into it when a task starts (`valueFrom`): the ARN of a secret of Secrets Manager, or `<ARN>:<key>::` for one key of a JSON secret, such as `{ SESSION_KEY_1 = "arn:aws:secretsmanager:ap-northeast-1:111111111111:secret:stg/keys/session/1-AbCdEf" }`. The unit passes the secrets of the sessions and the private key with which the server signs its tokens, from the module keys (TPL-0030). The execution role may read exactly these secrets, and the task definition holds their ARNs, never their values. A secret must use the key that AWS manages for Secrets Manager: the role has no permission of AWS KMS. | `map(string)` | `{}` | no |
| services\_security\_group\_id | The ID of the security group that every task of the environment joins. It lets the task reach the AWS services through the endpoints of the VPC, and call no API. | `string` | n/a | yes |
| subnet\_ids | The IDs of the private subnets, for the tasks. | `list(string)` | n/a | yes |
| trace\_sampling\_ratio | The share of the traces that the server keeps, from 0 to 1, such as `1` for all of them: `trace_sampling_ratio` of `env.hcl`. The server keeps a trace that starts in it at this ratio, and follows the decision of its caller for a trace that comes with a parent (the sampler `parentbased_traceidratio` of OpenTelemetry), so that a trace is kept whole or not at all. | `number` | n/a | yes |
| vpc\_id | The ID of the VPC. | `string` | n/a | yes |
| working\_hours | The working hours of the environment (TPL-0034), or null for an environment whose services run all the time. The unit passes `working_hours` of env.hcl, and the variable has no default, so that no unit leaves it out. `days` are the days of the week on which the hours start, from `MON` to `SUN`; `start` and `end` are times of the same day, `HH:MM`; `time_zone` is the name of a time zone of the IANA database, such as `Asia/Tokyo`: Application Auto Scaling takes the canonical names that Joda-Time knows. The service `web` then gets a scalable target of Application Auto Scaling and two scheduled actions: `web-stop` sets it to no task at the end of the hours, every day, and `web-start` sets it back to `desired_count` at the start, on the days. In a time zone with daylight saving time, AWS moves the actions with the clock; the documentation does not say what an action does at a time that the change skips or repeats, so keep both times out of those hours. | ```object({ days = list(string) start = string end = string time_zone = string })``` | n/a | yes |

## Outputs

| Name | Description |
| ---- | ----------- |
| access\_log\_bucket\_name | The name of the bucket that holds the access log of the load balancer, under `AWSLogs/<account>/elasticloadbalancing/<region>/<yyyy>/<mm>/<dd>/` (docs/guides/observe.md). |
| load\_balancer\_arn\_suffix | The last part of the ARN of the load balancer, such as `app/stg-web/0123456789abcdef`: the dimension `LoadBalancer` of its metrics in CloudWatch, for the alarms (infra/modules/monitoring). |
| load\_balancer\_dns\_name | The DNS name of the load balancer, which the record of the domain name points at. |
| security\_group\_id | The ID of the security group of the tasks, from which the APIs of `calls` accept port 8080. |
| service\_name | The name of the ECS service. |
| target\_group\_arn\_suffix | The last part of the ARN of the target group of the web tasks, such as `targetgroup/stg-web/0123456789abcdef`: the dimension `TargetGroup` of its metrics in CloudWatch, for the alarms (infra/modules/monitoring). |
| url | The address of the site. |
<!-- END_TF_DOCS -->
