# Observe the backend and the web server

Every process of the backend, and the web server, writes its log as lines of JSON, and sends its traces and its metrics with OpenTelemetry (TPL-0035). This guide lists the fields of a line and the metrics, shows how to find the lines of one trace, one actor, or one aggregate, and says what the record of who did what does not protect against. A part about the web server follows one action from the screen where a person reads an id to the lines and the trace of that action. The last part says where the traces and the metrics go in AWS, by which names to find them, and how to send them elsewhere.

## The fields of a log

`platform/logging` writes each line with `time`, `level`, `msg`, and the fields below. The names of the table of TPL-0035 are constants of `platform/logging`, such as `logging.ActorIDKey`; use them, and not the strings. `lint-go` (sloglint) fails on a key that is not snake_case, and on a known other name for a field of the table, such as `user_id`, `actor`, or `usecase`.

| Field | Content | Lines that carry it |
|---|---|---|
| `trace_id`, `span_id` | The trace and the span in which the line was written | Every line written with the context of a span |
| `service` | The process, such as `reservation`, `reservation-relay`, or `notification`, and `<context>-job` for the mode `job` of a command | Every line |
| `event_id`, `event_type`, `fact_id` | The envelope that is published or handled (TPL-0031); for the invocation of a job, `event_type` is `<context>.job.<job>` (TPL-0036) | The lines of a relay and of a consumer about an event, the line of a use case that handles an event or runs a job of the way `queue`, the line of a run of such a job, and the lines of Notification about a mail |
| `job`, `scheduled_time` | The job, and the time for which its invocation was scheduled (TPL-0036); for a job of the way `task`, the time at which its run started, since the schedule of such a job gives the task no input | The line of a run of a job: in a consumer, `the job ran`, or the line that says that the invocation was handled before, or that another run held the lock of the job; in the mode `job`, `the job ran`, `the job failed`, or the line about the lock, without `fact_id`, since such a run has no invocation in an inbox |
| `actor_kind`, `actor_id` | Who acts: `person` and the id that the provider of sign-in gives, or `process` and the name of the context (TPL-0030) | The line of a use case, and the line `request` of a request with a valid token |
| `use_case`, `outcome` | The use case, by the name of its method or function, and how it ended: `succeeded`, `refused`, or `failed` | The line of a use case |
| `aggregate_id` | The id of what the use case changed; left out when the use case changed nothing that has an id, such as a booking that was refused | The line of a use case |
| `method`, `path`, `status`, `duration` | The request: the method, the path without the query, the status, and the time to answer in nanoseconds | The line `request` |
| `error` | The error; its text holds no token, no key, and no body of a request | Each line about a failure |
| `panic`, `stack` | The value of a panic, and the stack | The line `panic in a handler` |
| `reason` | Why a token was refused | The line `the request has no valid token` |
| `message_id`, `queue` | The message of SQS, and the URL of the queue | The lines of a consumer |
| `interval`, `batch`, `events` | The pace of a relay, and the number of events that it removed | The lines of a relay |
| `retention`, `rows` | How long a context keeps data, and the number of rows that the deletion of old data deleted | The lines of the deletion of old data, which the consumer runs beside its queue |
| `addr`, `endpoint`, `variables`, `mailer`, `smtp_addr`, `region` | The setup of a process | The lines that a process writes as it starts |

The fields outside the table keep the names that the backend had before TPL-0035, even where the semantic conventions of OpenTelemetry have another name, such as `http.response.status_code` for `status`: the searches of a project may already use them.

## The line of a use case

Each use case that changes something writes one line at the level info, with the message `use case`, when it ends: the record of who did what. `module.go` of a context hands each use case to `usecase.Change` or `usecase.ChangeWithoutResult` of `platform/usecase`, with its name and a function that names the id of what it changed; a use case that changes nothing goes through `usecase.Read`, and writes no line. `lint-arch` fails on a use case that `module.go` hands to none of them, on a name that is not the name of the use case, and on an adapter that reaches a use case around `module.go` (`arch/use-case-line`).

