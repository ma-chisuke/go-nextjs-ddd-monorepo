# job-schedules

The schedules of the jobs of one context that run through its queue: the first way of TPL-0036.
Amazon EventBridge Scheduler holds a schedule for each job in a schedule group named after the environment and the context, and at each invocation puts a message straight on the queue from which the consumer of the context reads its events, not through the event bus.
The module [context-service](../context-service/README.md) calls it for the jobs of the way `queue` in its input `jobs`.

| Resource | What it is |
|---|---|
| The schedule group `<environment>-<name>` | The schedules of the context, one for each job, named after the job |
| The queue `<name>-jobs-undelivered` | An invocation that Scheduler could not hand to the queue of the context, after the retries of its policy, with the error as attributes of the message |
| The role `<environment>-<name>-scheduler` | What Scheduler assumes to send: `sqs:SendMessage` on the queue of the context and on `<name>-jobs-undelivered`, and nothing else |

The message of a job is the envelope of an event that `message.json.tftpl` writes: its `type` is `<context>.job.<job>`, and Scheduler fills in its `time` with the time for which the invocation was scheduled (`<aws.scheduler.scheduled-time>`).
The consumer makes the id of the fact of the invocation, and the other members of the envelope, from the job and that time (`backend/internal/platform/job`), so its inbox drops a second delivery of one invocation.

Each schedule runs at the time of its expression, without a flexible window, in the time zone of its job, UTC without one.
Its retry policy is set by the module: Scheduler tries again for `retry_maximum_event_age_seconds`, an hour by default, and at most `retry_maximum_attempts` times, 185 by default. A job of this way runs every few minutes to every hour and decides by the clock, so the next invocation does the work of one that came late; an invocation that is an hour late is no longer worth sending.
The trust policy of the role lets Scheduler assume it for the schedule group of the context alone, in the account of the environment (`aws:SourceAccount`, `aws:SourceArn`).
The dead-letter queue is encrypted with keys that SQS manages and keeps a message for 14 days; the module [monitoring](../monitoring/README.md) gives it an alarm on a message and one on its age.

A run that fails is a message that the consumer fails on: SQS delivers it again, and then moves it to the dead-letter queue of the context (`<name>-events-dlq`), which has its alarm already.

The tests in `tests/` plan the module against a mock of the AWS provider, so `make check-all` runs them without an AWS account (`validate-terraform`).
The local environment applies this module to AWS Emulator (`infra/local/`), which invokes each schedule at its time; `make job` puts the message of a schedule on the queue at once, without waiting for its time ([Run the services locally](../../../docs/guides/run-locally.md)).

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
| jobs | The jobs of the first way of TPL-0036, by name, such as `remind-organizers`: each is a schedule of EventBridge Scheduler that puts a message on the queue of the context, which its consumer runs. `schedule` is an expression of `rate` or `cron`, such as `rate(5 minutes)` or `cron(0 3 * * ? *)`; `time_zone` is the time zone of a cron expression, a name of the IANA database such as `Asia/Tokyo`, and UTC without it. The message is the envelope that `message.json.tftpl` writes, in which Scheduler puts the time for which the invocation was scheduled; the consumer makes the id of its fact from the job and that time (backend/internal/platform/job). | ```map(object({ schedule = string time_zone = optional(string) }))``` | n/a | yes |
| name | The name of the context, such as `reservation`. The schedule group of its jobs is `<environment>-<name>`, its dead-letter queue is `<name>-jobs-undelivered`, and the role with which Scheduler sends is `<environment>-<name>-scheduler`. | `string` | n/a | yes |
| queue\_arn | The ARN of the queue of the context, from which its consumer reads its events: the target of every schedule, and the one queue on which the role of Scheduler may send beside the dead-letter queue of the schedules. | `string` | n/a | yes |
| retry\_maximum\_attempts | How often, at most, Scheduler tries again to hand an invocation to the queue, from 0 to 185: it stops at this number or at `retry_maximum_event_age_seconds`, whichever comes first. The default is the most that Scheduler allows, so that the age ends the tries, and a fault of SQS that lasts minutes does not use up the attempts first. | `number` | `185` | no |
| retry\_maximum\_event\_age\_seconds | For how long, in seconds, Scheduler tries again to hand an invocation to the queue before it keeps the invocation in the dead-letter queue: from 60 to 86400. The default is an hour. A job of this way runs every few minutes to every hour, and decides by the clock what to do, so a later invocation does the work of one that came late; an invocation that is an hour late is no longer worth sending, while one that SQS refused for a fault of minutes still arrives. The API reference of RetryPolicy of Scheduler gives the ranges and no default, so the module sets the policy itself (TPL-0036). | `number` | `3600` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| role\_arn | The ARN of the role with which Scheduler sends the invocations of the jobs. |
| role\_statements | The statements of the policy of the role with which Scheduler sends: `sqs:SendMessage` on the queue of the context, and on the dead-letter queue of the schedules. The tests of infra/modules/context-service read it. |
| schedule\_group\_name | The name of the schedule group that holds the schedule of each job of the context: `<environment>-<name>`. |
| schedule\_names | The name of the schedule of each job, by the name of the job: the name of the job, in the schedule group of the context. |
| schedules | The schedule of each job, by the name of the job, as the module gives it to Scheduler: its expression and time zone, its target and role, its retry policy, and its dead-letter queue. The tests of infra/modules/context-service read it, and a person reads it in a plan. |
| undelivered\_queue\_arn | The ARN of the dead-letter queue of the schedules. |
| undelivered\_queue\_name | The name of the dead-letter queue of the schedules, `<name>-jobs-undelivered`, which holds the invocations that Scheduler could not hand to the queue of the context: an alarm watches it (infra/modules/monitoring). |
<!-- END_TF_DOCS -->
