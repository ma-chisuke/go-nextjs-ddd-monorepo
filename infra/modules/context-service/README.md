# context-service

Everything of one bounded context on ECS (TPL-0014): the service of its API, if it has one, a service for each worker, the task definition of each job that runs as a task of its own, the roles of its tasks, its logs, its security group, its subscription to events (TPL-0013), and the schedules of its jobs (TPL-0036).
The processes are those of `compose.yaml`, from the same image and with the same commands; in AWS, the collector of OpenTelemetry runs beside each of them ([The collector](#the-collector)).

| Process | ECS service | Command | Reached at |
|---|---|---|---|
| The API (`api`) | `<name>` | The image as it is | `http://<name>:8080`, through ECS Service Connect |
| A worker (`workers`) | `<name>-<key>` | `command`, such as `["relay"]`; an empty list runs the image as it is | Nowhere |
| A job of the way `task` (`jobs`) | None: its schedule starts each task of the task definition `<environment>-<name>-job-<job>` | `["job", "<job>"]`, the mode job of the command | Nowhere |

For the three contexts of the template:

| Context | `api` | `workers` | `publishes_events` | `subscription` | `calls` | `jobs` |
|---|---|---|---|---|---|---|
| Facility | `{ secrets = <the public keys of web and of Reservation> }` | `{ relay = { command = ["relay"] } }` | `true` | | | |
| Reservation | `{ secrets = <its private key, and the public keys of web> }` | `{ relay = { command = ["relay"] }, consumer = { command = ["consumer"] } }` | `true` | `/contexts/facility`, the retired rooms | `facility` | `remind-organizers`, every five minutes, through its queue; `summarize-usage`, every night at 03:00 in Tokyo, as a task of its own |
| Notification | | `{ worker = { command = [] } }` | | `/contexts/reservation`, the confirmed, rescheduled, and cancelled reservations, and the reminders | | |

## Private by construction

Nothing that the module creates can be reached from outside the VPC, and no variable could change that: a task gets no public address, no service is behind a load balancer, and the security groups name no address range.
The tests in `tests/` check it, and review checks that only the module of the web front end creates a public entry.

- Every task runs in the private subnets, and joins two security groups: the group of the services, from the module [platform](../platform/README.md), which reaches AWS through the endpoints of the VPC, and the group of the context, `<environment>-<name>`, which the API and the workers of the context share. The group of the context reaches PostgreSQL (5432) in the security group of the database, and the module adds the rule to the database group that accepts it.
- Every service enables ECS Service Connect, so every process of a service resolves the API of another context by name, such as `http://facility:8080`, the address that it has in Docker Compose too. A task of a job of the way `task` belongs to no service, and resolves no such name ([Jobs](#jobs)). The service of the API also serves under the name of the context, on its port `http` (8080).
- A process reaches the APIs of `calls` alone (TPL-0033). For each, the module lets the group of the context send to port 8080 of the group of that API, and adds the rule to the group of that API that accepts it. The unit of the context passes the APIs that `infra/callers/<name>.gen.json` lists, which `make gen` writes from `x-callers` of the API documents: an API is there when its document names the context.
- No rule of the module lets anything into the group of its own context. The API of the context accepts port 8080 from the groups of its callers alone, because the unit of each caller adds the rule for that caller; a context without an API accepts nothing on 8080.
- A context that needs more than this, such as a call to a service outside AWS, adds a rule to its own group (`security_group_id`).

## Configuration and secrets

A process reads its configuration from environment variables (TPL-0014), and every process of the context gets these:

- `environment_variables`, such as `FACILITY_API_URL = "http://facility:8080"`.
- `AWS_REGION`, the Region of the provider.
- `DATABASE_URL`, from the key `url` of the secret `database.secret_arn`. ECS reads it from Secrets Manager when a task starts, so the code calls no AWS API to read it, and the task definition holds the ARN of the secret, not its value. The module rejects `DATABASE_URL` in `environment_variables`.
- `DATABASE_READ_URL`, from the key `read_url` of the same secret, when `database.has_reader` is true: the reader endpoint of the database, for the reads that a use case lets go stale (TPL-0032). When it is false, the task definition does not name the key, and the service reads from the writer through `DATABASE_URL` alone: without a reader, the reader endpoint reaches the writer, and a second pool would only add connections to it. The unit of a context passes `has_reader` of the module [database](../database/README.md), which is true with more than one instance. The module rejects `DATABASE_READ_URL` in `environment_variables` too.
- `EVENT_BUS_NAME`, when `publishes_events` is true.
- `EVENTS_QUEUE_URL`, with a `subscription`: the queue that the module creates with the module [event-subscription](../event-subscription/README.md).
- `OTEL_EXPORTER_OTLP_ENDPOINT`, `http://127.0.0.1:4318`: the collector in the same task ([The collector](#the-collector)).
- `OTEL_TRACES_SAMPLER`, `parentbased_traceidratio`, and `OTEL_TRACES_SAMPLER_ARG`, `trace_sampling_ratio`: a process keeps that share of the traces that start in it, and follows its caller for the others, so a trace is whole or absent. The unit passes `trace_sampling_ratio` of `env.hcl`. The module rejects the three variables of OpenTelemetry in `environment_variables`.

Each process also gets the secrets of its own: `api.secrets` for the API, and `secrets` of each worker for that worker, each from the name of a variable to the ARN of a secret of Secrets Manager, or `<ARN>:<key>::` for one key of a JSON secret.
The unit passes the keys of the tokens there, from the module [keys](../keys/README.md) (TPL-0030): to the API, the public key of each caller that its document names, `API_TOKEN_PUBLIC_KEY_1_<CALLER>` and `API_TOKEN_PUBLIC_KEY_2_<CALLER>`, and the private key of the context, `API_TOKEN_SIGNING_KEY`, when the API calls another; to a worker that calls an API, the private key.
A process that neither signs nor verifies a token, such as a relay, gets no key.
The module rejects a secret with the name of a variable that it sets itself or that `environment_variables` holds, and a secret that is not in Secrets Manager.

## Roles

- The execution role, with which ECS starts a task: it may pull from the repositories `repository_arn` and `collector.repository_arn` alone, write to the log group of the context, and read exactly the secret of the database and the secrets of its processes, with `kms:Decrypt` on `database.kms_key_arn` when a customer managed key encrypts the secret of the database. The secrets of the processes use the key that AWS manages for Secrets Manager, as those of the module keys do. Since one execution role starts every process of the context, it reads the secrets of all of them, and never the private key of another signer. The processes never get its permissions.
- The task role, with which the processes and the collector call AWS. It has only what the context calls: `events:DescribeEventBus` and `events:PutEvents` on the bus when `publishes_events` is true, `sqs:ReceiveMessage` and `sqs:DeleteMessage` on the queue of the context with a subscription, and the statements of `iam_statements`, such as `ses:SendEmail` for a context that sends mail through Amazon SES. Only ECS of the same account and Region may take it on.
- For the collector, the task role of every context also has three statements, and nothing more of X-Ray or CloudWatch:
  - `xray:PutTraceSegments`, as which X-Ray takes the spans at its OTLP endpoint;
  - `logs:PutLogEvents` on the streams `spans/*` of the log group of the context, where X-Ray writes them;
  - `cloudwatch:PutMetricData`, on the condition that the request names no namespace, as a request to the OTLP endpoint of CloudWatch does not.

  Both actions of X-Ray and CloudWatch name no resource.

The two roles belong to the context, so the API and the workers of one context share them.

## The tasks

- Fargate, in the network mode `awsvpc`, with `cpu_architecture` (`X86_64` by default).
- The health check of the image, `/service healthcheck`, for the API and the workers alike, with the timing of `backend/Dockerfile`.
- A read-only root file system and no Linux capability, as in `compose.yaml`; the image runs as a user other than root.
- The logs of every process and of its proxy go to the log group `/<environment>/<name>`, in streams that start with the name of the process, such as `api/` or `relay/`; those of its collector, in streams that start with `api-collector/` or `relay-collector/`.
- A deployment whose tasks do not become healthy stops and rolls back (the deployment circuit breaker). There is no ECS Exec.
- The proxy of Service Connect runs in each task, beside the process, and shares its CPU and memory. AWS recommends 256 more CPU units and 64 MiB more memory for it; the defaults, 256 CPU units and 512 MiB, leave it a share of a small task.

## Jobs

The input `jobs` names the scheduled work of the context (TPL-0036), by the name of each job: its `schedule`, `rate(...)` or `cron(...)`, its `time_zone` for a cron expression, and its `way`.
The unit reads them from `infra/live/_units/contexts/<name>.jobs.json`, and lint-arch compares that file with the list of jobs of the command of the context (rule `arch/job-list`), so a job that only one of them names fails `make check`.

- The way `queue`, the first way of TPL-0036: the module [job-schedules](../job-schedules/README.md) creates a schedule of EventBridge Scheduler for each such job, in the schedule group `<environment>-<name>`, which puts a message on the queue of the subscription; the consumer of the context runs the job. The schedules set their retry policy, keep what Scheduler cannot hand over in `<name>-jobs-undelivered`, which the module [monitoring](../monitoring/README.md) watches, and send with the role `<environment>-<name>-scheduler`, which may send to the queue of the context alone, beside that dead-letter queue. The module refuses such a job of a context without a subscription or without a worker.
- The way `task`, the second way: the module creates the task definition `<environment>-<name>-job-<job>`, from the image of the context, whose command is `["job", "<job>"]`, the mode job of the command of the context, which runs the job once under its lock and ends. It has the size of `cpu` and `memory` of the job, 256 CPU units and 512 MiB by default, the roles, the logs, and the collector of the services, with its lines in the streams `job-<job>/` and its spans in `spans/job-<job>`, no health check, and no port. It gets `DATABASE_URL` alone, and calls no API: ECS Service Connect serves only the tasks that services create, so a task that Scheduler starts cannot resolve `http://<context>:8080` ("Service Connect doesn't support the following: … Standalone tasks", [Amazon ECS Service Connect components](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect-concepts-deploy.html), read on 2026-12-23). A job that calls the API of another context takes the way `queue`. The schedule of the job, from the module [job-schedules](../job-schedules/README.md), starts a task of it on the cluster, on Fargate, in the private subnets and the groups of the services of the context, with the retry policy and the dead-letter queue of the other schedules; the role of Scheduler may start that task definition alone, on the cluster alone, and pass the two roles of the context to ECS alone. Such a job needs no subscription and no worker, and a context of such jobs alone, without an API or a worker, is valid. The rule of the failed jobs of the module [monitoring](../monitoring/README.md) sends each task of the job that fails to the topic of the alarms; it reads the family from the output `jobs`.

A job adds nothing to the role of the tasks: the consumer receives the invocations of a job of the way `queue` as it receives the events, and a task of a job calls AWS with the role of the other processes. A context without jobs has no schedule, no dead-letter queue of schedules, no role of Scheduler, and no task definition of a job.

## Working hours

An environment may name working hours in `env.hcl` (TPL-0034); the unit passes them as `working_hours`, and `null` runs the services all the time.
With working hours, every service that the module creates, the API and each worker, gets a scalable target of Application Auto Scaling and two scheduled actions, so a new context needs no edit for them. A job of the way `task` is no service: its schedule starts it at its time, also outside the hours, and the database wakes when it connects.

| Scheduled action | When, in `time_zone` | What it sets |
|---|---|---|
| `<service>-stop` | At `end`, every day | The minimum and the maximum capacity to 0: the service runs no task |
| `<service>-start` | At `start`, on each of `days` | Both to the desired count of the service: it runs its tasks again |

- Terraform still owns the desired count: the target has it as its minimum and its maximum. Outside the hours, a plan shows each service and its target going from 0 back to the count, and an apply sets both, so a deployment outside the hours starts the tasks. They stop again at the next end of the hours.
- The end recurs every day, so tasks that a deployment or `make infra-start` started outside the hours run until the next end at most. `make infra-stop` stops them sooner.
- The first target of an ECS service in the account creates the service-linked role `AWSServiceRoleForApplicationAutoScaling_ECSService`, which needs `iam:CreateServiceLinkedRole`: the role that deploys has it.
- In a time zone with daylight saving time, AWS moves the actions with the clock; what an action does at a time that the change skips or repeats is not documented.

[Deploy to AWS](../../../docs/guides/deploy.md) says what a person sees outside the hours.

## The collector

Every task runs the collector of OpenTelemetry (`infra/collector`, TPL-0035) as a second container, `collector`, from the image `collector.image`, which the unit takes from the repository `collector` of the module [registry](../registry/README.md).

- The process sends its spans and its metrics to it over OTLP/HTTP on the loopback address of the task, `http://127.0.0.1:4318`. The collector sends them on, signed with the task role, to AWS X-Ray and Amazon CloudWatch in the Region of the task, through the interface endpoints `xray` and `monitoring` of the module [network](../network/README.md); a context has no route to the internet (TPL-0014). Where the data goes is set in `infra/collector/config.yaml` alone ([Observe the backend and the web server](../../../docs/guides/observe.md)).
- X-Ray stores the spans as log events in the log group of the context, in the stream `spans/<process>` that the module creates, such as `spans/api`, and not in the log group `aws/spans` of the account. So the spans expire with the logs of the context, the task role writes to those streams alone, and CloudWatch Logs Insights finds the lines and the spans of a trace in one log group.
- The process waits for the collector to start (`dependsOn` with `START`), so ECS starts the collector first and stops it last, after the process has sent what it held. The collector has no health check: its image holds no program that could ask it.
- The collector is essential, as the process is: when it stops, the task stops, and a deployment whose collector cannot start stops at the circuit breaker. A process without its collector would run on and lose its telemetry unseen. The cost: a collector that crashes stops the process beside it.
- It runs as the user of its image, with a read-only root file system and no Linux capability. A collector in good health writes no log line; it sends none of its own telemetry anywhere.
- It reserves `collector.memory_reservation` MiB of memory (64 by default) and may use `collector.memory` MiB (128). Its memory limiter refuses data above 60 % of the limit, and `GOMEMLIMIT` makes Go collect its garbage before 80 %, so the collector stays below the limit at which ECS would stop it. It reserves no CPU of its own. The task keeps its size: the collector shares the CPU and the memory of the task with the process and the proxy of Service Connect. Measured on the image in Docker: at rest, about 40 MiB natively and 60 MiB under the emulation of amd64; at about 1,900 spans a second, less than 128 MiB.

Not yet applied to AWS. AWS Emulator accepts the module for the three contexts, wired with the modules network, registry, and platform, but it starts no task; the rehearsal checks that the task definition of every service, and of every job that a schedule starts, runs a collector and a process that sends to it (`tools/scripts/infra-collector.sh`). That a task pulls its images, reads its secrets, reaches another context by name, and gets its spans and metrics into X-Ray and CloudWatch is checked when the module is first applied to AWS.

The tests in `tests/` plan the module against a mock of the AWS provider, so `make check-all` runs them without an AWS account (`validate-terraform`). They also check that with working hours every service has its target and its two actions, at the times and in the time zone of the hours, and that without them no service has any; that a job of the way `queue` has its schedule, its retry policy, its dead-letter queue, and a role that may send to the queue of the context alone; that a job of the way `task` has its task definition, which no service runs, and a schedule that starts it, whose role may start that task definition alone and pass the roles of the context alone; and that a context without jobs has none of them.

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

| Name | Source | Version |
| ---- | ------ | ------- |
| jobs | ../job-schedules | n/a |
| subscription | ../event-subscription | n/a |

## Resources

| Name | Type |
| ---- | ---- |
| [aws_appautoscaling_scheduled_action.start](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/appautoscaling_scheduled_action) | resource |
| [aws_appautoscaling_scheduled_action.stop](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/appautoscaling_scheduled_action) | resource |
| [aws_appautoscaling_target.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/appautoscaling_target) | resource |
| [aws_cloudwatch_log_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_group) | resource |
| [aws_cloudwatch_log_stream.spans](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_log_stream) | resource |
| [aws_ecs_service.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/ecs_service) | resource |
| [aws_ecs_task_definition.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/ecs_task_definition) | resource |
| [aws_iam_role.execution](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role) | resource |
| [aws_iam_role.task](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role) | resource |
| [aws_iam_role_policy.execution](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role_policy) | resource |
| [aws_iam_role_policy.task](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role_policy) | resource |
| [aws_security_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/security_group) | resource |
| [aws_vpc_security_group_egress_rule.calls](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_egress_rule) | resource |
| [aws_vpc_security_group_egress_rule.database](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_egress_rule) | resource |
| [aws_vpc_security_group_ingress_rule.calls](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_vpc_security_group_ingress_rule.database](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/vpc_security_group_ingress_rule) | resource |
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.execution](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.execution_assume](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.task](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.task_assume](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| api | The API of the context, or null for a context without one, such as Notification. The API runs as the ECS service `<name>`, from the image with no command, and the other services call it at `http://<name>:8080`. `cpu` and `memory` are those of one task, in CPU units and MiB, as Fargate allows them; the proxy of ECS Service Connect runs in the task too. `secrets` are the secrets of the API beyond that of the database, from the name of a variable to what ECS reads into it when a task starts (`valueFrom`): the ARN of a secret of Secrets Manager, or `<ARN>:<key>::` for one key of a JSON secret. The unit passes the public keys of the callers of the API, with which it verifies their tokens, and the private key of the context when the API calls another, from the module keys (TPL-0030). | ```object({ desired_count = optional(number, 1) cpu = optional(number, 256) memory = optional(number, 512) secrets = optional(map(string), {}) })``` | `null` | no |
| calls | The APIs of other contexts that the processes of this context may call, by the name of their context, each with the ID of the security group of that context: `security_group_id` of its unit, such as `{ facility = "sg-0123456789abcdef0" }`. The unit passes the APIs that `infra/callers/<name>.gen.json` lists: `make gen` writes it from `x-callers` of the API documents, and an API is there when its document names this context (TPL-0033). For each, the module lets the group of this context send to port 8080 of the group of that API, and the group of that API accept port 8080 from the group of this context. No other rule lets a task of this context reach an API, or a task of another context reach the API of this one. | `map(string)` | `{}` | no |
| cluster\_arn | The ARN of the ECS cluster: `cluster_arn` of the module platform. | `string` | n/a | yes |
| collector | The collector of OpenTelemetry that runs beside the process in every task, as a second container (TPL-0035). `image` is its image with a tag or a digest, built from `infra/collector/` and pushed to the repository `collector` of the module registry, and `repository_arn` the ARN of that repository: `repository_arns` of the module registry. `memory_reservation` is the MiB of memory that the container reserves, and `memory` the most that it may use, from which the collector takes its limits (infra/collector/config.yaml). The collector of the contrib distribution holds about 40 MiB at rest; 64 and 128 leave room for the spans of a burst. Both come out of the memory of the task, beside the process and the proxy of ECS Service Connect. | ```object({ image = string repository_arn = string memory_reservation = optional(number, 64) memory = optional(number, 128) })``` | n/a | yes |
| cpu\_architecture | The CPU architecture of the image: `X86_64` or `ARM64`. Fargate on ARM64 (Graviton) costs less for the same size of task. | `string` | `"X86_64"` | no |
| database | The database of the context. `security_group_id` is the security group of the database: the module allows PostgreSQL (5432) from the tasks of the context into it. `secret_arn` is the ARN of a secret of Secrets Manager whose value is JSON with the key `url`, the URL of the runtime role of the context, which the processes get as DATABASE\_URL. `kms_key_arn` is the ARN of the customer managed key of AWS KMS that encrypts the secret, if one does; null for the key that AWS manages for Secrets Manager. `has_reader` says whether the database has a reader: `has_reader` of the module database. Then the processes also get the key `read_url` of the secret, the URL of the reader endpoint, as DATABASE\_READ\_URL, for the reads that a use case lets go stale (TPL-0032). False by default: without a reader, the processes read from the writer through DATABASE\_URL alone. | ```object({ security_group_id = string secret_arn = string kms_key_arn = optional(string) has_reader = optional(bool, false) })``` | n/a | yes |
| environment | The name of the environment, such as `stg`. The task definitions, the roles, the log group, and the security group of the context are named after it. | `string` | n/a | yes |
| environment\_variables | Environment variables of every process of the context, such as `{ FACILITY_API_URL = "http://facility:8080" }`. The module sets AWS\_REGION, DATABASE\_URL and DATABASE\_READ\_URL (from the secret), EVENT\_BUS\_NAME (when the context publishes events), EVENTS\_QUEUE\_URL (with a subscription), and OTEL\_EXPORTER\_OTLP\_ENDPOINT, OTEL\_TRACES\_SAMPLER, and OTEL\_TRACES\_SAMPLER\_ARG (for the collector and `trace_sampling_ratio`) itself. A secret belongs in Secrets Manager and in the `secrets` of its process, not here: the values are plain in the task definition. | `map(string)` | `{}` | no |
| event\_bus | The event bus of the environment: `event_bus` of the module platform. | ```object({ name = string arn = string })``` | n/a | yes |
| iam\_statements | More permissions of the role of the tasks, beyond the events and the queue, such as `[{ actions = ["ses:SendEmail"], resources = ["<ARN of the identity>"] }]` for a context that sends mail through Amazon SES. | ```list(object({ actions = list(string) resources = list(string) }))``` | `[]` | no |
| image | The image that every process of the context runs, with a tag or a digest, such as `<account>.dkr.ecr.<region>.amazonaws.com/reservation:<tag>`: built from `backend/Dockerfile` with the build argument CONTEXT, and pushed to a repository of the module registry. | `string` | n/a | yes |
| jobs | The jobs of the context, by name, such as `remind-organizers`: the scheduled work that a schedule of Amazon EventBridge Scheduler starts (TPL-0036). The unit reads them from `<context>.jobs.json` beside it, which lint-arch compares with the list of jobs of the command of the context (rule `arch/job-list`). The module creates the schedule of each job, with its retry policy, the dead-letter queue of the schedules, and the role with which Scheduler acts (infra/modules/job-schedules). `schedule` is an expression of `rate` or `cron`, such as `rate(5 minutes)`, and `time_zone` the time zone of a cron expression, a name of the IANA database, UTC without it. `way` is how the job runs. `queue`, the first way, puts a message on the queue of the subscription of the context, which its consumer runs: a context with such a job has a subscription and a worker that consumes its queue. `task`, the second way, starts a task of its own, from the task definition `<environment>-<name>-job-<job>`, which runs the image of the context with the arguments `job <job>`, the mode job of its command; the rule of the failed jobs of infra/modules/monitoring sends each such task that fails to the topic of the alarms. `cpu` and `memory` are those of the task of a job of the way task, as for a worker, 256 CPU units and 512 MiB by default; a job of the way queue runs in the consumer, and takes neither. | ```map(object({ schedule = string time_zone = optional(string) way = string cpu = optional(number) memory = optional(number) }))``` | `{}` | no |
| log\_retention\_days | How many days CloudWatch Logs keeps the logs of the context. 0 keeps them for ever. | `number` | `30` | no |
| name | The name of the context, such as `reservation`: the name of its command in `backend/cmd/`. The service of its API has this name, and the other contexts call the API at `http://<name>:8080`. | `string` | n/a | yes |
| namespace\_arn | The ARN of the namespace of ECS Service Connect: `namespace_arn` of the module platform. | `string` | n/a | yes |
| publishes\_events | Whether the context publishes integration events (TPL-0013). When true, the processes get EVENT\_BUS\_NAME, and the role of the tasks may put events on the bus and describe it: the relay checks at its start that the bus exists. | `bool` | `false` | no |
| repository\_arn | The ARN of the Amazon ECR repository of the image: `repository_arns` of the module registry. The tasks may pull from this repository and from that of the collector alone. | `string` | n/a | yes |
| services\_security\_group\_id | The ID of the security group that every task of every service joins, through which it reaches AWS: `services_security_group_id` of the module platform. | `string` | n/a | yes |
| subnet\_ids | The IDs of the private subnets in which the tasks run: `private_subnet_ids` of the module network. | `list(string)` | n/a | yes |
| subscription | The events that the context consumes, or null for a context that consumes none (TPL-0013). `sources` are the CloudEvents `source` of each publishing context, such as `/contexts/reservation`, and `event_types` the CloudEvents `type` of each event, such as `reservation.ReservationConfirmed.v1`. `retention_days` is for how many days the context keeps what it receives, which its queues follow; without it, they keep a message for 14 days. `make gen` writes all three from the AsyncAPI document of the context (TPL-0031). The module creates the queue of the context with the module event-subscription, gives the processes its URL as EVENTS\_QUEUE\_URL, and lets the role of the tasks receive and delete its messages. | ```object({ sources = list(string) event_types = list(string) retention_days = optional(number) })``` | `null` | no |
| trace\_sampling\_ratio | The share of the traces that the processes keep, from 0 to 1, such as `1` for all of them: `trace_sampling_ratio` of `env.hcl`. A process keeps a trace that starts in it at this ratio, and follows the decision of its caller for a trace that comes with a parent (the sampler `parentbased_traceidratio` of OpenTelemetry), so that a trace is kept whole or not at all. The web front end, where most traces start, keeps the same share. | `number` | n/a | yes |
| vpc\_id | The ID of the VPC: `vpc_id` of the module network. | `string` | n/a | yes |
| workers | The workers of the context, by name, such as `relay`: processes that serve no requests (TPL-0014). Each runs as the ECS service `<name>-<key>`, from the image of the context. `command` is the arguments of the image, such as `["relay"]`; an empty list runs the image as it is, as the worker of Notification does. `cpu` and `memory` are those of one task, in CPU units and MiB, as Fargate allows them; the proxy of ECS Service Connect runs in the task too. `secrets` are the secrets of the worker beyond that of the database, as for the API: the private key of the context, from the module keys, for a worker that calls an API (TPL-0030). A worker that calls none, such as a relay, gets none. | ```map(object({ command = list(string) desired_count = optional(number, 1) cpu = optional(number, 256) memory = optional(number, 512) secrets = optional(map(string), {}) }))``` | `{}` | no |
| working\_hours | The working hours of the environment (TPL-0034), or null for an environment whose services run all the time. The unit passes `working_hours` of env.hcl, and the variable has no default, so that no unit leaves it out. `days` are the days of the week on which the hours start, from `MON` to `SUN`; `start` and `end` are times of the same day, `HH:MM`; `time_zone` is the name of a time zone of the IANA database, such as `Asia/Tokyo`: Application Auto Scaling takes the canonical names that Joda-Time knows. Every service of the context then gets a scalable target of Application Auto Scaling and two scheduled actions: `<service>-stop` sets it to no task at the end of the hours, every day, and `<service>-start` sets it back to its desired count at the start, on the days. In a time zone with daylight saving time, AWS moves the actions with the clock; the documentation does not say what an action does at a time that the change skips or repeats, so keep both times out of those hours. | ```object({ days = list(string) start = string end = string time_zone = string })``` | n/a | yes |

## Outputs

| Name | Description |
| ---- | ----------- |
| api\_url | The URL at which the other services call the API of the context, such as `http://reservation:8080`, through ECS Service Connect; null when the context has no API. |
| events\_queue\_url | The URL of the queue of the events that the context consumes, which its processes get as EVENTS\_QUEUE\_URL; null without a subscription. |
| jobs | What the alarms watch of the jobs of the context (infra/modules/monitoring): the name of the dead-letter queue of their schedules, which holds the invocations that Scheduler could not hand over, and the name of their schedule group; the name of the queue to which the jobs of the way queue send, null without such a job; and the families of the task definitions of the jobs of the way task, whose tasks that fail the rule of the failed jobs sends to the topic of the alarms, empty without such a job. Null for a context without jobs. |
| log\_group\_name | The name of the CloudWatch log group of every process of the context, such as `/stg/reservation`. |
| relays | The names of the ECS services that relay the outbox of the context to the bus: the workers whose command is `relay`, when the context publishes events. Each reports the gauge `outbox.oldest_event.age` under the name of its service, `<name>-relay`, as backend/cmd names the process, for the alarms on the outbox (infra/modules/monitoring, TPL-0035). |
| security\_group\_id | The ID of the security group of the context, which its tasks join besides the group of the services. The unit of each caller of the API of the context passes it in `calls`, so that the group accepts the calls of that caller (TPL-0033). A rule that only this context needs, such as one to a service outside AWS, belongs here. |
| service\_names | The names of the ECS services of the context: `<name>` for the API, and `<name>-<key>` for each worker. A job of the way task has no service: its schedule starts each of its tasks. |
| subscription | What an alarm watches of the subscription of the context (infra/modules/monitoring): the names of its queue, of its dead-letter queue, of the queue of the events that the bus could not deliver, and of its rule on the bus; null without a subscription. |
| task\_role\_arn | The ARN of the role with which the processes of the context call AWS. |
<!-- END_TF_DOCS -->