The outcome comes from the error that the use case returned:

- `succeeded`: no error;
- `refused`: a business error whose method `Refused` says true, a rule of the domain or of a role that said no, or a request that the caller must change, such as a stale version;
- `failed`: any other error, a business error of a failure of the system such as another context that does not answer, a canceled request, or a panic.

The line is at the level info for all three outcomes: a failure also has its own line at the level error, with its `error`. A use case that a worker runs for an event names the process of the context as its actor, and the ids of the envelope; so does a use case that runs a job, with the ids of the envelope of its invocation.

```json
{"time":"2026-12-19T09:03:31.213599+09:00","level":"INFO","msg":"use case","service":"reservation","trace_id":"2fe2b672737043b4839b529ea5d6426b","span_id":"d5f4650f5602c4b9","use_case":"BookRoom","actor_kind":"person","actor_id":"0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b","aggregate_id":"0199a3e5-1111-7222-8333-444455556666","outcome":"succeeded"}
{"time":"2026-12-19T09:04:02.020311+09:00","level":"INFO","msg":"use case","service":"reservation","trace_id":"8c1d0f3a52e94b7e9d2c6a4f1b3e5d70","span_id":"4a6b8c0d2e4f6a8b","use_case":"CancelReservation","actor_kind":"person","actor_id":"0199a3e4-9b2d-7e3f-8a4b-5c6d7e8f9a0b","aggregate_id":"0199a3e5-1111-7222-8333-444455556666","outcome":"refused"}
{"time":"2026-12-19T09:05:17.441873+09:00","level":"INFO","msg":"use case","service":"reservation","trace_id":"b7e2c94d1f0a4e6b8c3d5f7a9e1b2c4d","span_id":"9e8d7c6b5a4f3e2d","use_case":"BookRoom","actor_kind":"person","actor_id":"0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b","outcome":"failed"}
{"time":"2026-12-19T09:03:33.087412+09:00","level":"INFO","msg":"use case","service":"notification","trace_id":"2fe2b672737043b4839b529ea5d6426b","span_id":"6f1e2d3c4b5a6978","use_case":"NotifyConfirmation","actor_kind":"process","actor_id":"notification","aggregate_id":"0199a3e5-1111-7222-8333-444455556666","event_id":"0199a3e5-3333-7444-8555-666677778888","event_type":"reservation.ReservationConfirmed.v1","fact_id":"0199a3e5-2222-7333-8444-555566667777","outcome":"succeeded"}
```

The line `request` of `platform/httpserver` comes after the line of the use case, in the same trace:

```json
{"time":"2026-12-19T09:03:31.214022+09:00","level":"INFO","msg":"request","service":"reservation","trace_id":"2fe2b672737043b4839b529ea5d6426b","span_id":"d5f4650f5602c4b9","method":"POST","path":"/reservations","status":201,"duration":4127000,"actor_kind":"person","actor_id":"0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b"}
```

## Find the lines

In AWS, the log group of a context is `/<environment>/<context>`, such as `/stg/reservation`, and holds the lines of each of its processes. CloudWatch Logs Insights reads the fields of a JSON line by their names. Choose the log groups of the contexts, and run one of these queries:

```text
fields @timestamp, service, msg, use_case, outcome | filter trace_id = "2fe2b672737043b4839b529ea5d6426b" | sort @timestamp asc
fields @timestamp, service, use_case, aggregate_id, outcome | filter actor_kind = "person" and actor_id = "0199a3e4-5f1c-7d2e-9a7b-3c4d5e6f7a8b" | sort @timestamp asc
fields @timestamp, service, use_case, actor_kind, actor_id, outcome | filter aggregate_id = "0199a3e5-1111-7222-8333-444455556666" | sort @timestamp asc
```

The first finds what one request or one event caused, in every process; a person quotes the id from `trace_id` of a problem. The second finds what one person did, and the third what happened to one aggregate, such as a reservation.

In the local system, `jq` does the same with the lines of the containers:

