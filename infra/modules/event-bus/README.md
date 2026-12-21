# event-bus

The EventBridge event bus that carries the integration events of every bounded context (TPL-0013).
A publishing context puts its events on the bus through the relay of its outbox.
Each consuming context adds a rule of its own with the module [event-subscription](../event-subscription/README.md), so the publisher does not know its consumers.

With `archive_retention_days`, the module also creates the archive of the bus, of the same name, which keeps every event for that many days, so that a person can replay events to a rule (TPL-0035, [Send events again](../../../docs/guides/redeliver-events.md)).
EventBridge adds the rule `Events-Archive-<name>` to the bus for the archive, which leaves out the replayed events, so a replay archives nothing twice; the rehearsal of the alarms leaves that rule alone, because AWS manages it.
The archive is encrypted with a key that AWS owns, as the bus is. The events carry personal data, so the module refuses 0 days, which EventBridge reads as forever.
The environments in AWS take the number from `event_archive_retention_days` of their `env.hcl`; the local environment passes none and has no archive.

The tests in `tests/` plan the module against a mock of the AWS provider (`validate-terraform`).

The local environment applies this module to AWS Emulator (`infra/local/`). The environments in AWS use the same module: the module [platform](../platform/README.md) calls it (TPL-0015).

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
| [aws_cloudwatch_event_archive.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_archive) | resource |
| [aws_cloudwatch_event_bus.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_bus) | resource |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| archive\_retention\_days | For how many days the archive keeps each event of the bus, from when it arrived; null for no archive. EventBridge reads 0 as forever, which the module refuses: the events carry personal data, which the contexts keep for a limited time (TPL-0031). The environments in AWS take it from `event_archive_retention_days` of their env.hcl, which says why. The local environment has no archive: AWS Emulator keeps nothing past a restart. | `number` | `null` | no |
| name | The name of the event bus. The relay of every publishing context gets it as EVENT\_BUS\_NAME. The archive has the same name. | `string` | n/a | yes |

## Outputs

| Name | Description |
| ---- | ----------- |
| archive\_arn | The ARN of the archive of the bus, the source of a replay; null without an archive. |
| archive\_name | The name of the archive of the bus, for a replay; null without an archive. |
| arn | The ARN of the event bus. |
| name | The name of the event bus. |
<!-- END_TF_DOCS -->
