# job-schedules

The schedules of the jobs of one context (TPL-0036).
Amazon EventBridge Scheduler holds a schedule for each job in a schedule group named after the environment and the context.
A job of the way `queue`, the first way, puts a message at each invocation straight on the queue from which the consumer of the context reads its events, not through the event bus.
A job of the way `task`, the second way, starts a task of ECS of its own at each invocation, from the task definition of the job.
The module [context-service](../context-service/README.md) calls it for the jobs in its input `jobs`, and makes the task definition of each job of the way `task`.

| Resource | What it is |
|---|---|
| The schedule group `<environment>-<name>` | The schedules of the context, one for each job, named after the job |
| The queue `<name>-jobs-undelivered` | An invocation that Scheduler could not hand to the queue of the context, or a task that it could not start, after the retries of its policy, with the error as attributes of the message |
| The role `<environment>-<name>-scheduler` | What Scheduler assumes to act, and nothing else: `sqs:SendMessage` on the queue of the context, for the jobs of the way `queue`; `ecs:RunTask` on the families of the task definitions of the jobs of the way `task`, on the cluster of the environment alone, `ecs:TagResource` on the tasks that it starts, and `iam:PassRole` on the execution role and the role of the tasks of the context, to ECS alone; and `sqs:SendMessage` on `<name>-jobs-undelivered` |

The message of a job of the way `queue` is the envelope of an event that `message.json.tftpl` writes: its `type` is `<context>.job.<job>`, and Scheduler fills in its `time` with the time for which the invocation was scheduled (`<aws.scheduler.scheduled-time>`).
The consumer makes the id of the fact of the invocation, and the other members of the envelope, from the job and that time (`backend/internal/platform/job`), so its inbox drops a second delivery of one invocation.
A run that fails is a message that the consumer fails on: SQS delivers it again, and then moves it to the dead-letter queue of the context (`<name>-events-dlq`), which has its alarm already.

