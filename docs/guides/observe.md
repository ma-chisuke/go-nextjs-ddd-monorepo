# Observe the backend

Every process of the backend writes its log as lines of JSON, and sends its traces and its metrics with OpenTelemetry (TPL-0035). This guide lists the fields of a line and the metrics, shows how to find the lines of one trace, one actor, or one aggregate, and says what the record of who did what does not protect against.

## The fields of a log

`platform/logging` writes each line with `time`, `level`, `msg`, and the fields below. The names of the table of TPL-0035 are constants of `platform/logging`, such as `logging.ActorIDKey`; use them, and not the strings. `lint-go` (sloglint) fails on a key that is not snake_case, and on a known other name for a field of the table, such as `user_id`, `actor`, or `usecase`.

| Field | Content | Lines that carry it |
|---|---|---|
| `trace_id`, `span_id` | The trace and the span in which the line was written | Every line written with the context of a span |
| `service` | The process, such as `reservation`, `reservation-relay`, or `notification` | Every line |
| `event_id`, `event_type`, `fact_id` | The envelope that is published or handled (TPL-0031) | The lines of a relay and of a consumer about an event, the line of a use case that handles an event, and the lines of Notification about a mail |
| `actor_kind`, `actor_id` | Who acts: `person` and the id that the provider of sign-in gives, or `process` and the name of the context (TPL-0030) | The line of a use case, and the line `request` of a request with a valid token |
| `use_case`, `outcome` | The use case, by the name of its method or function, and how it ended: `succeeded`, `refused`, or `failed` | The line of a use case |
| `aggregate_id` | The id of what the use case changed; left out when the use case changed nothing that has an id, such as a booking that was refused | The line of a use case |
| `method`, `path`, `status`, `duration` | The request: the method, the path without the query, the status, and the time to answer in nanoseconds | The line `request` |
| `error` | The error; its text holds no token, no key, and no body of a request | Each line about a failure |
| `panic`, `stack` | The value of a panic, and the stack | The line `panic in a handler` |
| `reason` | Why a token was refused | The line `the request has no valid token` |
| `message_id`, `queue` | The message of SQS, and the URL of the queue | The lines of a consumer |
| `interval`, `batch`, `events` | The pace of a relay, and the number of events that it removed | The lines of a relay |
| `retention`, `rows` | How long a context keeps data, and the number of rows that a job deleted | The lines of the job that deletes old data |
| `addr`, `endpoint`, `variables`, `mailer`, `smtp_addr`, `region` | The setup of a process | The lines that a process writes as it starts |

The fields outside the table keep the names that the backend had before TPL-0035, even where the semantic conventions of OpenTelemetry have another name, such as `http.response.status_code` for `status`: the searches of a project may already use them.

## The line of a use case

Each use case that changes something writes one line at the level info, with the message `use case`, when it ends: the record of who did what. `module.go` of a context hands each use case to `usecase.Change` or `usecase.ChangeWithoutResult` of `platform/usecase`, with its name and a function that names the id of what it changed; a use case that changes nothing goes through `usecase.Read`, and writes no line. `lint-arch` fails on a use case that `module.go` hands to none of them, on a name that is not the name of the use case, and on an adapter that reaches a use case around `module.go` (`arch/use-case-line`).

The outcome comes from the error that the use case returned:

- `succeeded`: no error;
- `refused`: a business error whose method `Refused` says true, a rule of the domain or of a role that said no, or a request that the caller must change, such as a stale version;
- `failed`: any other error, a business error of a failure of the system such as another context that does not answer, a canceled request, or a panic.

The line is at the level info for all three outcomes: a failure also has its own line at the level error, with its `error`. A use case that a worker runs for an event names the process of the context as its actor, and the ids of the envelope.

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
| `messaging.process.duration`, a histogram | `s` | `messaging.operation.name` (`process`), `messaging.system.name` (`aws.sqs`), `messaging.destination.name`, the name of the queue, `cloudevents.event_type`, and `error.type` when the handler failed | Each worker that consumes a queue, such as `notification` |
| `outbox.oldest_event.age`, a gauge | `s` | None | Each relay, such as `reservation-relay` |

No metric carries the id of a person, of an aggregate, or of an event, or a path: each value would make a series of its own. A request for a path that the API document does not have has no `http.route`. The gauge `outbox.oldest_event.age` is the age of the oldest event that waits in the outbox, from one query of an index at each collection, and 0 when none waits. It grows while the broker refuses the events, or while an event holds up the later events of its aggregate (TPL-0031). The relay logs an error of the query, and reports no value for that collection.
