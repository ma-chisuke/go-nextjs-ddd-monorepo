# Alarms

The module [monitoring](../../infra/modules/monitoring/README.md) creates the alarms of an environment, one dashboard, and the topic that the alarms notify (TPL-0035).
The description of each alarm says what a person does next, and ends with a heading of this guide: under it, what the alarm means, where to look first, and what usually causes it.
Every threshold is a guess until an environment has run under its load: [Tune a threshold](#tune-a-threshold) changes one.

## Receive the notifications

Every alarm notifies the topic `<environment>-alarms` when it goes to `ALARM` and when it goes back to `OK`, and so do the rule of a failed deployment and the rule of a failed job.
A notification of one of those rules that the topic refuses waits in the queue `<environment>-deployment-failed-undelivered` or `<environment>-job-failed-undelivered`, whose alarms notify the same topic ([A message in the queue of the undelivered events](#a-message-in-the-queue-of-the-undelivered-events)).
`alarm_subscribers` of `infra/live/<environment>/env.hcl` names who receives them: a protocol of Amazon SNS and an endpoint each.
Both environments start with an empty list, so the alarms and the dashboard exist and nobody is told.

```hcl
alarm_subscribers = [{ protocol = "email", endpoint = "team@example.com" }]
```

1. Add a subscriber to the `env.hcl` of the environment, and deploy.
2. SNS sends a mail to the address, and the subscription waits until someone opens its link. Until then, SNS sends that address nothing else; `aws sns list-subscriptions-by-topic` shows it as `PendingConfirmation`.
3. Fire one alarm on purpose to see a notification arrive ([Deploy](deploy.md#what-the-first-apply-must-confirm) shows how).

Name an address that a team reads, not that of one person: the list is part of the repository.
A notification of an alarm is the JSON of the alarm, with its name, its description, and the reason of the change. A PromQL alarm notifies for each series that breaches and gives no reason. The rule of a failed deployment sends its own JSON: the service, the reason that ECS gave, the time, and what to do next. The rule of a failed job sends the task, its task definition, the code and the reason that ECS gave, the time, and what to do next.

The template has one topic, and no severity, paging, or chat.
To page someone for some alarms, add a second topic to the module, with its own subscribers in `env.hcl`, and give those alarms both topics in `alarm_actions`; the policies of the topic and of its key must let CloudWatch publish to the new topic too, as those of the first one do.
A chat service that takes the notifications of SNS, such as Amazon Q Developer in chat applications, subscribes to the same topic.

## The alarms

The names start with the environment, such as `stg-service-web-tasks`. Each heading below is the one that the description of the alarm names.

### A deployment failed

The rule `<environment>-deployment-failed` of the default bus sends the event `SERVICE_DEPLOYMENT_FAILED` of ECS to the topic: the circuit breaker of a service stopped a deployment, and ECS rolled the service back to the task definition that ran before.
The old version runs, and the new one does not.
The deployment fails too: its last step waits until every service is steady, and fails the job of the workflow `Deploy` when one is not, also when a service is still in progress after 15 minutes, for which ECS sends no event ([Deploy](deploy.md#the-wait-for-steady-services)).
The notification is not an alarm, so it has no state; the next run of the workflow that passes that step shows that every service is steady again.

- **Look first** at the log of the job, under the step `make deploy`. For each service that is not steady, its lines start with `infra: <service>:`, and give why, its deployments, its last events, and why its last stopped task stopped. Then look at the log group of the service, `/<environment>/<context>` or `/<environment>/web`. When no log of a job is at hand, these commands ask ECS for the same:

  ```sh
  aws ecs describe-services --cluster stg --services web --query 'services[0].events[:10]'
  aws ecs list-tasks --cluster stg --service-name web --desired-status STOPPED
  aws ecs describe-tasks --cluster stg --tasks <arn> --query 'tasks[].[stoppedReason,containers[].reason]'
  ```

- **Usual causes:** the new process stops at its start, for a variable or a secret that it reads and does not get; a web task that does not pass the health check of the load balancer; a task that cannot pull its image or read its secrets, which [Deploy](deploy.md#what-the-first-apply-must-confirm) describes under "What a refused call looks like".
- **Then** fix the cause in a pull request, or revert the change that broke the service, and let the merge deploy again. Nothing is undone by hand: the state of Terraform still holds the new task definition, so the next deployment updates the service again, to the task definition of the code that it deploys. Running the same deployment again starts the broken version once more.

In stg, the job of the workflow `Deploy` also fails when every service is steady and the smoke test after the deployment fails, under the step `make smoke-deployed`: a scenario in a browser could not do through the site what a person does, or the log did not name the sending of a mail that it caused. No notification comes for it, and prd is not deployed. [The smoke test](deploy.md#when-the-smoke-test-fails) says what to read.

### Server errors of the site

More than `server_errors_percent` of the requests to the load balancer got a 5xx, in each of five minutes in a row: from the web server (`HTTPCode_Target_5XX_Count`), or from the load balancer itself (`HTTPCode_ELB_5XX_Count`), such as a 503 with no healthy target.
The share counts nothing while the service of the web tasks wants no task (`DesiredTaskCount` of Container Insights), as outside the working hours, when the load balancer answers every request with 503 ([Outside the working hours](#outside-the-working-hours)).

- **Look first** at the widget of the requests on the dashboard, which tells the two apart. For the web server, find the lines of level `error` in `/<environment>/web`, and follow the trace of one request ([Find the trace of an id](observe.md#find-the-trace-of-an-id)). For the load balancer, look at the alarms on the tasks and the targets of web.
- **Usual causes:** an API of a context that answers with errors, which the page shows as a 5xx; a database that resumes from a pause, 15 to 30 seconds; no healthy web task.

With few visits, one error is a large share, and a minute without requests counts as below: the alarm needs errors in five minutes in a row.

### Unhealthy targets

A web task failed the health check of the load balancer (`/healthz`) for five minutes in a row, seen from every node of the load balancer.

- **Look first** at the reason that the target group gives, then at the log of web:

  ```sh
  aws elbv2 describe-target-health --target-group-arn <arn> \
    --query 'TargetHealthDescriptions[].[Target.Id,TargetHealth.State,TargetHealth.Reason,TargetHealth.Description]'
  ```

- **Usual causes:** a process that started and does not answer, or answers slowly; a task that runs out of memory or CPU.

The metric exists only while targets are registered, so a web service without a task leaves this alarm in `OK`; the alarm on its tasks watches that.

### Fewer tasks than wanted

A service ran fewer tasks than it wants (`DesiredTaskCount - RunningTaskCount` of Container Insights) for `missing_tasks_minutes`, ten by default, read in periods of five minutes.
A period without data counts as breaching: no data means that nothing reports on the service. This counts on Container Insights to report both counts, zero included, for every service of the cluster, which its documentation does not say; the first apply of stg shows it ([Deploy](deploy.md#what-the-first-apply-must-confirm)).

- **Look first** at the events of the service and at the reasons of its stopped tasks, as for [a failed deployment](#a-deployment-failed).
- **Usual causes:** a process that stops soon after its start, which ECS starts again and again; `OutOfMemoryError` in the reason of a container; a task that cannot pull its image or read its secrets.
- **Also fires** when Container Insights is off. The module `platform` turns it on by default, and the alarms need it (`container_insights` of the module).

A service that wants no task runs as many as it wants, so the alarm stays quiet when the working hours of an environment stop the tasks (TPL-0034), as long as Container Insights reports both counts as 0.

### Old messages in a queue

The oldest message in the queue of a consumer, `<context>-events`, was older than `queue_age_seconds`, 15 minutes by default, for five minutes in a row.
A message that fails comes back five times, a visibility timeout apart, and then moves to the dead-letter queue, and SQS leaves out of this metric a message that was received three times. So an old message here is one that nobody receives, not one that fails.

- **Look first** at the tasks of the service that consumes, such as `notification-worker` or `reservation-consumer`, and at its log.
- **Usual causes:** the worker runs no task; the worker cannot reach SQS; more events than the worker handles.

Outside the working hours, an event that the relay published after the end stopped the worker waits until the start, and may fire the alarm in the evening ([Outside the working hours](#outside-the-working-hours)).
In an environment with working hours, the queue of a context with a job that runs through it has no such alarm: the schedule of the job puts an invocation there all night (TPL-0036).

### A message in a dead-letter queue

Two alarms watch the dead-letter queue of a consumer, `<context>-events-dlq`. `<environment>-queue-<context>-events-dlq-messages` fires on the first message there. `<environment>-queue-<context>-events-dlq-age` fires again when a message has waited there for `dead_letter_age_seconds`, a day by default, counted from when it moved there.
The message is an event that the worker failed to handle five times. SQS deletes it when the retention of the subscription runs out, counted from when the event was first sent: `retention_days` of `infra/subscriptions/<context>.gen.json`.

- **Look first** at the log of the worker, which names the error of each attempt. Read the message without hiding it from the next reader:

  ```sh
  aws sqs receive-message --queue-url <url of the dead-letter queue> \
    --visibility-timeout 0 --attribute-names All --max-number-of-messages 10
  ```

- **Usual causes:** an event of a type that the code of the consumer does not handle, because its rule and its code disagree ([Change an event](event-changes.md)); data that breaks its contract; a refusal of a service that the worker calls, such as a mail server. In the queue of a context with jobs (TPL-0036), the message may be the invocation of a job, of the type `<context>.job.<job>`: a job that the command of the consumer does not list, which `make check` keeps from happening (rule `arch/job-list`), or a run of a job that failed five times, whose error the log of the consumer names under the name of the job.
- **Then** fix the cause, and move the messages back to the queue, where the worker handles them again; or delete them, if the event is no longer to take effect. [Send events again](redeliver-events.md#from-the-dead-letter-queue-of-a-consumer) gives the commands, and what the inbox of the consumer does with an event that it has handled already.

### A message in the queue of the undelivered events

The target of each rule keeps what it cannot deliver in a dead-letter queue of its own, beside the dead-letter queue of the consumer: `<context>-events-undelivered` for the rule of a subscription, `<environment>-deployment-failed-undelivered` for the rule of a failed deployment, and `<environment>-job-failed-undelivered` for the rule of a failed job.
`<environment>-queue-<queue>-messages` fires on the first message there, and `<environment>-queue-<queue>-age` again when a message has waited there for `dead_letter_age_seconds`.
The message is an event that never reached the queue of the consumer, or a notification that never reached the topic. EventBridge tried again for up to a day (`retry_maximum_event_age_seconds` of the module that created the rule), or not at all, for an error that no retry cures.

- **Look first** at the attributes of a message, which name the rule, the target, the error code, and its message ([Send events again](redeliver-events.md#read-why-a-message-is-there)).
- **Usual causes:** `NO_PERMISSIONS`, a policy of the queue or of the topic, or of the key of the topic, that someone changed outside Terraform; `NO_RESOURCE`, a queue that someone deleted or created again; `THROTTLING` or `INTERNAL_ERROR`, a fault of SQS or of SNS that lasted the whole day of the retries.
- **Then** fix the cause, and send the events again, from the archive or by hand ([Send events again](redeliver-events.md#from-the-queue-of-the-undelivered-events)). A notification of a failed deployment or of a failed job is not sent again: read it, and purge the queue.

### An invocation that a schedule could not hand over

The schedules of the jobs of a context (TPL-0036) keep what they cannot hand to the queue of the context in a dead-letter queue of their own, `<context>-jobs-undelivered`.
`<environment>-queue-<context>-jobs-undelivered-messages` fires on the first message there, and `<environment>-queue-<context>-jobs-undelivered-age` again when a message has waited there for `dead_letter_age_seconds`.
The message is an invocation that never reached the queue: Scheduler tried again for an hour (`retry_maximum_event_age_seconds` of `infra/modules/job-schedules`), or not at all, for an error that no retry cures. That run of the job did not happen; the next invocation runs the job as usual, and a job of this way decides by the clock, so it does the work that the lost run would have done.

- **Look first** at the attributes of a message: `ERROR_CODE` and `ERROR_MESSAGE` give the answer of SQS, `SCHEDULE_ARN` the schedule, `SCHEDULED_TIME` the time of the invocation, and `EXHAUSTED_RETRY_CONDITION` which limit of the retry policy ended the tries.

  ```sh
  aws sqs receive-message --queue-url <url of the queue> \
    --visibility-timeout 0 --attribute-names All --message-attribute-names All --max-number-of-messages 10
  ```

- **Usual causes:** a policy of the role `<environment>-<context>-scheduler` that someone changed outside Terraform; a queue of the context that someone deleted or created again; a fault of SQS or of Scheduler that lasted the hour of the retries.
- **Then** fix the cause, and delete the messages: an invocation is not sent again, because the next one does its work. The alarm on the age reminds a person who forgets.

### A job failed

The rule `<environment>-job-failed` of the default bus sends to the topic each task of a job of the way `task` (TPL-0036) that stopped with a status other than 0, or that could not start its container: the run of the job failed, or never began. A run that found the lock of the job taken ends with 0, and sends nothing. An environment without a job of the way `task` has no such rule.
The notification is not an alarm, so it has no state: each failed run sends one. Such a job decides by its data, so its next run, at its time, does what the failed one did not.

- **Look first** at the notification: `task` is the ARN of the task, `taskDefinition` names the job, `<environment>-<context>-job-<job>`, and `stopCode` and `reason` say why ECS stopped it. Then at the log group `/<environment>/<context>`, in the streams that start with `job-<job>/`: the line `the job failed` gives the error, with `job` and `scheduled_time` ([Observe](observe.md#the-fields-of-a-log)). While ECS still lists the stopped task, it gives the status and the reason of each container:

  ```sh
  aws ecs describe-tasks --cluster stg --tasks <arn> \
    --query 'tasks[].[stopCode,stoppedReason,containers[].[name,exitCode,reason]]'
  ```

- **Usual causes:** an error of the work, which the line `the job failed` names; a database that did not answer within the three tries of the lock, 15 seconds apart, such as one that took longer to resume after a pause; a variable or a secret that the mode reads and does not get; a task that could not pull its image or read its secrets (`TaskFailedToStart`), which [Deploy](deploy.md#what-the-first-apply-must-confirm) describes under "What a refused call looks like". A collector that stops with a status other than 0 after the job has worked sends the task too: the line `the job ran` of the same task shows it.
- **Then** fix the cause in a pull request, or revert the change that broke the job. To do the work before the next time of the job, start a task of its task definition by hand, as [Add a scheduled job](add-a-job.md#the-way-task) shows with `aws ecs run-task`; a run while another holds the lock does nothing.

### Events that a rule lost

`<environment>-rule-<rule>-lost-events` fires when a rule could neither deliver events to its target nor keep them in the dead-letter queue of the target, in a period of five minutes (`InvocationsFailedToBeSentToDlq`).
Those events are in no queue: the archive of the bus holds them for `event_archive_retention_days`, and nothing else does. A notification of a failed deployment is lost for good, because the archive keeps the events of the bus of the contexts alone.
For a rule of the bus of the contexts, the alarm adds the metric under the dimensions `EventBusName` and `RuleName` and under `RuleName` alone: the documentation of EventBridge does not say which of the two such a rule gets, and an alarm on the wrong one would never have data.
The module has no alarm on `FailedInvocations`: an event that a rule fails to deliver ends in the dead-letter queue of the target, where the alarm on a message tells of it, or in no queue, which this alarm tells.

- **Look first** at the policies of the queue of the consumer and of the queue of the undelivered events, which let the rule send to each (`infra/modules/event-subscription`): `aws sqs get-queue-attributes --queue-url <url> --attribute-names Policy`.
- **Usual causes:** both queues refused the event: a policy that someone changed or a queue that someone deleted outside Terraform, for both at once.
- **Then** fix the policies, and replay the window of the lost events from the archive to the rule ([Send events again](redeliver-events.md#replay-from-the-archive)).

### Old events in an outbox

The oldest event that waits in the outbox of a context was older than `outbox_age_seconds`, five minutes by default, for five minutes: the relay reports the age as the gauge `outbox.oldest_event.age`, and the alarm is a PromQL alarm on the largest value of the tasks of the relay.
The relay publishes the events of one aggregate in order, so an event that the bus refuses holds up the later ones of the same aggregate (TPL-0031).

- **Look first** at the errors in the log of the relay, in the log group of its context, and at the age on the dashboard. The query of [The names to look for](observe.md#the-names-to-look-for) shows the series in Query Studio.
- **Usual causes:** the relay cannot reach the bus; the bus refuses an event, for its size or its form.

### A silent relay

No series of `outbox.oldest_event.age` arrived from a relay for `outbox_silent_seconds`, ten minutes by default, beyond the time for which PromQL still sees the last sample.
The alarm on the age cannot see this, because a series that stops does not breach.

- **Look first** at the tasks of the relay, at its log, and at the stream `relay-collector/` of the log group of its context, where the collector writes a request that CloudWatch refused.
- **Usual causes:** the relay runs no task; the collector cannot send the metrics ([What the first apply must confirm](deploy.md#what-the-first-apply-must-confirm)); the relay cannot query its outbox, such as while the database is away, and reports no value.

With `tasks_stop_outside_working_hours = true`, the module leaves these alarms out, because they cannot tell a relay that the schedule stopped from one that stopped reporting.

### Database CPU

An instance of the database used more than `database_cpu_percent` of its CPU, 90 by default, on average for five minutes in a row.

- **Look first** at the CPU and the capacity of the instance on the dashboard, at the duration of the requests of each service there, and at the traces of slow requests.
- **Usual causes:** a query without an index, after a change of a schema or of a use case; more requests than the capacity serves.

The template exports no log of the database and turns on no Performance Insights, so the traces are the place that names the slow use case.

### Database connections

An instance of the database held more than `database_connections` connections, 350 by default, on average for five minutes in a row.
A process opens four connections at most to each of its pools, so the default is far above what the tasks of the template open.

- **Look first** at the running tasks of each service on the dashboard: the connections follow the number of tasks.
- **Usual causes:** many more tasks than planned; a process that opens connections outside its pool.

### Database capacity

An instance of Aurora Serverless v2 ran above `database_capacity_percent` of the maximum capacity of the cluster, 90 by default, for fifteen minutes in a row (`ACUUtilization`). Provisioned instances have no such alarm.

- **Look first** at the CPU and the capacity on the dashboard, and at the duration of the requests.
- **Then** raise `max_acu` of `database_capacity` in the `env.hcl` of the environment, or find the load that needs it, as for [the CPU](#database-cpu).

## Outside the working hours

In an environment with working hours, every service runs no task outside them, and the database pauses ([Deploy](deploy.md#working-hours), TPL-0034).
The unit `monitoring` then sets `tasks_stop_outside_working_hours` of the module, which leaves out the alarms that cannot tell a stopped service from a broken one.
stg has working hours, and prd has none. On an evening of stg, a person sees this of each alarm:

| Alarm | Outside the working hours |
|---|---|
| [A deployment failed](#a-deployment-failed) | As by day. A deployment outside the hours starts every service, which then runs until the next end ([Deploy](deploy.md#a-deployment-outside-the-hours)). |
| [Server errors of the site](#server-errors-of-the-site) | Quiet. The load balancer answers 503, and the share counts nothing while the service of the web tasks wants no task. A minute for which Container Insights reports no count counts as by day: if it reported none all evening, a person who reloads the site for five minutes would set the alarm off. |
| [Unhealthy targets](#unhealthy-targets) | Quiet. The load balancer reports `UnHealthyHostCount` only while targets are registered, and a period without data counts as below the threshold. |
| [Fewer tasks than wanted](#fewer-tasks-than-wanted) | Quiet while Container Insights reports 0 tasks wanted and 0 running. If it reports nothing for a service without a task, which its documentation does not say, a period without data counts as breaching: the alarm of every service then fires each evening, and goes back to `OK` at the start. The first apply of stg shows which ([Deploy](deploy.md#what-the-first-apply-must-confirm)). |
| [Old messages in a queue](#old-messages-in-a-queue) | Quiet on most evenings. The actions at the end keep no order between services, so the worker may stop before the relay publishes its last events. Such an event waits in the queue until the start, and fires the alarm after `queue_age_seconds`; the worker takes it at the start, and the alarm goes back to `OK`. Left out for the queue of a context with a job that runs through it: the schedule puts an invocation there all night, and the consumer runs the invocations of the night at the start, one after the other. |
| [A message in a dead-letter queue](#a-message-in-a-dead-letter-queue), [A message in the queue of the undelivered events](#a-message-in-the-queue-of-the-undelivered-events), [An invocation that a schedule could not hand over](#an-invocation-that-a-schedule-could-not-hand-over), [Events that a rule lost](#events-that-a-rule-lost) | As by day. EventBridge and Scheduler deliver to the queue of a consumer whether its worker runs or not, and no worker moves a message to its dead-letter queue while it runs no task. |
| [A job failed](#a-job-failed) | As by day. A job of the way `task` runs at its time, also outside the hours, and its run wakes the paused database: a run that the database answers too late fails, and notifies. |
| [Old events in an outbox](#old-events-in-an-outbox) | Quiet. A relay without a task reports no age, and a series that stops does not breach. An event that waits in the outbox is published at the start. |
| [A silent relay](#a-silent-relay) | Left out. By day, the alarm on the tasks of the relay tells a relay without a task, and nothing tells a relay that runs and reports no age. |
| [Database CPU](#database-cpu), [Database connections](#database-connections), [Database capacity](#database-capacity) | Quiet. A paused instance reports 0 for `CPUUtilization` and `ACUUtilization`, and no connections; a period without data counts as below the threshold. |

An alarm that is in `ALARM` when the hours end, and whose metric then stops, goes back to `OK` at its next evaluation where a period without data counts as below the threshold; the alarm on the tasks, where it counts as breaching, stays in `ALARM` until the start.

## Tune a threshold

The thresholds are one input of the module, `thresholds`, and the description of the input, in the [README of the module](../../infra/modules/monitoring/README.md), gives the reason of each default.

- For every environment, set the input in `infra/live/_units/monitoring.hcl`:

  ```hcl
  thresholds = { queue_age_seconds = 1800 }
  ```

- For one environment, add a key to every `env.hcl`, as `lint-infra-live` asks, and give it to the input in the unit.

A key that the input leaves out keeps its default.

## Add an alarm for a new metric

1. In `infra/modules/monitoring/main.tf`, add the alarm to one of the maps: `metric_alarms` for one metric of AWS, `math_alarms` for an expression, `promql_alarms` for a metric that the processes send over OTLP. Start its name with the environment, give it a description that says what to do next and ends with a heading of this guide, choose what a period without data counts as and say why in a comment, and put the threshold in `thresholds` with the reason of its default.
2. A PromQL alarm holds its threshold in its query, and a series that stops does not breach: take `max(...)` of the series, and add a second alarm on `absent(...)` if a missing series is a fault.
3. Add the heading to this guide, and the name to the list of alarms in `tests/monitoring.tftest.hcl`. If the alarm watches each of a kind of resource, such as a queue or a service, let the rehearsal check it too (`tools/scripts/infra-alarms.sh`).
4. Run `make gen` and `make validate-terraform`.

The module reads what it watches from the outputs of the other units, and creates nothing of another module. A new kind of resource to watch needs an output of its module, which `infra/live/_units/monitoring.hcl` passes on, and a mock of it in `infra/live/mocks.hcl`.

## Send the alarms elsewhere

The module `monitoring` is the part that depends on where the data goes (TPL-0035).
A project that sends its metrics to another backend ([Send the data elsewhere](observe.md#send-the-data-elsewhere)) replaces these:

- the module `infra/modules/monitoring`, with alarms, a dashboard, and a way to notify in the new backend, or keeps the alarms on the metrics of AWS here and moves only the PromQL alarms;
- the unit `infra/live/_units/monitoring.hcl` and `alarm_subscribers` of each `env.hcl`, if the new module needs other inputs;
- the rehearsal of the alarms, `tools/scripts/infra-alarms.sh` and its call in `tools/scripts/infra.sh`, which reads the alarms of CloudWatch;
- this guide.

The outputs of the other modules that name what an alarm watches stay: a new module can read them too.
