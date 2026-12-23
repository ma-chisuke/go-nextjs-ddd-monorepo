---
status: accepted
date: 2026-12-10
---

# TPL-0035: Every process speaks OpenTelemetry to a collector in its task, and one module owns the alarms

## Context and Problem Statement

The template deploys a system that nobody can watch.
A review of the architecture on 2026-12-06 found the following.

- There is no alarm, no topic for notifications, and no dashboard.
- A deployment that succeeds says nothing about health. The services do not wait for a steady state, nothing is tested after the apply, and a version that starts and answers only 500 passes. So stg is no gate before prd.
- There is no request id and no trace. The access log has the method, the path, the status, and the duration. The frontend logs nothing.
- The problem that a person sees has no id to quote, and when an API cannot be reached, the screen shows the message of the exception.
- A relay that is stuck, a dead-letter queue that fills, and an event that EventBridge could not deliver are found by reading logs (TPL-0013). EventBridge drops such an event after a day: the target of a rule has no dead-letter queue, and the bus has no archive.
- The load balancer writes no access log (left open in TPL-0024).

The owner of the template decided on 2026-12-08 that the template owns monitoring, with OpenTelemetry in the processes and AWS as the destination by default.

How does a process report what it does, how is one action of a person followed through the web server, the APIs, and the events, and what tells a person that something is wrong?

## Decision Drivers

- Nothing in the code of a process names where the data goes, so that a project can send it elsewhere.
- The destination by default needs no further account and no secret: it works right after `make init`.
- The local system and the tests run without AWS (TPL-0017).
- The names of the fields of a log are a contract: the searches and the dashboards of a project depend on them.
- stg must be a gate before prd.
- By default a context has no route to the internet (TPL-0014).

## Considered Options

For how the data leaves a process:

- OpenTelemetry in the process, and a collector as a second container of the task
- A software development kit of AWS in the process that sends to AWS directly
- Logs alone, with metrics that filters derive from them

For the health of a deployment:

- Wait for the steady state, then test stg through its public entry before prd is approved
- A health check that queries the database
- The circuit breaker of the deployment alone, as today

## Decision Outcome

Chosen options: "OpenTelemetry in the process, and a collector as a second container of the task" and "Wait for the steady state, then test stg through its public entry", because the code then knows a protocol and no vendor, and a version that cannot do its work stops at stg.

The rules are as follows.

**Traces and metrics.**

- Every process of the backend and the web server are instrumented with OpenTelemetry for traces and metrics, and send them with OTLP to an address that the environment names. Without that address a process sends nothing, which is the state of the local system and of the tests.
- In AWS, each task runs a collector as a second container. It signs its requests with the role of the task, and sends traces to AWS X-Ray and metrics to Amazon CloudWatch, through interface endpoints for `xray` and `monitoring`.
- The collector is essential to its task, as the process is. A task whose collector ended is replaced, and a deployment whose collector cannot start fails, so a wrong configuration stops at stg. The cost is that a crash of the collector restarts the process beside it.
- X-Ray writes the spans to the log group of the service, in a stream of their own beside its lines, so one query finds the lines and the spans of a trace, and the account needs no setting for it. The metrics are OpenTelemetry metrics: they have no namespace and no dimensions, and PromQL selects them by their names and their labels.
- The configuration of the collector is the one place that names the destination. A guide says how to send the data elsewhere.
- `env.hcl` names the share of traces that is kept. stg keeps all of them, and prd starts with a tenth. A process decides for a trace that starts in it and follows the decision of its caller otherwise, so a trace is kept whole or not at all.
- Logs stay as they are: structured lines on standard output, which Amazon ECS sends to CloudWatch Logs.

**One id through the system.**

- A request carries the `traceparent` of W3C Trace Context from the web server to an API, from an API to another API, and into the envelope of an event (TPL-0031), from which a consumer continues the trace.
- Every line of a log that is written while a request or an event is handled carries the ids of the trace and of the span.
- A problem (TPL-0008) carries the id of the trace as a member, and the screen that shows a problem shows it, so that a person can quote it.
- The screen for an error that no screen expects shows the digest that Next.js computes from the error, because the browser gets no other id of it. The line of the log for that error holds the digest beside the ids of the trace.
- A screen never shows the message of an exception.
- A span never holds the query of a URL: a query can hold a secret, such as the code of a sign-in.

