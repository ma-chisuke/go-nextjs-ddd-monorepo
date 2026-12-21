# event-subscription

The subscription of one consuming context to events on the bus (TPL-0013): an SQS queue with a dead-letter queue, and an EventBridge rule that selects events by their `source` and `type` into the queue.
Everything here belongs to the consumer, so adding a consumer changes nothing in the publisher.

The queue receives the CloudEvents envelope alone, as the publisher wrote it (the input path `$.detail`).
A message that the consumer could not handle `max_receive_count` times moves to the dead-letter queue, so it does not hold up the rest and is not lost.
Both queues keep a message for `retention_days`, counted from when it was first sent, and for 14 days at most, the longest that SQS allows. SQS counts anew for a message that a person moves back from the dead-letter queue.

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
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.deliver](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| event\_bus\_name | The name of the event bus that carries the events. | `string` | n/a | yes |
| event\_types | The types of the events to receive: the CloudEvents `type` of each event, such as `reservation.ReservationConfirmed.v1`. | `list(string)` | n/a | yes |
| max\_receive\_count | How often the queue shows a message to the consumer before it moves the message to the dead-letter queue. | `number` | `5` | no |
| name | The name of the consuming context, such as `notification`. The queue is named after it with the suffix `-events`, and its dead-letter queue with the suffix `-events-dlq`. | `string` | n/a | yes |
| retention\_days | For how many days the consumer keeps what it receives, such as the number that its AsyncAPI document declares for personal data (TPL-0031). The queue and its dead-letter queue keep a message for that long, and for 14 days at most, the longest that SQS allows. | `number` | `14` | no |
| sources | The sources of the events to receive: the CloudEvents `source` of each publishing context, such as `/contexts/reservation`. | `list(string)` | n/a | yes |
| visibility\_timeout\_seconds | How long a received message stays hidden from other receives. It must exceed the time that the consumer gives the handling of one event (25 seconds by default, in `backend/internal/platform/awsevents`), or the event comes again while it is still being handled. | `number` | `60` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| dead\_letter\_queue\_arn | The ARN of the dead-letter queue, for an alarm on messages that arrive there. |
| dead\_letter\_queue\_name | The name of the dead-letter queue, `<name>-events-dlq`, for an alarm on a message that arrives there (infra/modules/monitoring). |
| dead\_letter\_queue\_url | The URL of the dead-letter queue. |
| queue\_arn | The ARN of the queue, for the policy of the role that reads it. |
| queue\_name | The name of the queue, `<name>-events`, for an alarm on the age of its oldest message (infra/modules/monitoring). |
| queue\_url | The URL of the queue. The worker of the consuming context gets it as EVENTS\_QUEUE\_URL. |
| rule\_name | The name of the rule on the bus that selects the events into the queue, for an alarm on its failed invocations (infra/modules/monitoring). |
<!-- END_TF_DOCS -->