The schedule of a job of the way `task` targets the cluster, and starts one task of the task definition of the job on Fargate, in the private subnets and the security groups of the services of the context, without a public address, with the tags of its task definition and those that ECS manages.
The module gives such a schedule no input: [EcsParameters](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_EcsParameters.html) has no member for the command or the environment of a container, and no page that was read says what the `Input` of a target does for ECS ([Target](https://docs.aws.amazon.com/scheduler/latest/APIReference/API_Target.html): "For all other target types, a JSON is not required.", both read on 2026-12-23). So the command of the task definition is the mode `job <name>` of the command of the context, and the task learns no time for which it was scheduled.
Scheduler tries again only the call of `RunTask`. A task that started and then failed, or that could not start its container, reaches the topic of the alarms through the rule of the failed jobs of the module [monitoring](../monitoring/README.md).
The pages of Scheduler that were read give no statement for `RunTask`: the role has those that the Amazon ECS Developer Guide gives the role of a rule of EventBridge that starts a task ("Amazon ECS EventBridge IAM Role"), narrowed to the task definitions, the cluster, and the roles of the context. The first apply of stg shows whether Scheduler needs more.

Each schedule runs at the time of its expression, without a flexible window, in the time zone of its job, UTC without one.
Its retry policy is set by the module: Scheduler tries again for `retry_maximum_event_age_seconds`, an hour by default, and at most `retry_maximum_attempts` times, 185 by default. A job of the way `queue` runs every few minutes to every hour and decides by the clock, so the next invocation does the work of one that came late; an invocation that is an hour late is no longer worth sending.
The trust policy of the role lets Scheduler assume it for the schedule group of the context alone, in the account of the environment (`aws:SourceAccount`, `aws:SourceArn`).
The dead-letter queue is encrypted with keys that SQS manages and keeps a message for 14 days; the module [monitoring](../monitoring/README.md) gives it an alarm on a message and one on its age.

The tests in `tests/` plan the module against a mock of the AWS provider, so `make check-all` runs them without an AWS account (`validate-terraform`).
The local environment applies this module to AWS Emulator (`infra/local/`) for the jobs of the way `queue`, and the emulator invokes each schedule at its time; `make job` puts the message of a schedule on the queue at once, without waiting for its time, and runs a job of the way `task` in its container ([Run the services locally](../../../docs/guides/run-locally.md)).

terraform-docs writes the lists of inputs, outputs, and resources below from the code. The descriptions in the code are in English, so the lists are in this English version only.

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
| [aws_iam_role.scheduler](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role) | resource |
| [aws_iam_role_policy.scheduler](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/iam_role_policy) | resource |
| [aws_scheduler_schedule.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/scheduler_schedule) | resource |
| [aws_scheduler_schedule_group.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/scheduler_schedule_group) | resource |
| [aws_sqs_queue.undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sqs_queue) | resource |
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.assume](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.scheduler](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| environment | The name of the environment, such as `stg`, which starts the names of the schedule group and of the role of Scheduler, as it starts the names of the other roles of the context. | `string` | n/a | yes |
| jobs | The jobs of the context, by name, such as `remind-organizers`: each is a schedule of EventBridge Scheduler (TPL-0036). `schedule` is an expression of `rate` or `cron`, such as `rate(5 minutes)` or `cron(0 3 * * ? *)`; `time_zone` is the time zone of a cron expression, a name of the IANA database such as `Asia/Tokyo`, and UTC without it. `way` is how the schedule starts the job. `queue`, the first way, puts a message on the queue of the context, `queue_arn`, which its consumer runs: the message is the envelope that `message.json.tftpl` writes, in which Scheduler puts the time for which the invocation was scheduled; the consumer makes the id of its fact from the job and that time (backend/internal/platform/job). `task`, the second way, starts a task of the task definition of the job, which `tasks` names. | ```map(object({ schedule = string time_zone = optional(string) way = optional(string, "queue") }))``` | n/a | yes |
| name | The name of the context, such as `reservation`. The schedule group of its jobs is `<environment>-<name>`, its dead-letter queue is `<name>-jobs-undelivered`, and the role with which Scheduler sends is `<environment>-<name>-scheduler`. | `string` | n/a | yes |
| queue\_arn | The ARN of the queue of the context, from which its consumer reads its events: the target of the schedule of each job of the way queue, and the one queue on which the role of Scheduler may send beside the dead-letter queue of the schedules. Null for a context without such a job. | `string` | `null` | no |
| retry\_maximum\_attempts | How often, at most, Scheduler tries again to hand an invocation to the queue, or to start the task of a job, from 0 to 185: it stops at this number or at `retry_maximum_event_age_seconds`, whichever comes first. The default is the most that Scheduler allows, so that the age ends the tries, and a fault of SQS that lasts minutes does not use up the attempts first. | `number` | `185` | no |
| retry\_maximum\_event\_age\_seconds | For how long, in seconds, Scheduler tries again to hand an invocation to the queue, or to start the task of a job, before it keeps the invocation in the dead-letter queue: from 60 to 86400. The default is an hour. A job of this way runs every few minutes to every hour, and decides by the clock what to do, so a later invocation does the work of one that came late; an invocation that is an hour late is no longer worth sending, while one that SQS refused for a fault of minutes still arrives. The API reference of RetryPolicy of Scheduler gives the ranges and no default, so the module sets the policy itself (TPL-0036). | `number` | `3600` | no |
| tasks | Where the jobs of the way task run, and null for a context without such a job. `cluster_arn` is the cluster of the environment, the target of their schedules, on which the role of Scheduler may start a task, and on no other. `task_definitions` holds the task definition of each such job, by the name of the job: `arn`, with its revision, which the schedule starts, and `family`, every revision of which the role may start. `subnet_ids` and `security_group_ids` are the private subnets and the security groups of a task, those of the services of the context; a task gets no public address. `role_arns` are the execution role and the role of the tasks of the context, which the role of Scheduler passes to ECS, and no other role. | ```object({ cluster_arn = string task_definitions = map(object({ arn = string family = string })) subnet_ids = list(string) security_group_ids = list(string) role_arns = list(string) })``` | `null` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| role\_arn | The ARN of the role with which Scheduler sends the invocations of the jobs, and starts their tasks. |
| role\_statements | The statements of the policy of the role with which Scheduler acts, with their conditions: `sqs:SendMessage` on the queue of the context for the jobs of the way queue; `ecs:RunTask` on the task definitions of the jobs of the way task on the cluster, `ecs:TagResource` on the tasks that it starts, and `iam:PassRole` on the roles of those tasks, for ECS; and `sqs:SendMessage` on the dead-letter queue of the schedules. The tests of infra/modules/context-service read it. |
| schedule\_group\_name | The name of the schedule group that holds the schedule of each job of the context: `<environment>-<name>`. |
| schedule\_names | The name of the schedule of each job, by the name of the job: the name of the job, in the schedule group of the context. |
| schedules | The schedule of each job, by the name of the job, as the module gives it to Scheduler: its expression and time zone, its target and role, its retry policy, and its dead-letter queue, and for a job of the way task the task that it starts: its task definition, launch type, subnets, security groups, and whether it gets a public address. The tests of infra/modules/context-service read it, and a person reads it in a plan. |
| undelivered\_queue\_arn | The ARN of the dead-letter queue of the schedules. |
| undelivered\_queue\_name | The name of the dead-letter queue of the schedules, `<name>-jobs-undelivered`, which holds the invocations that Scheduler could not hand to the queue of the context: an alarm watches it (infra/modules/monitoring). |
<!-- END_TF_DOCS -->