**The fields of a log.**

- The names below are fixed. A name follows the semantic conventions of OpenTelemetry where they have one.

| Field | Content |
|---|---|
| `trace_id`, `span_id` | The trace and the span of the line. |
| `service` | The process, such as `reservation`, `reservation-relay`, or `web`. An API has the name of its context. |
| `event_id`, `event_type`, `fact_id` | The envelope that is published or handled (TPL-0031). |
| `actor_kind`, `actor_id` | Who acts: a person or a process (TPL-0030). |
| `use_case`, `outcome` | The use case, and whether it succeeded, was refused, or failed. |

- A use case that changes something writes one line with `actor_kind`, `actor_id`, `use_case`, the id of what it changed (`aggregate_id`), and `outcome`. This is the record of who did what. The template does not protect it against change, and a guide names where a product adds that.
- A log never holds a token, a key, or the body of a request.

**Alarms.**

- One module, `monitoring`, creates the alarms and one dashboard of an environment, and a topic that the alarms notify, when they fire and when they recover. `env.hcl` names who subscribes. The topic is encrypted with a key of its own. The policies of the key and of the topic let the alarms of the environment and the rule of a failed deployment publish, and nothing else from outside the account.
- The alarms by default: a failed deployment, which is an event of Amazon ECS and reaches the topic through a rule; the share of 5xx and the unhealthy targets of the load balancer; fewer running tasks of a service than it wants; the age of the oldest message of a queue; a message in a dead-letter queue, of a consumer or of the target of a rule, and its age; the age of the oldest row of an outbox that is not published, and a relay that reports no age; the events that a rule could neither deliver nor keep; the CPU and the connections of each instance of the database, and its capacity where the database scales by itself.
- The description of an alarm says what a person does next, and names the heading of the guide that explains the alarm. The thresholds are one input of the module.
- The relay reports the age of the oldest waiting row of its outbox as a metric. This is what shows a person an event that holds up its aggregate (TPL-0031).
- An alarm on running tasks follows the working hours of the environment (TPL-0034): it compares the tasks that run with the tasks that the service wants, and is quiet when the service wants none. The alarm on a relay that reports no age cannot follow by itself, so an input of the module leaves it out for an environment that stops its tasks.
- The module is the part that depends on the destination. A project that sends its data elsewhere replaces it.

**Deployments.**

- A deployment waits until each service is steady, and fails otherwise. The wait is the last step of `make deploy`: it reads every service that Amazon ECS lists in the cluster, for 15 minutes at most. A service that Amazon ECS rolled back fails it, although such a service is quiet on its old tasks.
- After a deployment of stg, the workflow runs the smoke test through the public entry of stg: it signs in as a user that it creates for the run and deletes after it, registers a room, books, reschedules, and cancels a reservation, waits for the record that each mail was sent, and retires the room. The test runs in a job of its own, as a role that may do what the test does and nothing else. The job that deploys prd needs that test to pass, and then the approval of a person (TPL-0018).
- The health check of a service stays shallow and does not query the database (TPL-0016). A check that did would restart every task when the database is away for a moment.

**Events that are not delivered.**

- The target of each rule gets a retry policy and a dead-letter queue of its own, so that an event that EventBridge cannot deliver is kept. EventBridge tries again for a day first, and the queue takes messages from its rule alone. The rule of a failed deployment gets the same.
- The bus gets an archive of every event, with a retention that `env.hcl` names. The retention is shorter than the time for which a consumer keeps the record of the events that it handled: a replayed event that is older than its record takes effect a second time. The local system has no archive.
- A guide describes how to move messages back from a dead-letter queue, and how to replay from the archive (`docs/guides/redeliver-events.md`).

**The load balancer.**

- The load balancer writes its access log to a bucket of Amazon S3, with a retention that `env.hcl` names. CloudWatch Logs delivers the log, so that the bucket is encrypted with a key of the account: the load balancer itself writes only to a bucket whose keys Amazon S3 manages.
- The access log holds the address of every client and the URL of every request with its query, so the retention is short, and a role reads the log only when it may also use the key.

