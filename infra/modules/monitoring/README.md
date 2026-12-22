# monitoring

The alarms of one environment, one CloudWatch dashboard, and the SNS topic that the alarms notify (TPL-0035).
This module is the part of the monitoring that depends on where the data goes: a project that sends its metrics elsewhere replaces it, and nothing else in the repository reads it ([Alarms](../../../docs/guides/alarms.md#send-the-alarms-elsewhere)).
It owns no resource of another module: the unit `monitoring` reads the names of what each alarm watches from the outputs of the other units.

## The topic

Every alarm notifies the topic `<environment>-alarms` when it goes to `ALARM` and when it goes back to `OK`, and so do the rule of a failed deployment and the rule of the failed jobs.
The target of each rule tries again for `retry_maximum_event_age_seconds`, a day by default, and keeps what the topic still refuses in a queue of its own, `<environment>-deployment-failed-undelivered` or `<environment>-job-failed-undelivered`, which only that rule may send to, as the target of every rule keeps what it cannot deliver (TPL-0035).
The key `subscribers` of `env.hcl` names who receives the notifications; an empty list leaves the topic without a subscriber.

The topic is encrypted with a customer managed key of AWS KMS, which rotates.
An AWS service publishes to an encrypted topic only with such a key, whose policy lets the service use it (Amazon SNS, "Enable compatibility between event sources from AWS services and encrypted topics", read on 2026-12-21).
So the policy of the key lets CloudWatch and EventBridge use it, and the policy of the topic lets them publish.
CloudWatch may do both only for an alarm of the account whose name starts with the environment, and EventBridge may publish only for the rule of a failed deployment and the rule of the failed jobs.
SNS does not support a condition on the source for EventBridge in the policy of the key, so that statement has none.

## The alarms

| Alarm | What it watches | Fires when | Without data |
|---|---|---|---|
| `<env>-deployment-failed`, a rule of EventBridge | The event `SERVICE_DEPLOYMENT_FAILED` of ECS, for the services of the cluster | The circuit breaker of a service stops a deployment and rolls it back | Not applicable |
| `<env>-job-failed`, a rule of EventBridge, only with a job of the way `task` (`jobs`, TPL-0036) | The task state changes of ECS on the cluster, for the families of the task definitions of those jobs; `job-failed.json` says which stopped task failed | A task of such a job stopped with `TaskFailedToStart`, or a container of it returned a status other than 0 | Not applicable |
| `<env>-web-server-errors` | Metric math on `HTTPCode_Target_5XX_Count`, `HTTPCode_ELB_5XX_Count`, and `RequestCount` of the load balancer, and `DesiredTaskCount` of the service of the web tasks | More than `server_errors_percent` of the requests got a 5xx, in each of five minutes, while the service wants a task | Not breaching: no request is no error |
| `<env>-web-unhealthy-targets` | `UnHealthyHostCount` of the target group, the minimum of the nodes | A target is unhealthy for five minutes | Not breaching: reported only while targets are registered |
| `<env>-service-<service>-tasks` | `DesiredTaskCount - RunningTaskCount` of Container Insights | The service runs fewer tasks than it wants for `missing_tasks_minutes` | Breaching: Container Insights reports both counts while the service exists |
| `<env>-queue-<queue>-age` | `ApproximateAgeOfOldestMessage` of the queue of a consumer; with `tasks_stop_outside_working_hours`, not of a queue to which a job sends | The oldest message is older than `queue_age_seconds` for five minutes | Not breaching: reported only while the queue holds a message |
| `<env>-queue-<queue>-dlq-messages` | `ApproximateNumberOfMessagesVisible` of the dead-letter queue | A message waits there | Not breaching: an idle queue reports nothing |
| `<env>-queue-<queue>-dlq-age` | `ApproximateAgeOfOldestMessage` of the dead-letter queue, from when the message moved there | A message has waited there for `dead_letter_age_seconds` | Not breaching: reported only while the queue holds a message |
| `<env>-queue-<queue>-undelivered-messages` | `ApproximateNumberOfMessagesVisible` of the dead-letter queue of the target of a rule: `<context>-events-undelivered` of each subscription, `<env>-deployment-failed-undelivered`, and `<env>-job-failed-undelivered` | A message waits there | Not breaching: an idle queue reports nothing |
| `<env>-queue-<queue>-undelivered-age` | `ApproximateAgeOfOldestMessage` of the same queue, from when the message arrived there | A message has waited there for `dead_letter_age_seconds` | Not breaching: reported only while the queue holds a message |
| `<env>-queue-<context>-jobs-undelivered-messages` | `ApproximateNumberOfMessagesVisible` of the dead-letter queue of the schedules of the jobs of a context (`jobs`, TPL-0036) | A message waits there: Scheduler could not hand an invocation to the queue of the context | Not breaching: an idle queue reports nothing |
| `<env>-queue-<context>-jobs-undelivered-age` | `ApproximateAgeOfOldestMessage` of the same queue | A message has waited there for `dead_letter_age_seconds` | Not breaching: reported only while the queue holds a message |
| `<env>-rule-<rule>-lost-events` | `InvocationsFailedToBeSentToDlq` of the rule of each subscription, under the dimensions of the bus and of the rule and under that of the rule alone, added, and of the rule of a failed deployment and that of the failed jobs | An event reached neither the target nor its dead-letter queue, in five minutes | Not breaching: sent only when it is not zero |
| `<env>-outbox-<relay>-age`, PromQL | `max(...)` of the gauge `outbox.oldest_event.age` of the relay | The oldest event in the outbox is older than `outbox_age_seconds` for five minutes | Not applicable |
| `<env>-outbox-<relay>-silent`, PromQL | `absent(...)` of the same gauge | The relay reports nothing for `outbox_silent_seconds` | Not applicable |
| `<env>-database-<n>-cpu` | `CPUUtilization` of the instance | Above `database_cpu_percent` for five minutes | Not breaching: a paused instance reports 0 |
| `<env>-database-<n>-connections` | `DatabaseConnections` of the instance | Above `database_connections` for five minutes | Not breaching: a paused instance has no connection |
| `<env>-database-<n>-capacity`, Serverless v2 alone | `ACUUtilization` of the instance | Above `database_capacity_percent` for fifteen minutes | Not breaching: a paused instance reports 0 |

No alarm watches `FailedInvocations` of a rule: an event that a rule fails to deliver ends in the dead-letter queue of the target, where the alarm on a message tells of it with the event at hand, or in no queue. `InvocationsFailedToBeSentToDlq` counts the events that no queue holds, which only the archive of the bus can give back ([Alarms](../../../docs/guides/alarms.md#events-that-a-rule-lost)).

The alarm on the tasks reads Container Insights, which the module [platform](../platform/README.md) turns on by default: with `container_insights = "disabled"`, it fires for every service.

The description of each alarm says what a person does next, with the heading of [the guide](../../../docs/guides/alarms.md) that explains the alarm.
The thresholds are in one input, `thresholds`, and the description of the input gives the reason of each default.
Every default is a guess until an environment has run under its load.

A PromQL alarm holds its threshold in its query, and every series that the query returns breaches.
A series that stops arriving does not breach, so each relay has a second alarm on `absent(...)`.
Missing data does not apply to PromQL alarms.

## Working hours

TPL-0034 lets an environment run no task outside its working hours.
The alarm on the tasks of a service follows the hours by itself: a service that wants no task runs as many as it wants.
So do the unhealthy targets, which a target group without a task does not report, and the age of an outbox, which a relay that does not run does not report.
The share of 5xx of the site would not: without a target, the load balancer answers every request with 503.
So the share counts for nothing while the service of the web tasks wants no task, by `DesiredTaskCount` of Container Insights, and counts as before in a minute for which Container Insights reports no count.
The absence of a relay cannot tell a relay that the schedule stopped from one that stopped reporting: with `tasks_stop_outside_working_hours = true`, the module leaves those alarms out.
Nor can the age of a queue to which a job sends (TPL-0036): its schedule puts an invocation there all night, while the worker that consumes it runs no task, so the oldest message is hours old every morning. With the same input, the module leaves out the alarm on the age of such a queue; its dead-letter queue, and the dead-letter queue of the schedules, keep their alarms.
The unit sets the input from `working_hours` of `env.hcl`: true in stg, false in prd.

## The dashboard

The dashboard `<environment>` shows the state of every alarm, the requests and the 5xx of the site, the running and the wanted tasks of each service, the queues of the contexts and both of their dead-letter queues, the dead-letter queue of the schedules of each context with jobs, the age of each outbox, the CPU, the capacity, and the connections of the database, and the duration of the requests of each service.
The outboxes and the durations are widgets of the type `chart`, which run PromQL on the metrics that arrive over OTLP.

## Tests

The tests in `tests/` plan the module against a mock of the AWS provider, so `make check-all` runs them without an AWS account (`validate-terraform`).
They check that every alarm notifies the topic on `ALARM` and on `OK`, that both policies let the alarms and the rule publish, that each service, queue, dead-letter queue, rule, relay, and instance has its alarm, that the dead-letter queue of the schedules of a context with jobs has its two alarms, that the age of the queue of such a context has none while the tasks stop outside the working hours, that the target of the rule of a failed deployment has its retry policy and its dead-letter queue, which only that rule may send to, that the rule of the failed jobs selects the stopped tasks of the families of the jobs of the way `task` on the cluster, with a target, a dead-letter queue, and alarms like those of the other rule, and that an environment without such a job has no such rule, and that an environment without subscribers is valid.
A test of `backend/internal/platform/job` tries the pattern of `job-failed.json` on AWS Emulator: it selects a task of a job that returned a status other than 0 and one that could not start its container, and leaves out a task that ended with 0, one that still runs, another family, and another cluster. Which container of a task returned the status the pattern cannot tell, so a collector that ends with a status other than 0 after a job that worked sends the task too.
The rehearsal checks what stg applies to AWS Emulator: that each service, dead-letter queue, and rule has an alarm, that the target of every rule has a retry policy and a dead-letter queue that EventBridge may send to, that every schedule of a job has a retry policy and a dead-letter queue with an alarm, that a schedule that starts a task of ECS has a rule of the default bus that sends the task state changes of ECS to the topic, that every alarm notifies the topic, that the topic is encrypted, and that both policies let CloudWatch and EventBridge in (`rehearse/alarms`, [Deploy](../../../docs/guides/deploy.md#without-an-aws-account)).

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
| [aws_cloudwatch_dashboard.this](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_dashboard) | resource |
| [aws_cloudwatch_event_rule.deployment_failed](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_rule) | resource |
| [aws_cloudwatch_event_rule.job_failed](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_rule) | resource |
| [aws_cloudwatch_event_target.deployment_failed](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_target) | resource |
| [aws_cloudwatch_event_target.job_failed](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_event_target) | resource |
| [aws_cloudwatch_metric_alarm.math](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_metric_alarm) | resource |
| [aws_cloudwatch_metric_alarm.metric](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_metric_alarm) | resource |
| [aws_cloudwatch_metric_alarm.promql](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/cloudwatch_metric_alarm) | resource |
| [aws_kms_alias.alarms](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/kms_alias) | resource |
| [aws_kms_key.alarms](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/kms_key) | resource |
| [aws_sns_topic.alarms](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sns_topic) | resource |
| [aws_sns_topic_policy.alarms](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sns_topic_policy) | resource |
| [aws_sns_topic_subscription.subscribers](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sns_topic_subscription) | resource |
| [aws_sqs_queue.deployment_failed_undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sqs_queue) | resource |
| [aws_sqs_queue.job_failed_undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/resources/sqs_queue) | resource |
| [aws_caller_identity.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/caller_identity) | data source |
| [aws_iam_policy_document.deployment_failed_undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.job_failed_undelivered](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.key](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_iam_policy_document.topic](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/iam_policy_document) | data source |
| [aws_partition.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/partition) | data source |
| [aws_region.current](https://registry.terraform.io/providers/hashicorp/aws/latest/docs/data-sources/region) | data source |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| cluster\_name | The name of the ECS cluster of the environment (infra/modules/platform). The rule of a failed deployment selects the services of this cluster, and the alarms on the tasks name it. | `string` | n/a | yes |
| database | The instances of the database (infra/modules/database), by their identifiers, and whether they are Aurora Serverless v2. Each instance gets an alarm on its CPU and one on its connections, and an instance of Serverless v2 one on how close it is to the maximum capacity. | ```object({ instance_identifiers = list(string) serverless = bool })``` | n/a | yes |
| environment | The name of the environment, such as `stg`. The name of every alarm starts with it and a hyphen, and the policies of the topic and of its key let the alarms of these names alone publish. | `string` | n/a | yes |
| event\_bus\_name | The name of the event bus of the contexts, on which the rules of `subscriptions` are. | `string` | n/a | yes |
| jobs | The jobs of each context, by context (output `jobs` of infra/modules/context-service, TPL-0036): the dead-letter queue of their schedules, the queue to which the jobs of the way queue send, null without such a job, and their schedule group, by name, and the families of the task definitions of the jobs of the way task. The dead-letter queue gets an alarm on a message in it and one on its age, as the dead-letter queues of a subscription do. With `tasks_stop_outside_working_hours`, the queue to which the jobs send gets no alarm on the age of its oldest message: the schedule puts an invocation on it all night, while its worker runs no task, so the alarm would fire every evening. The families of the jobs of the way task make the rule of the failed jobs, `<environment>-job-failed`, which sends each of their tasks that stopped with a status other than 0, or could not start its container, to the topic; an environment without such a job has no rule. | ```map(object({ undelivered_queue_name = string queue_name = optional(string) schedule_group_name = string task_families = optional(list(string), []) }))``` | `{}` | no |
| load\_balancer | The load balancer of the site and the target group of the web tasks (infra/modules/web), by the last part of each ARN, which CloudWatch uses as the dimensions `LoadBalancer` and `TargetGroup`, and the ECS service of the web tasks by its name: the alarm on the 5xx of the site counts none while that service wants no task. | ```object({ arn_suffix = string target_group_arn_suffix = string service_name = string })``` | n/a | yes |
| relays | The names of the services that relay an outbox to the bus (output `relays` of infra/modules/context-service), such as `reservation-relay`. Each reports the gauge `outbox.oldest_event.age` over OTLP under that name as `@resource.service.name`, and gets a PromQL alarm on its value and one on its absence. | `list(string)` | `[]` | no |
| retry\_maximum\_attempts | How often, at most, EventBridge tries again to deliver a notification of a failed deployment to the topic, from 0 to 185. The default is the most that EventBridge allows, with an exponential back-off and jitter, so that `retry_maximum_event_age_seconds` ends the tries. An error that no retry cures, such as a policy that refuses EventBridge, skips the retries. | `number` | `185` | no |
| retry\_maximum\_event\_age\_seconds | For how long, in seconds, EventBridge tries again to deliver a notification of a failed deployment to the topic before it keeps the notification in the queue `<environment>-deployment-failed-undelivered`: from 60 to 86400. The default is a day, what EventBridge does for a target without a policy: a notification that arrives late still tells of the failure, while one in the queue reaches a person only through the alarm on the queue, which notifies the same topic. | `number` | `86400` | no |
| services | The names of every ECS service of the cluster: the service of web, and those of each context. Each gets an alarm on fewer running tasks than it wants. | `list(string)` | n/a | yes |
| subscribers | Who receives the notifications of the topic: a protocol of Amazon SNS and an endpoint each, such as `{ protocol = "email", endpoint = "team@example.com" }`. The env.hcl of each environment names them. An empty list is valid: the topic and the alarms exist, and nobody is told. A subscription by email or HTTP waits until its endpoint confirms it, from the message that SNS sends it; Terraform cannot confirm it, and cannot delete it while it waits. A subscriber that receives through another service of AWS, such as an SQS queue or a Lambda function, may need a permission of that service, which this module does not grant. | ```list(object({ protocol = string endpoint = string }))``` | `[]` | no |
| subscriptions | The subscription of each context that consumes events, by context (output `subscription` of infra/modules/context-service): its queue, its dead-letter queue, the queue of the events that the bus could not deliver, and its rule on the bus, by name. Each queue gets an alarm on the age of its oldest message, both dead-letter queues one on a message in them and one on its age, and each rule one on the events that it could neither deliver nor keep. | ```map(object({ queue_name = string dead_letter_queue_name = string undelivered_queue_name = string rule_name = string }))``` | `{}` | no |
| tasks\_stop\_outside\_working\_hours | Whether the services of the environment run no task outside its working hours (TPL-0034): the unit sets it from `working_hours` of env.hcl. When true, the module leaves out the alarms on a relay that reports nothing, which cannot tell a relay that the schedule stopped from one that stopped reporting, and the alarm on the age of the queue to which a job sends (`jobs`), which cannot tell the invocations of a night from a worker that stopped receiving. The other alarms follow the hours by themselves: a service that wants no task runs as many as it wants, the 5xx of the site count for nothing while the service of the web tasks wants none, a target group without a task reports no unhealthy target, and a relay that does not run reports no age. | `bool` | `false` | no |
| thresholds | When each alarm fires. Every default is a guess until an environment has run under its load: change one after the metric has shown what is normal (docs/guides/alarms.md). - `server_errors_percent` (5): the share of the requests of the site, in percent, answered with a 5xx by the load balancer or the web server, in each of five minutes in a row. A deployment or a database that resumes makes the odd 5xx and stays below; a broken page that most visits load goes above. A minute without requests counts as below, so a site with few visits needs errors in five minutes in a row. - `unhealthy_targets` (0): how many web tasks fail the health check of the load balancer, seen from every node of it, for five minutes in a row. A task that starts passes the check within a minute (two checks ten seconds apart); one that fails it for five minutes does not start, or hangs. - `missing_tasks_minutes` (10): for how many minutes a service runs fewer tasks than it wants before the alarm fires, a multiple of 5. A task of Fargate takes one to three minutes to pull its image, start, and pass its check; a deployment or the replacement of a stopped task stays within 10. - `queue_age_seconds` (900): the age of the oldest message in the queue of a consumer, for five minutes in a row. The worker handles an event within seconds, and an event that fails comes again up to five times, a visibility timeout (60 seconds by default) apart, before it moves to the dead-letter queue; one that waits 15 minutes is not being received. - `dead_letter_messages` (0): how many messages wait in a dead-letter queue, that of a consumer or that of the target of a rule. Any message there is an event that its consumer gave up on, or one that the bus could not deliver, and a person decides what becomes of it. - `dead_letter_age_seconds` (86400): for how long a message waits in a dead-letter queue, counted from when it arrived there, before a second notification. The alarm on a message there notifies once; this one notifies again a day later, while the message is still there to read. SQS deletes it when the retention of the queue runs out, which for the dead-letter queue of a consumer counts from the first send. - `lost_events` (0): how many events a rule could neither deliver to its target nor keep in the dead-letter queue of the target, in five minutes (`InvocationsFailedToBeSentToDlq`). Each is lost to its consumer, and the archive of the bus is the one place that still holds it. - `outbox_age_seconds` (300): the age of the oldest event that waits in an outbox, for five minutes in a row. The relay publishes an event within seconds of its commit; one that waits five minutes means that the bus refuses the events, or that an event holds up its aggregate (TPL-0031). - `outbox_silent_seconds` (600): for how long a relay may report no age before the alarm fires, beyond the time for which PromQL still sees the last sample (five minutes in Prometheus). A deployment or the replacement of the task of a relay takes a few minutes; ten more is a relay that is gone, or one that cannot query its outbox. - `database_cpu_percent` (90): the CPU of an instance of the database, for five minutes in a row, which AWS recommends for Aurora (Recommended alarms, read on 2026-12-21). A paused instance reports 0. - `database_connections` (350): the connections to an instance, for five minutes in a row. AWS recommends 90 % of the maximum of the instance. Aurora PostgreSQL allows 189 connections at a maximum of 1 ACU and 823 at 4 (Performance and scaling for Aurora Serverless v2, read on 2026-12-21), so about 400 at the 2 ACU of stg, and about 1,800 on the db.r8g.large of prd. A process opens 4 connections at most to each of its one or two pools, so 350 is a leak, or far more tasks than planned, long before the limit; raise it with the capacity. - `database_capacity_percent` (90): how close an instance of Aurora Serverless v2 is to the maximum capacity of the cluster (`ACUUtilization`), for fifteen minutes in a row. AWS advises to keep it below 100; an instance that stays near the maximum needs a higher maximum, or a reader. | ```object({ server_errors_percent = optional(number, 5) unhealthy_targets = optional(number, 0) missing_tasks_minutes = optional(number, 10) queue_age_seconds = optional(number, 900) dead_letter_messages = optional(number, 0) dead_letter_age_seconds = optional(number, 86400) lost_events = optional(number, 0) outbox_age_seconds = optional(number, 300) outbox_silent_seconds = optional(number, 600) database_cpu_percent = optional(number, 90) database_connections = optional(number, 350) database_capacity_percent = optional(number, 90) })``` | `{}` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| alarm\_names | The names of every alarm of the environment, each starting with the environment. |
| dashboard\_name | The name of the dashboard of the environment in CloudWatch: the name of the environment. |
| topic\_arn | The ARN of the SNS topic that every alarm, the rule of a failed deployment, and the rule of the failed jobs notify, on ALARM and on OK. Subscribe to it in env.hcl; another notification, such as a chat or a pager, subscribes here too (docs/guides/alarms.md). |
<!-- END_TF_DOCS -->