```sh
docker compose logs --no-log-prefix reservation notification | jq -c 'select(.aggregate_id == "0199a3e5-1111-7222-8333-444455556666")'
```

## What the record does not protect against

The record of who did what is a log, and the template does not protect it against change (TPL-0035). Whoever may write to a log group can add a line that looks like the line of a use case: anyone with `logs:PutLogEvents` on it in the account, such as the execution role of the context, with which ECS sends the output of its tasks, and so any code that runs in a task. Whoever may delete a log group or its streams, or shorten its retention, can remove lines.

A line can also be missing without anyone's doing. The line is written after the use case returns, so a process that stops between the commit of a change and the line leaves the change without its line.

A product that needs a record that holds can add these mechanisms of AWS; the template builds none of them. The documents were read on 2026-12-19.

- [Deletion protection of a log group](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/protecting-log-groups-from-deletion.html): while it is on, CloudWatch Logs refuses to delete the log group and its log streams, until someone turns it off. It is off by default, and it does not keep anyone from adding lines.
- [A subscription filter](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/SubscriptionFilters.html) sends the lines of a log group, as they arrive, to Amazon Data Firehose, which writes them to a bucket of Amazon S3. With [S3 Object Lock](https://docs.aws.amazon.com/AmazonS3/latest/userguide/object-lock.html) in compliance mode, no user, the root user included, can overwrite or delete a version of an object until its retention period ends. The copy then keeps what the log group held when the line arrived.
- A trail of AWS CloudTrail [logs the management events](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/logging-management-events-with-cloudtrail.html) of an account by default, the operations that change the configuration of a resource. With [log file integrity validation](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/cloudtrail-log-file-validation-intro.html), a person can tell whether a log file of the trail was changed or deleted after CloudTrail delivered it.

## Metrics

`telemetry.Start` sends the metrics of a process with OTLP over HTTP, in protobuf, to the endpoint that `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` names, or to `/v1/metrics` under `OTEL_EXPORTER_OTLP_ENDPOINT`. It sends them once a minute, or at the interval in milliseconds that `OTEL_METRIC_EXPORT_INTERVAL` names. The other variables of the exporter of OpenTelemetry, such as its headers and its timeout, work as the specification says. Without an endpoint, the process records no metric and sends nothing, which is the state of the local system and of the tests.

| Metric | Unit | Attributes | Process |
|---|---|---|---|
| `http.server.request.duration`, a histogram | `s` | `http.request.method`, `http.response.status_code`, `http.route` when the API document has the route, `url.scheme`, `network.protocol.name`, `network.protocol.version` | Each API |
| `http.client.request.duration`, a histogram | `s` | `http.request.method`, `http.response.status_code`, `server.address`, `server.port`, `error.type` when the call failed | Each process that calls another API through `telemetry.Client`, such as the API of Reservation |
| `messaging.process.duration`, a histogram | `s` | `messaging.operation.name` (`process`), `messaging.system.name` (`aws.sqs`), `messaging.destination.name`, the name of the queue, `cloudevents.event_type`, and `error.type` when the handler failed | Each worker that consumes a queue, such as `notification` or `reservation-consumer` |
| `outbox.oldest_event.age`, a gauge | `s` | None | Each relay, such as `reservation-relay` |

No metric carries the id of a person, of an aggregate, or of an event, or a path: each value would make a series of its own. A request for a path that the API document does not have has no `http.route`. The gauge `outbox.oldest_event.age` is the age of the oldest event that waits in the outbox, from one query of an index at each collection, and 0 when none waits. It grows while the broker refuses the events, or while an event holds up the later events of its aggregate (TPL-0031). The relay logs an error of the query, and reports no value for that collection.

## The web server

The server of Next.js, the process `web`, writes its log as lines of JSON in the form of the backend, and sends its traces and its metrics with OpenTelemetry under the service name `web` (TPL-0035). Its telemetry lives in `frontend/src/lib/telemetry/`, which `register` of `frontend/src/instrumentation.ts` starts before the server answers a request. No telemetry comes from the browser: what a person does there shows in the requests that reach the server.

### What it sends

The web server reads the variables that the backend reads, with the same meaning:

- `OTEL_EXPORTER_OTLP_ENDPOINT`, or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` and `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` for one signal;
- the other variables of the exporters of OpenTelemetry, such as their headers and their timeout;
- `OTEL_TRACES_SAMPLER` and `OTEL_TRACES_SAMPLER_ARG`, with the default `parentbased_always_on`;
- `OTEL_METRIC_EXPORT_INTERVAL` and `OTEL_METRIC_EXPORT_TIMEOUT`;
- `OTEL_RESOURCE_ATTRIBUTES`.

The name of the service is `web`, whatever `OTEL_SERVICE_NAME` says. It sends with OTLP over HTTP, in protobuf. Without an address it builds no exporter, opens no connection, and logs nothing about it, which is the state of the local system and of the tests; its spans and their ids exist all the same, in its log, in its problems, and in `traceparent`. An address that is not an absolute URL of HTTP stops the start ([The start](#the-start)).

- Next.js starts a span for each request, named after the method and the route, such as `GET /rooms/[roomId]`, which continues the trace that `traceparent` of the request names, and adds spans for its own work, such as the render of a route. A request that the proxy lets through has two spans of a request: the first, marked `next.bubble`, passes the request on to the route, whose span is its child. The spans of Next.js name their attributes after an older version of the semantic conventions, such as `http.method` and `http.target`, the path of the request.
- Each call to an API adds a span of the client, named after the method, with `http.request.method`, `server.address`, `server.port`, `url.full` without its query, `http.response.status_code`, and `error.type` when the call failed or the API answered 400 or more, and sends `traceparent`: the span of the API is a child of the span of the call. The image turns off the span that Next.js adds to each `fetch` (`NEXT_OTEL_FETCH_DISABLED=1` in `frontend/Dockerfile`), which this span replaces.
- A span holds a path and never a query or a fragment: the web server takes them out of the name and of each attribute of every span as it ends (`queryless.ts`). A query holds what a person or a provider put in it, such as the code and the state of `/auth/callback`, and the web server cannot count on a collector to drop it, because a project may send its traces elsewhere.
- A request of the health check, `GET /healthz`, makes no span and no data point, as in the backend: the load balancer and ECS ask every task every few seconds (`health.ts`). The spans that Next.js starts inside such a request follow the sampler, and one that follows its parent, as the default does, drops them too. The span with which Next.js loads the module of a route is dropped as well when it has no parent: for a route that was rendered at build time, as the health check is, Next.js starts it outside the request, as a trace of one span.
- The web server ends without sending what it still holds: the spans of the last seconds, and the metrics since the last export, are lost when a task stops.

| Metric | Unit | Attributes |
|---|---|---|
| `http.server.request.duration`, a histogram | `s` | `http.request.method`, `http.response.status_code`, `http.route` when the request has a route, `url.scheme`, and `error.type` when Next.js marks the request as failed |
| `http.client.request.duration`, a histogram | `s` | `http.request.method`, `http.response.status_code`, `server.address`, `server.port`, and `error.type` when the call failed |

The metric of the requests comes from the span of each request as it ends, once for each request, so while the metrics go out every span records, sampled or not, and the exporter sends the sampled ones alone.

### Its log

Each line holds `time`, `level`, `msg`, `service` (`web`), `trace_id` and `span_id` when it was written in a span, and the fields of the line. Only `frontend/src/lib/telemetry/log.ts` writes to the console or to standard output, which `lint-frontend` enforces. No line holds a token, a key, a cookie, a query, or the body of a request, which a test proves for each line. The web server writes no line for each request: the spans and the metric of the requests stand for an access log.

| `msg` | Level | Fields | When |
|---|---|---|---|
| `unexpected error` | `ERROR` | `digest`, the id that the screen shows; `error`; `method`; `path` without the query; `route`, the route of the file, such as `/rooms/[roomId]` | An error that no screen expects, such as a bug, which Next.js hands to `onRequestError` |
| `a call of an API failed` | `ERROR` | `api`, the name that the screen gives the API, such as `Facility`; `status` when an answer came; `error` | An API that did not answer in time, or answered with something that is not a problem |
| `sign-in failed` | `WARN` | `error` | The answer of the provider to a sign-in could not be used |
| `the server cannot start` | `ERROR` | `error`, the message of the setting | A setting is missing or wrong, and the process ends |

```json
{"time":"2026-12-20T11:47:43.513Z","level":"ERROR","msg":"a call of an API failed","service":"web","trace_id":"8c909d287f34678168037fa46ad8a26d","span_id":"3d1b2c5cd568476d","api":"Facility","error":"The operation was aborted due to timeout"}
{"time":"2026-12-20T11:47:43.536Z","level":"ERROR","msg":"unexpected error","service":"web","trace_id":"70b5e1a23e57c0114969d22b536717a8","span_id":"8377b732a0a5e3b9","digest":"469337623","error":"Cannot read properties of undefined (reading 'name')","method":"GET","path":"/rooms/new","route":"/rooms/new"}
```

`error` is the message of the error and those of its causes, never its other properties. Next.js also writes lines of its own that are not JSON: the lines with which it starts, and, on standard error, a line that begins with `⨯` for each error that it catches, with the message and the digest of the error. Search for those by their text.

### Follow an action from the screen

Every screen that shows a failure shows an id, after the words "If you ask for help, quote this id:" (`IdToQuote` of `frontend/src/lib/components/`):

- A problem shows its `trace_id`, 32 hexadecimal characters, whether an API answered with it or the web server made it because the API did not answer. The id finds every line of the request, in the web server and in each API that it called: choose the log group of the web server, `/<environment>/web`, and those of the contexts, and run this query. The same id opens the trace, from the request of the page to the calls of the APIs and what each did ([Find the trace of an id](#find-the-trace-of-an-id)).

  ```text
  fields @timestamp, service, msg, error | filter trace_id = "<id>" | sort @timestamp asc
  ```

- The screen of an error that no screen expects shows the digest of the error, digits that Next.js computes from the error: the browser gets no other id of the error, and never its message. The line `unexpected error` holds the digest beside the ids of the trace: run this query on `/<environment>/web`, then follow its `trace_id` as above. One error in the code gives one digest each time it happens, so the time that the person names picks the line.

  ```text
  fields @timestamp, trace_id, error, path | filter msg = "unexpected error" and digest = "<digest>"
  ```

Two failures show no id. A form whose problem maps to its fields alone shows the messages at its fields and no id, because the person can fix the input alone. An error inside a component in the browser shows the screen of an error that no screen expects without an id, and writes no line, because Next.js gives it no digest and no telemetry comes from the browser.

In the local system, `jq` does the same:

```sh
docker compose logs --no-log-prefix web facility reservation | jq -c 'select(.trace_id == "<id>")'
```

### The start

Before the server answers a request, `register` checks the settings that each request of a person who signed in needs, then the addresses of OpenTelemetry:

- `SESSION_KEY_1` and `SESSION_KEY_2`;
- `WEB_ORIGIN`;
- `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, and `OIDC_ROLES_CLAIM`;
- `OIDC_CLIENT_SECRET` and `OIDC_SIGN_OUT_URL`, which may be unset but not empty;
- `API_TOKEN_SIGNING_KEY`.

A setting that is missing or wrong ends the process with status 1, after the line `the server cannot start` with the message of the setting, so ECS shows a task that stopped with the exit code 1, and its log group holds the reason. Next.js 16 would keep a server whose `register` failed alive and answer each request with 500, so `register` ends the process itself. `next build` calls no `register`, and needs no setting.

## In AWS

In AWS, every task runs the collector of OpenTelemetry as a second container beside its process, the web server included (`infra/collector`, TPL-0035). The modules `context-service` and `web` give each process the variables that send to it:

| Variable | Value |
|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://127.0.0.1:4318`, the collector on the loopback address of the task |
| `OTEL_TRACES_SAMPLER` | `parentbased_traceidratio` |
| `OTEL_TRACES_SAMPLER_ARG` | `trace_sampling_ratio` of `infra/live/<environment>/env.hcl`: `1` in stg, `0.1` in prd |

The collector sends the spans to AWS X-Ray, at `https://xray.<region>.amazonaws.com/v1/traces`, and the metrics to Amazon CloudWatch, at `https://monitoring.<region>.amazonaws.com/v1/metrics`, in protobuf compressed with gzip. It signs each request with Signature Version 4, with the credentials of the task role, for the Region of the task. The requests go through the interface endpoints `xray` and `monitoring` of the VPC, so no task reaches either service over the internet. The lines of the log do not pass through the collector: ECS sends the output of each container to CloudWatch Logs, as before. The collector writes a line of its own only when something fails, such as a request that X-Ray or CloudWatch refused, in the streams `<process>-collector/` of the log group of the service.

X-Ray writes the spans of a process as log events, one for each span, to the log group of its service, in a stream that the module creates: `spans/api`, or `spans/<worker>` after the key of the worker in the unit, such as `spans/relay`, `spans/consumer`, or `spans/worker`, in `/<environment>/<context>`, and `spans/web` in `/<environment>/web`. The spans keep the retention of the log group, and CloudWatch Logs Insights finds the lines and the spans of a request side by side.

### The share of traces

A process keeps the traces that start in it at the ratio `trace_sampling_ratio`, which it decides from the id of the trace, and follows the decision of its caller for the others, which `traceparent` carries. So a trace is kept in every process or in none. stg keeps all of them. prd keeps a tenth, because X-Ray stores each span as a log event, charged by the gigabyte; `infra/live/prd/env.hcl` gives the arithmetic. The metrics and the lines are not sampled: every line carries its `trace_id` whether the trace was kept or not, and the metrics count every request. Change the ratio in `env.hcl`; `lint-infra-live` keeps the same keys in both environments.

### The names to look for

An alarm, a dashboard, or a person names the data with these:

| What | Name |
|---|---|
| The process of a span, `resource.attributes.service.name` | The name of the process, such as `reservation`, `reservation-relay`, or `web`: the field `service` of the lines of the same process |
| The log group and the stream of the spans | `/<environment>/<context>` and `spans/<process>`, such as `spans/relay` in `/stg/reservation`, or `spans/job-<job>` for a job of the way `task`; `/<environment>/web` and `spans/web` |
| The namespace of the metrics | None. CloudWatch keeps the metrics that arrive over OTLP without a namespace, and PromQL selects them by their names and labels |
| The name of a metric | The name in the tables of [Metrics](#metrics) and [What it sends](#what-it-sends), such as `outbox.oldest_event.age`. A name with dots is quoted inside the braces: `{"outbox.oldest_event.age"}` |
| The process of a metric | The label `@resource.service.name`, with the names of the processes above |
| An attribute of a data point | A label of the same name, such as `http.route`, or with `@datapoint.` in front |
| The account and the Region | The labels `@aws.account` and `@aws.region` |

These PromQL queries, in the Query Studio of the CloudWatch console, show the age of the oldest event that waits in the outbox of Reservation, and the duration within which 99 % of the requests of each API ended over five minutes. The SDKs send cumulative histograms, so a window needs `rate`.

```text
{"outbox.oldest_event.age", "@resource.service.name"="reservation-relay"}
histogram_quantile(0.99, sum by ("@resource.service.name") (rate({"http.server.request.duration"}[5m])))
```

An alarm on these metrics is a PromQL alarm: the threshold is part of the query, every series that the query returns breaches, and the alarm goes to `ALARM` when one has breached for the pending period ([PromQL alarms](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/alarm-promql.html), [Create an alarm using a PromQL query](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/Create_PromQL_Alarm.html), read on 2026-12-20). OTLP metrics, PromQL, and these alarms are available in Asia Pacific (Tokyo), and the AWS provider that `infra/live/providers.hcl` pins, 6.74.0, creates them with `aws_cloudwatch_metric_alarm`. The module `monitoring` creates such an alarm on the outbox of each relay ([Alarms](alarms.md#old-events-in-an-outbox)). The alarm names the metric and the process, and nothing else:

```hcl
resource "aws_cloudwatch_metric_alarm" "outbox" {
  alarm_name          = "stg-outbox-reservation-relay-age"
  evaluation_interval = 60

  evaluation_criteria {
    promql_criteria {
      query           = "max({\"outbox.oldest_event.age\", \"@resource.service.name\"=\"reservation-relay\"}) > 300"
      pending_period  = 300
      recovery_period = 300
    }
  }
}
```

A series that stops arriving does not breach: a relay that reports nothing leaves this alarm in `OK`, so the module gives each relay a second alarm on `absent(...)`, in an environment whose services run all the time ([Alarms](alarms.md#a-silent-relay)). Each PromQL alarm costs 0.10 USD a month in Asia Pacific (Tokyo) in December 2026.

### Find the trace of an id

The id that a screen shows, the `trace_id` of a line, is the `traceId` of each span of the request. Choose the log groups of the web server and of the contexts, `/<environment>/web` and `/<environment>/<context>`, and run this query in CloudWatch Logs Insights. It lists the spans of the trace in the order in which they started, with the process, the name, and the duration in milliseconds of each:

```text
fields @timestamp, @log, resource.attributes.service.name as process, name, durationNano / 1000000 as ms
| filter traceId in ["<id>", "1-<the first 8 characters of the id>-<the other 24>"]
| sort @timestamp asc
```

X-Ray writes a trace id either as it came, 32 hexadecimal characters, or in its own form, `1-` and the first 8 characters, a hyphen, and the other 24; the query matches both, until the first apply shows which ([What the first apply must confirm](deploy.md#what-the-first-apply-must-confirm)). No span is there when the trace was not kept: the lines still are.

The trace map and the trace search of the X-Ray console read trace summaries, and X-Ray indexes spans from a log group of your own as trace summaries only with Transaction Search or with a resource policy of X-Ray that lets CloudWatch Logs index them ([Sending spans to your own log group](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch-Transaction-Search-custom-log-group.html), read on 2026-12-20). The template creates neither, so Logs Insights is the way that works; whether the console opens the timeline of a trace by its id without them is for the first apply to show.

### The access log of the load balancer

The load balancer of the site writes a line for every request that reaches it, which no process sees whole: the address of the client, the URL with its query, the status of the load balancer and of the target, the times, the TLS, the user agent, and the reason of an error (TPL-0035).
CloudWatch Logs delivers the lines to a bucket of the module `web`, as the vended log `ALB_ACCESS_LOGS` ([README of the module](../../infra/modules/web/README.md)):

| What | Where |
|---|---|
| The bucket | `<environment>-web-access-logs-<account>`, the output `access_log_bucket_name` of the unit `web` |
| The objects of a day | `AWSLogs/<account>/elasticloadbalancing/<region>/<yyyy>/<mm>/<dd>/`, each compressed with gzip, a JSON object a line |
| For how long | `access_log_retention_days` of `infra/live/<environment>/env.hcl`: 7 days in stg, 30 in prd. A version that somebody deleted or overwrote goes a day later |

The delivery leaves no field out, so a line holds the full URL of the request: also the query of `/auth/callback`, with the code of a sign-in. The documentation of AWS does not say whether a field can be left out.
That code alone signs nobody in, because the web server exchanges it at once, once, and with the verifier of PKCE that never leaves the server (TPL-0030).
The address of every client is in the log too, which is personal data, so the bucket keeps the log only for as long as a look into a recent fault or attack needs it: in prd, as long as CloudWatch Logs keeps the log of the web server, so that a request of the one is in the other.

**Who may read it.** The bucket is encrypted with a key of the account, `alias/<environment>-web-access-logs`, and a role reads the log only when its policies allow `s3:GetObject` on the bucket and `kms:Decrypt` on the key.
The role that deploys has both, through `AdministratorAccess`. The role that plans the pull requests has `ReadOnlyAccess`, which lists and gets the objects but decrypts nothing, so a job of a pull request cannot read the log.
Give a person a role with both only to look into a fault, and delete a copy that you downloaded once you are done.

**Query it.** Amazon S3 Select is no longer open to new customers (Amazon S3, "Querying data in place with Amazon S3 Select", read on 2026-12-21), and the template sets up no Amazon Athena, so download the objects of a day and read them with `jq`:

```sh
bucket=<environment>-web-access-logs-<account>
prefix=AWSLogs/<account>/elasticloadbalancing/ap-northeast-1/2026/12/21/
aws s3 cp --recursive "s3://$bucket/$prefix" access-log/
gzip -dc access-log/*.gz | jq -c 'select(.elb_status_code | tostring | startswith("5"))
  | {time, client_ip, request_verb, request_url, elb_status_code, target_status_code, error_reason}'
```

The first apply of stg shows the names and the types of the fields as AWS writes them ([Deploy](deploy.md#what-the-first-apply-must-confirm)); AWS Emulator delivers no log, so no check has read one. The names in the query above are those that AWS Emulator lists for this log; a page outside AWS gives others, such as `request_line` for the method and the URL, so change the query to what the first object shows.
What the delivery costs is not settled. The price list of Amazon CloudWatch for Asia Pacific (Tokyo), as published on 2026-12-17, charges 0.38 USD for each gigabyte of logs that an AWS service delivers to S3, and names no exception for a load balancer; the announcement of the feature says that the delivery to S3 is free, and names no Region ([Amazon CloudWatch Logs now supports Application Load Balancer logs](https://aws.amazon.com/about-aws/whats-new/2026/07/amazon-cloudwatch-logs/), 2026-07-23). Count on the price list until the first bill of stg shows which holds: the usage type is `APN1-S3-Egress-Bytes`. The bucket is charged for what it stores and for the requests that write and read it, and the key 1 USD a month.

### Send the data elsewhere

`infra/collector/config.yaml` is the one place that names where the spans and the metrics go. The processes send OTLP to the collector in every case, so nothing in `backend/` or `frontend/` changes. To send the data to another backend:

1. In `infra/collector/config.yaml`, replace the exporters `otlp_http/xray` and `otlp_http/monitoring`, and the extensions `sigv4auth/xray` and `sigv4auth/monitoring`, with those of the new destination. Keep the receiver, the memory limiter, and the telemetry of the collector. `tools/scripts/images.sh` runs `validate` on the image when it builds it, so a configuration that the collector refuses stops the deployment before it pushes the image.
2. Change `tools/scripts/collector-image.sh` and its stand-in, `tools/tests/otlp-standin`, which check the paths, the headers, and the signatures that X-Ray and CloudWatch take, to check those of the new destination (`make test-collector-image`).
3. A destination outside AWS is on the internet, which a task of a context does not reach (TPL-0014): it needs a decision record that changes that, or an endpoint of AWS PrivateLink that the vendor offers. Its credentials go to the container of the collector as a secret of Secrets Manager, in the modules `context-service` and `web`.
4. Remove what X-Ray and CloudWatch needed from the modules `network`, `context-service`, and `web`:
   - the endpoints `xray` and `monitoring` of `interface_endpoints`, each charged by the hour in each zone;
   - the statements `SendSpans`, `WriteSpans`, and `SendMetrics` of the task roles;
   - the streams `spans/<process>`;
   - the variables `SPANS_LOG_GROUP` and `SPANS_LOG_STREAM` of the collector.
5. The PromQL alarms and the widgets of type `chart` of the module `monitoring` see no data once the metrics go elsewhere. Replace the module with the alarms of the new backend, or keep a second exporter to CloudWatch in the pipeline of the metrics ([Send the alarms elsewhere](alarms.md#send-the-alarms-elsewhere)).