### Consequences

- Good, because one action can be followed from the screen to the mail, and a person can quote an id that finds it.
- Good, because the code names no vendor, and the local system and the tests need nothing new.
- Good, because a stuck relay, a filling dead-letter queue, and a failed deployment reach a person without anyone reading logs.
- Good, because a version that answers only errors stops before prd.
- Good, because an event that could not be delivered is kept.
- Bad, because every task runs one more container, next to the proxy of Service Connect, and pays for its CPU and memory.
- Bad, because two more interface endpoints, the traces, the metrics, the archive, and the access logs each cost money in both environments. The amounts are not estimated here.
- Bad, because the change is wide: every process, the modules, and the workflow of deployment.
- Bad, because the thresholds of the alarms are guesses until an environment has run. A project must tune them.
- Bad, because the collector is one more image to pin and to scan (TPL-0024), and its configuration is one more thing that can be wrong only in AWS.
- Bad, because the smoke test writes data into stg at every deployment, and its job runs the scenarios and the dependencies of the frontend with a role that may create and delete users of the user pool of stg.
- Bad, because the record of who did what is a log: whoever may write to the log group can change it.

### Confirmation

- The tests of `platform` assert, with an exporter in memory, that a request and an event that it causes share one trace, and that a line of a log carries its ids.
- The API tests expect the id of the trace in every problem.
- A rule of `lint-arch` fails for a package outside `platform` that imports an exporter or a kit of a vendor.
- A linter of the keys of a log (sloglint, in `lint-go`) fails where a line is written with a key that is not in snake case, or with a known other name for a field of the table, such as `user_id`. A rule of `lint-arch` fails for a use case that changes something and is not handed to the one place that writes its line.
- The tests of the modules assert the alarms, the topic, the dead-letter queue and the retry policy of each target, the archive, and the access log.
- `test-infra-steady` holds the wait of a deployment: the verdict on a service, on answers of Amazon ECS in the form of its API Reference, and the calls of the script, against a stand-in for the AWS CLI. The rehearsal does not run the wait: it pushes no image, so the emulator fails every deployment.
- A rule of the rehearsal (`rehearse/alarms`) fails for a service, a dead-letter queue, or a rule of the events of stg without its alarm, for an alarm that does not notify the topic, for a topic to which the alarms or the rule of a failed deployment cannot publish, and for the target of a rule without a retry policy, without a dead-letter queue, or with one to which EventBridge cannot send.
- The tests of the modules assert the collector in every task definition, the order in which the containers start, the address that the process gets, and that the role of the task may send spans and metrics and nothing more. A rule of the rehearsal (`rehearse/collector`) fails for a task definition of stg without its collector. `test-collector-image` sends one span and one metric through the built image to a stand-in of the two endpoints, and checks the path, the signature, and the headers of each request.
- The tests of `frontend/src/lib/telemetry` assert the same for the web server, with an exporter in memory: a call of an API carries the `traceparent` of the trace of its request, no span holds a query, and no line of a log holds a token or a query. A rule of ESLint (`lint-frontend`) fails for an import of OpenTelemetry or of a kit of a vendor outside that directory, and for a write to the console outside the one module that writes the lines.
- A scenario in a browser causes an error and expects an id on the screen, and no message of an exception.
- The first apply of stg proves what no test can: that the collector reaches its endpoints, that a trace appears, and that each alarm can fire. The guide for deployment lists these steps.

## Pros and Cons of the Options

### OpenTelemetry in the process, and a collector as a second container

- Good, because the process speaks a standard protocol, and the destination is configuration.
- Good, because the collector holds the credentials of AWS and the process holds none for this.
- Bad, because of the container and its cost.

### A kit of AWS in the process that sends directly

- Good, because no second container runs.
- Bad, because the code names AWS, and another destination means changing every process.

### Logs alone

- Good, because nothing is added to a process.
- Bad, because nothing ties the lines of two processes together, and a metric from a filter knows only what a line says.

### Wait for the steady state, then test stg through its public entry

- Good, because the test does what a person does, through every part.
- Bad, because a deployment takes longer, and the test can fail for a reason outside the change.

