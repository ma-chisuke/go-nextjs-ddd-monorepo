# event-subscription

The subscription of one consuming context to events on the bus (TPL-0013): an SQS queue with a dead-letter queue, and an EventBridge rule that selects events by their `source` and `type` into the queue, whose target keeps what it cannot deliver in a second dead-letter queue (TPL-0035).
Everything here belongs to the consumer, so adding a consumer changes nothing in the publisher.

| Queue | What it holds |
|---|---|
| `<name>-events` | The events of the subscription, for the worker of the context |
| `<name>-events-dlq` | An event that the consumer could not handle `max_receive_count` times: SQS moves it there, so that it does not hold up the rest and is not lost |
| `<name>-events-undelivered` | An event that the bus could not deliver to the queue: EventBridge sends it there after the retries of the target, or at once for an error that no retry cures, such as a policy of the queue that refuses the rule, with the error as attributes of the message |

The queue receives the CloudEvents envelope alone, as the publisher wrote it (the input path `$.detail`).
The target of the rule tries again for `retry_maximum_event_age_seconds`, a day by default, and at most `retry_maximum_attempts` times, 185 by default: the policy that EventBridge applies to a target without one, spelled out.
The policy of each queue lets EventBridge send to it for the rule of the subscription alone, and every queue is encrypted with keys that SQS manages.
Every queue keeps a message for `retention_days`, and for 14 days at most, the longest that SQS allows. The queue and its dead-letter queue count from when the event was first sent, the queue of the undelivered events from when it arrived there. SQS counts anew for a message that a person moves back from a dead-letter queue. [Send events again](../../../docs/guides/redeliver-events.md) reads and sends back the messages of both dead-letter queues.

The tests in `tests/` plan the module against a mock of the AWS provider, so `make check-all` runs them without an AWS account (`validate-terraform`).

The local environment applies this module to AWS Emulator (`infra/local/`). The environments in AWS use the same module: the module [context-service](../context-service/README.md) calls it for a context that consumes events (TPL-0015).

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
| [aws_cloudwatch_event_rule.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_rule) | resource |
| [aws_cloudwatch_event_target.queue](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_target) | resource |
| [aws_sqs_queue.dead_letter](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sqs_queue) | resource |
| [aws_sqs_queue.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sqs_queue) | resource |
| [aws_sqs_queue.undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sqs_queue) | resource |
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.deliver](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| event\_bus\_name | The name of the event bus that carries the events. | `string` | n/a | yes |
| event\_types | The types of the events to receive: the CloudEvents `type` of each event, such as `reservation.ReservationConfirmed.v1`. | `list(string)` | n/a | yes |
| max\_receive\_count | How often the queue shows a message to the consumer before it moves the message to the dead-letter queue. | `number` | `5` | no |
| name | The name of the consuming context, such as `notification`. The queue is named after it with the suffix `-events`, its dead-letter queue with the suffix `-events-dlq`, and the queue of the events that the bus could not deliver with the suffix `-events-undelivered`. | `string` | n/a | yes |
| retention\_days | For how many days the consumer keeps what it receives, such as the number that its AsyncAPI document declares for personal data (TPL-0031). The queue and both dead-letter queues keep a message for that long, and for 14 days at most, the longest that SQS allows. | `number` | `14` | no |
| retry\_maximum\_attempts | How often, at most, the bus tries again to deliver an event to the queue, from 0 to 185: it stops at this number or at `retry_maximum_event_age_seconds`, whichever comes first. The default is the most that EventBridge allows. With the default age, the policy is the one that EventBridge applies to a target that names none: tries for a day, 185 at most, with an exponential back-off and jitter (EventBridge, "How EventBridge retries delivering events", read on 2026-12-21). It is spelled out, so that a change of the defaults of AWS changes nothing here. | `number` | `185` | no |
| retry\_maximum\_event\_age\_seconds | For how long, in seconds, the bus tries again to deliver an event to the queue before it gives up and keeps the event in the queue of the undelivered events: from 60 to 86400. The default is the longest that EventBridge allows, a day. The errors that a retry cures are those of SQS itself, such as throttling or a fault of the service, and the queue of the undelivered events is in SQS too, so a shorter time would give up during an outage in which that queue refuses the event as well. An error that no retry cures, such as a policy of the queue that refuses the rule, or a queue that is gone, skips the retries, and the event goes to that queue at once. | `number` | `86400` | no |
| sources | The sources of the events to receive: the CloudEvents `source` of each publishing context, such as `/contexts/reservation`. | `list(string)` | n/a | yes |
| visibility\_timeout\_seconds | How long a received message stays hidden from other receives. It must exceed the time that the consumer gives the handling of one event (25 seconds by default, in `backend/internal/platform/awsevents`), or the event comes again while it is still being handled. | `number` | `60` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| dead\_letter\_queue\_arn | The ARN of the dead-letter queue, for an alarm on messages that arrive there. |
| dead\_letter\_queue\_name | The name of the dead-letter queue, `<name>-events-dlq`, for an alarm on an event that the consumer gave up on (infra/modules/monitoring). |
| dead\_letter\_queue\_url | The URL of the dead-letter queue, which holds the events that the consumer gave up on. |
| queue\_arn | The ARN of the queue, for the policy of the role that reads it. |
| queue\_name | The name of the queue, `<name>-events`, for an alarm on the age of its oldest message (infra/modules/monitoring). |
| queue\_url | The URL of the queue. The worker of the consuming context gets it as EVENTS\_QUEUE\_URL. |
| rule\_name | The name of the rule on the bus that selects the events into the queue, for an alarm on the events that it could neither deliver nor keep (infra/modules/monitoring). |
| undelivered\_queue\_arn | The ARN of the queue of the events that the bus could not deliver to the queue. |
| undelivered\_queue\_name | The name of the queue of the events that the bus could not deliver to the queue, `<name>-events-undelivered`, for an alarm on an event that arrives there (infra/modules/monitoring). |
| undelivered\_queue\_url | The URL of the queue of the events that the bus could not deliver to the queue: the dead-letter queue of the target of the rule. |
<!-- END_TF_DOCS -->