### A health check that queries the database

- Good, because a task that cannot reach the database is replaced.
- Bad, because a short failure of the database restarts every task at once, and the check keeps a cluster from pausing (TPL-0016).

### The circuit breaker alone

- Good, because nothing changes.
- Bad, because it sees that a task starts, not that it works.

## More Information

- [OTLP endpoints of Amazon CloudWatch](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch-OTLPEndpoint.html): endpoints for traces, metrics, and logs, with Signature Version 4, which a collector provides through an extension. Read on 2026-12-10.
- [Interface endpoints of CloudWatch](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/cloudwatch-and-interface-VPC.html): each signal uses the interface endpoint of its service. Read on 2026-12-10.
- [The collector on Amazon ECS](https://aws-otel.github.io/docs/setup/ecs): AWS Distro for OpenTelemetry describes the collector as a second container of a task, also on Fargate. Read on 2026-12-10.
- On 2026-12-10 the pages disagreed on whether the endpoint for traces needs Transaction Search of CloudWatch. On 2026-12-20 they settle it: spans that are sent with the headers that name a log group need none ([Send spans to a log group of your own](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch-Transaction-Search-custom-log-group.html)).
- The collector is the contrib distribution of the OpenTelemetry project, which holds the extension for signing. Trivy found nothing in its image on 2026-12-20, and 24 vulnerabilities with a fix in the one of AWS Distro for OpenTelemetry.
- An alarm on a metric that arrives over OTLP is a PromQL alarm of CloudWatch ([PromQL alarms](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/alarm-promql.html), read on 2026-12-20). Its threshold is part of the query, and a series that stops arriving does not breach.
- [W3C Trace Context](https://www.w3.org/TR/trace-context/), [OpenTelemetry semantic conventions](https://opentelemetry.io/docs/specs/semconv/).
- TPL-0008 (problems), TPL-0013 (events), TPL-0014 (tasks and endpoints), TPL-0018 (the approval of prd), TPL-0030 (the actor).
- TPL-0031 (`traceparent` in the envelope), TPL-0034 (working hours).
- On 2026-12-19 the text was aligned with the first two pieces that were built: an API reports the name of its context as `service`, where the example was `reservation-api`; the id of what a use case changed is the field `aggregate_id`; and a linter holds the names of the fields where a line is written, where the text named tests, which see only the lines that they produce.
- On 2026-12-20 the text was aligned with the third piece, the web server. The screen for an unexpected error shows the digest of Next.js, where the text promised the id of the trace: Next.js sends the browser nothing else, and the line of the log ties the two. The rule on queries is new: the spans of Next.js held the query of a request, with the code of a sign-in in it. The lines of the web server add the fields `api`, `route`, and `digest`, which the guide lists. Next.js also writes lines of its own, a banner and one line for each error that it catches, with the message of the error: they are not JSON and carry no id, and the rules on lines hold for the lines that the template writes. An error inside a component of the browser shows no id and writes no line.
- On 2026-12-21 the text was aligned with the fourth piece, the collector. The two interface endpoints cost about 20 dollars a month for stg and about 61 for prd, and the data of an idle environment about 2 more, from the price list of ap-northeast-1 of December 2026. What no test shows, and the first apply of stg must: that the requests pass the endpoints, that X-Ray accepts the right of the role to write to the stream of the spans alone, that CloudWatch accepts metrics under the condition that forbids a namespace, and whether the console of X-Ray opens a trace by its id without Transaction Search.
- On 2026-12-21 the text was aligned with the fifth piece, the module `monitoring`. The counts of the tasks come from Container Insights, which the cluster already has on: the free metrics of Amazon ECS report nothing for a service without a task. The alarms, the key of the topic, and the dashboard cost about 3 dollars a month for an environment, and about 6 where the dashboard is not among the three free ones of the account. What no test shows, and the first apply of stg must: that a notification arrives; how soon the alarm on a silent relay fires, because the documentation does not say for how long a query still sees the last sample; that Container Insights reports a service that wants no task; and that the dashboard draws the queries in PromQL.
- On 2026-12-21 the text was aligned with the seventh piece: the dead-letter queue and the retry policy of each target, the archive, and the access log. The alarm on failed invocations of a rule became the alarm on the events that a rule could neither deliver nor keep: with a dead-letter queue, an event that is not delivered is in that queue or in no queue, and each has its alarm. The retention of the archive is 3 days in stg and 7 in prd, and that of the access log 7 and 30. The key of the access log and six more metrics of alarms cost about 1.60 dollars a month for an environment. What the documentation does not settle, and the first apply of stg must show: the body of a message in the dead-letter queue of a target; under which dimensions EventBridge reports the events that a rule lost, so the alarm reads both; the names of the fields of the access log; and whether the delivery of the access log to the bucket is charged, where the price list of CloudWatch (0.38 dollars a gigabyte) and the announcement of the feature (free) disagree.
- On 2026-12-21 the text was aligned with the first half of the sixth piece: the wait for steady services, a fifth step of `make deploy` (`tools/scripts/infra-steady.sh`). It is a step of the script, not the attribute `wait_for_steady_state` of a service, because the step checks every service and prints the events and the stopped tasks of each that is not steady. The waiter of the AWS CLI is not used: it asks for one deployment and as many tasks as wanted, which a service that was rolled back meets. The limit of 15 minutes covers two failed tasks before a healthy one; the start of a task is counted with 120 seconds, a guess. The first apply of stg must show that a deployment that Amazon ECS rolls back fails the step, how long a deployment takes, and that the next plan shows the service to be updated again. The smoke test of stg is not built: it waits for a decision on how it signs in and how it confirms the mails.
- On 2026-12-22 the text was aligned with the second half of the sixth piece: the smoke test of stg (`make smoke-deployed ENV=stg`, `tools/scripts/smoke-deployed.sh`). Its scenarios are those of the browser tests that carry the tag `@deployed`, so CI runs every step of them against the local system. The test creates a user in the user pool for each run, with a password that it generates and stores nowhere, and deletes the user when the run ends, also after a failure. A run that died leaves a user, which a run more than an hour later deletes. The user joins every group of the user pool, so that a scenario can act as staff. The address of the user is one of the mailbox simulator of Amazon SES, and the test reads no mailbox: it waits for the lines `use case` that Notification logs about the reservation, one for each mail, with the outcome `succeeded`. The test never runs against prd, and keeps no trace of the browser, because a trace holds what was typed. The first apply of stg must show the pages of the managed login in a scripted browser, the mail to the simulator from the sandbox of Amazon SES, and the time that the test adds to the job.
- On 2026-12-22 the smoke test moved out of the job that deploys stg, into the job `smoke stg`, which signs in as the role `github-smoke` from the GitHub Environment `stg-smoke` (TPL-0018). The role that deploys reads the address of the site, the user pool, and the log groups from the outputs of the units, and the job hands them over (`make smoke-inputs`). The script gives the credentials to the AWS CLI alone, and starts pnpm, Playwright, and the browser without them.
- Since 2026-12-23 the scenario of the smoke test retires the room that it registered, as its last step, so that the list of rooms of stg does not grow with each deployment. A retired room keeps its row and its name. A run that fails before that step leaves its room in the list.
- Since 2026-12-23 the jobs of a context (TPL-0036) have their alarms: a message in the dead-letter queue of its schedules, and its age. In an environment with working hours, the queue to which a job sends has no alarm on the age of its oldest message, because the invocations of a night wait there. The line of the use case of a job has no `aggregate_id`: one run changes many aggregates, and the handler writes a line for each.
- Since 2026-12-23 a job that runs as a task of its own (TPL-0036) has a rule, not an alarm: `<environment>-job-failed` sends each task of such a job that stopped with a status other than 0, or that could not start its container, to the topic of the alarms. The notification has no state: each failed run sends one. What the rule cannot deliver waits in a dead-letter queue that has its alarms, as for the rule of a failed deployment. The line of a run of such a job has `job` and `scheduled_time`, which holds the time at which the run started, and no `fact_id`.
- Since 2026-12-24 a run of a job as a task of its own is one span, `run <context>.job.<job>`, which begins a new trace: no trace comes before the run, because its schedule gives the task no input. The lines of the run carry the ids of that trace, and a run that fails marks the span as an error.
