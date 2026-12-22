# Change an event

The JSON Schema of an event, in `contracts/events/<context>/<Name>.v<N>.json`, is its contract with the contexts that consume it (TPL-0013).
A consumer is written against one version of the schema, and it goes on reading events of that version after the publisher changes.
Two checks in `make check` guard the contract: `lint-events` checks that each schema is well formed, and `lint-events-breaking` compares each schema with its version on the base branch and fails on a change that a consumer of that version could not read.
The models named here belong to the sample contexts of the template, Facility, Reservation, and Notification; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

## The envelope

An event travels in a CloudEvents 1.0 envelope, `event.Envelope` of `backend/internal/platform/event`, whose `data` is what the JSON Schema of the event defines.
Besides the attributes of CloudEvents, the envelope carries three extension attributes (TPL-0031):

- `sequence`: the version of the aggregate that `subject` names, after the change that the event reports. `event.Sequence` writes it in 19 digits with leading zeros, so that two sequences compare as strings in the order of their changes. In the transaction of the change, the use case hands the mapping the version that the statement of the change returned, and the mapping writes it into the envelope.
- `factid`: the id of the fact that the event reports. Every envelope that reports the same fact carries the same value, while `id` identifies one envelope. A consumer deduplicates by `factid`, in its inbox.
- `traceparent`: the W3C trace context of the request that caused the change (TPL-0035). The store of events of the publisher writes it from the context of the change, the relay publishes the event in a span that is a child of it, and the consumer handles the event in a span that continues it; neither the mapping nor a use case touches it. It is optional: a consumer handles an envelope without it, or with one that W3C Trace Context does not accept, in a new trace.

The relay publishes the events of one `subject` in the order of their `sequence`: it does not publish an event while an earlier event of its subject waits in the outbox, and events of other subjects go on (TPL-0031).
The bus behind it promises no order (TPL-0013).
A consumer that keeps state stores the `sequence` with it, and drops an event whose `sequence` is lower than the one that it holds.
The `time` says when the change happened, for a person who reads it; no rule compares two of them.

## Make a change

A change that every consumer of the version can still read goes into the file of that version:

- a new property, required or not; a consumer ignores what it does not know;
- a property that becomes required;
- a changed `description`, `title`, `examples`, `$comment`, `deprecated`, or `x-personal-data`.

`reason` of `reservation.ReservationCancelled.v1` is such a change: an optional property, added to the file of version 1 when Reservation began to cancel the reservations of a retired room. A consumer that does not read it ignores it, as a Notification of before that change does. Notification now reads a missing value, from an event that Reservation published before, as no stated reason. The property lists its values in its `description` and has no `enum`, because a value added to an `enum` is a new version (`events/keyword-changed`); a consumer reads a value that it does not know as no stated reason too.

Any other change is a new version of the event:

1. Copy `<Name>.v<N>.json` to `<Name>.v<N+1>.json` next to it, change the copy, and keep the old file as it was. The type of the new version, `<context>.<Name>.v<N+1>`, names the new file.
2. Add a message for the new version to the AsyncAPI document, as [Add an event](#add-an-event) describes.
3. Publish both versions until every consumer reads the new one, and mark the old schema `"deprecated": true`, which is a compatible change. Then [move each consumer](#move-a-consumer-to-a-new-version), and [delete the old version](#delete-a-version).

## Move a consumer to a new version

While the publisher publishes both versions, both envelopes of a fact carry the same `factid`, so the inbox of a consumer that receives both acts once (TPL-0031).
Make each step a change of its own, and release it before the next:

1. Give the handler a case for the new version. The AsyncAPI document does not receive that version yet, so it has no constant: write the type as a string, such as `case "reservation.ReservationConfirmed.v2":`. The code comes before the subscription, because an event without a case ends in the dead-letter queue.
2. Add a `receive` operation for the new version to the AsyncAPI document of the consumer, next to the one for the old version, and run `make gen`. Put the new constant in place of the string. The consumer receives both versions from now on. A subscription that changed from one version to the other in one step could miss both events of a fact, because they pass the rule at different moments.
3. Take the operation for the old version out of the document, and run `make gen`. The constant goes, so write the type of the old version as a string in its case: events of that version may still wait in the queue.
4. When the queue holds no event of the old version any more, delete its case, with the struct of its data. No check notices a case that stays.

## Delete a version

A version of an event can go when no AsyncAPI document of the repository receives it any more (TPL-0031). `lint-events-breaking` fails for any other schema file of the base that is gone, and a renamed file is gone too.
The check sees the consumers of this repository alone. Ask the owner of a consumer outside it before you delete a version.

Delete these in one change:

- the integration event of that version in the mapping of the publisher, with the struct of its data, and what its tests expect;
- its message in the AsyncAPI document of the publisher;
- its schema file.

A context that stops publishing altogether deletes all of its schemas and its AsyncAPI document in the same way, after every consumer has stopped receiving its events.

## Keep personal data for a limited time

The JSON Schema of an event marks each property that holds personal data, such as a name or a mail address, with `"x-personal-data": true` (TPL-0031). A mark constrains no value, so a published version can gain one. No check finds a property that lacks its mark; review does.

A consumer that receives such an event declares for how many days it keeps the data, at the top of its AsyncAPI document:

```yaml
x-personal-data-retention-days: 14
```

`make gen` writes the number into the two files of the subscription:

- `retention_days` in `infra/subscriptions/<context>.gen.json`. The queue of the consumer and both of its dead-letter queues keep a message for that long, and for 14 days at most, the longest that SQS allows. The queue of the undelivered events counts from when the message arrived there, which can be a day after the event, the time for which the bus tries to deliver it.
- The constant `PersonalDataRetention` in `subscription.gen.go`. The worker deletes what it stored from the events after that time. No check sees a table that keeps the data for longer; review does.

In AWS, the archive of the bus holds every event for `event_archive_retention_days` of `env.hcl`, so that a person can replay it ([Send events again](redeliver-events.md)). Keep that number at or below the shortest retention of the consumers: no check compares them; review does.

A consumer that stores personal data deletes it in the form of Notification: a query that deletes the rows from before an instant, a function of `app` that calls it, and `NewPruner` in `module.go`, which hands both the function and the constant to `platform/retention`. `cmd/<context>` runs that job next to the consumer, and it deletes what is too old at its start and then once an hour.

When the rows are also the inbox of the consumer, the number has a second effect: an event whose fact is no longer there takes effect again. The queues and the rows follow one number, so a row outlives the message that brought it. Another message of the same fact can outlive the row if it was sent later: the relay published the event again, a person moved the message back from a dead-letter queue or replayed the event from the archive, or the second version of the event came later. It must then wait in the queue until the row is gone, which a number of few days makes more likely.
Two copies of the data follow numbers of their own: the automated backups of the database hold a deleted row until they expire (`backup_retention_days` of the module `database`), and the logs hold what the code writes to them (`log_retention_days` of the module `context-service`). So do not write personal data to the log, in an error either.

## What lint-events checks

`lint-events` checks every file in `contracts/events/` whose name ends in `.json`. It also checks what each AsyncAPI document receives. The schemas and the documents depend on each other, so a change to any event contract checks all of them, whatever `CHECK_SCOPE` or `CHECK_FILES` says.

- `events/file-name`: the path is `contracts/events/<context>/<Name>.v<N>.json`, with the context in lower case letters, the name in UpperCamelCase, and the version a positive integer without a leading zero.
- `events/json`: the file is one JSON value, and no key appears twice in an object.
- `events/dialect`: `$schema` is `https://json-schema.org/draft/2020-12/schema`.
- `events/compile`: the schema compiles under JSON Schema 2020-12. A `$ref` may name a file next to the schema; nothing is read from the network.
- `events/title`: `title` is `<Name>`.
- `events/description`: the schema has a `description`, and so does every property at every depth, as a string that is not blank.
- `events/type`: the schema is a JSON object, and its `type` is `"object"`.
- `events/closed`: no schema in the file sets `additionalProperties` or `unevaluatedProperties` to `false`. A consumer ignores the properties that it does not know, and a closed object would make every new property a breaking change.
- `events/required`: in every schema in the file, each name in `required` is a key of `properties` of the same schema.
- `events/examples`: `examples` has at least one entry, and each entry matches the schema, formats included.
- `events/asyncapi`: the AsyncAPI document of the context, `contracts/events/<context>.asyncapi.yaml`, has a message whose `name` is `<context>.<Name>.v<N>` and whose `payload` refers to the file with a `$ref`, directly or through a reference inside the document (`#/...`). A message is any mapping in the document that has a `name` and a `payload`.
- `events/envelope`: the payload of that message is an envelope that defines `sequence`, `factid`, and `traceparent` in its `properties`, and names the first two in its `required` (TPL-0031). The envelope is the payload itself, the schemas of its `allOf`, and the schemas that these refer to inside the document. A property of `data` does not count, and neither does a schema of `anyOf` or `oneOf`.
- `events/subscription`: each operation with `action: receive` leads to a channel of a publisher and to messages of that channel, through a `$ref` inside the document or to another document of `contracts/events/`. The `address` of the channel is `/contexts/<publisher>`, the `source` of its events, and the `name` of each message is the `type` of an event of that publisher (TPL-0031). An operation without `messages` receives every message of its channel.
- `events/personal-data`: the value of `x-personal-data` is `true`, wherever it is in the file. A value that is no personal data has no mark.
- `events/retention`: an AsyncAPI document that receives an event with a mark, in its schema or in a file that the schema refers to, has `x-personal-data-retention-days` at its top, a whole number from 1 up (TPL-0031).

"At every depth" and "in the file" mean every schema inside the schema, which these keywords hold:

- the members of `properties`, `patternProperties`, `dependentSchemas`, `$defs`, and `definitions`;
- the entries of `allOf`, `anyOf`, `oneOf`, and `prefixItems`;
- the values of `items`, `additionalProperties`, `unevaluatedProperties`, `unevaluatedItems`, `contains`, and `propertyNames`, which apply to arrays and objects;
- the values of `not`, `if`, `then`, `else`, and `contentSchema`.

## What lint-events-breaking checks

`lint-events-breaking` compares each schema in scope with the same file at the merge base of `origin/main`, or of `CHECK_BASE` when it is set, as CI does.
A schema that does not exist at the base is new, and passes. Without a base, nothing is compared.

The two versions are compared from the root, keyword by keyword, and every schema inside them by the same rules:

- `description`, `title`, `examples`, `$comment`, `deprecated`, and `x-personal-data` may change.
- `events/property-removed`: every key of `properties` at the base is still there. A new key passes.
- `events/required-removed`: every name in `required` at the base is still there. A new name passes.
- `events/keyword-changed`: every other keyword has the same value as at the base, and none is added or removed, even when the change only narrows what a value may be. Keywords that hold schemas are compared schema by schema instead of as a whole:
  - `items`, `additionalProperties`, `unevaluatedProperties`, `unevaluatedItems`, `contains`, and `propertyNames`: the schema in both versions.
  - `not`, `if`, `then`, `else`, and `contentSchema`: the schema in both versions.
  - `allOf`, `anyOf`, `oneOf`, and `prefixItems`: as many schemas in both versions, in the same order.
  - `patternProperties` and `dependentSchemas`: the same keys in both versions. `$defs` and `definitions` may gain a key.
- `events/schema-deleted`: every schema file of the base still exists at its path, unless no AsyncAPI document receives its event (TPL-0031). No schema can go while a document has a finding of `events/subscription`, because nobody can tell what that operation reads. A deleted file is never in scope, so a change that only deletes a schema fails in a run over every file, such as `make check` without a scope, which CI runs.

Each finding names the JSON pointer of the place, what it was, and what it is. The fix is a new version: publish the change as `<Name>.v<N+1>.json`, and keep the file of the old version as it was at the base.

## Add an event

1. Write the schema in `contracts/events/<context>/<Name>.v1.json`, in the form of `contracts/events/reservation/ReservationConfirmed.v1.json`, and leave the object open. It has:

   - `$schema`, `title`, `"type": "object"`, and `required`;
   - a `description` that says what happened and when the context publishes it;
   - a `description` for each property;
   - `"x-personal-data": true` on each property that [holds personal data](#keep-personal-data-for-a-limited-time);
   - an example of real data in `examples`.

   Check: `lint-events`.

2. Add the event to the AsyncAPI document of the context, `contracts/events/<context>.asyncapi.yaml`, or write the document in the form of `contracts/events/reservation.asyncapi.yaml`:

   - a message named `<context>.<Name>.v1` whose payload is the CloudEvents envelope of the context, which defines `sequence`, `factid`, and `traceparent`, and requires the first two, with `data: {$ref: ./<context>/<Name>.v1.json}`;
   - the message in the channel of the context;
   - an operation that sends it.

   Check: `lint-contracts` lints the document, and `lint-events` fails until the message refers to the schema in such an envelope.

3. In the publisher, map the domain event to its integration events, in the mapping in `internal/adapter/event/events.go`, which implements the port `EventMapping` of `app` (TPL-0031). Add a case for the domain event to the type switch of the mapping, with a struct for the data of each integration event and its type `event.Type("<context>", "<Name>", 1)`. A case returns as many integration events as the domain event has: none for a domain event that stays inside the context, which the case says with `return nil, nil`; one; or several, such as two versions of one event while consumers move from the old to the new. The mapping gives every envelope of one domain event the same new fact id and the same `sequence`, the version that the use case passes in, and builds each with `event.New`. In the tests of the mapping, pass each envelope through `eventtest.AssertMatchesContract` (`backend/internal/platform/event/eventtest`). It fails the test when the data does not match the schema of its type, formats included.

   `backend/internal/reservation/internal/adapter/event/events_test.go` is the example. It holds a sample of each type of domain event with the integration events that it expects, passes each through the mapping and `AssertMatchesContract`, and fails when the domain gains a type of event without a sample. At run time, a domain event without a case fails the change. The use case hands the envelopes to the store of events, which writes them to the outbox; neither `app` nor `adapter/postgres` reads the data of an event.

   Check: `test-go`, and `make test-integration`, which needs Docker and takes about a minute. A test of the store checks that each event carries the version of its change as its `sequence`, and a test of the relay compares the whole data of a published event with what it expects.

4. In each consumer that handles the event, read its data in the handler of the consumer in `internal/adapter/event/`, its anticorruption layer, and call a use case in the words of the consumer (TPL-0031). Hand every example of the schema to the handler in its tests. `backend/internal/notification/internal/adapter/event/events_test.go` is the example: it reads the schemas as files, so a new example reaches it. Subscribe the consumer to the event first: add a `receive` operation for it to the AsyncAPI document of the consumer, and run `make gen`, which writes the rest of the subscription ([Subscribe to events](#subscribe-to-events)).

   Check: `lint-go` fails while the handler has no case for an event that the document receives, and `test-go`.

## Subscribe to events

A new consumer subscribes without a change to the publisher (TPL-0013). It needs the following, in the form of Notification, a context without an API, or of Reservation, whose consumer runs next to its API:

1. Its AsyncAPI document, `contracts/events/<context>.asyncapi.yaml`, with a `receive` operation for each event that it consumes. Its channel refers to the channel of the publisher, such as `$ref: ./reservation.asyncapi.yaml#/channels/reservationEvents`, and each operation to a message of that channel, as in `contracts/events/notification.asyncapi.yaml`. `lint-contracts` lints it, and `lint-events` fails for an operation that leads to no event of a publisher; no check reports a consumer without a document.
   The document is the one source of what the context subscribes to (TPL-0031). `make gen` writes two files from it: `infra/subscriptions/<context>.gen.json`, with the `source` of each publisher and the `type` of each event, for the infrastructure; and `internal/adapter/event/subscription.gen.go` of the context, with a constant for each type, for its handler. `gen-check-events` fails while one of them is stale. The map of the edges, [docs/generated/edges.md](../generated/edges.md), gains a row for each version that the context receives, and `gen-check-edges` fails until `make gen` writes it. For an event with personal data, the document also declares [for how many days the context keeps the data](#keep-personal-data-for-a-limited-time), and `lint-events` fails until it does.
2. Its subscription in `infra/local/main.tf`: a call of the module `infra/modules/event-subscription` with the name of the context, the bus `module.event_bus.name`, and the `sources`, the `event_types`, and the `retention_days` of `infra/subscriptions/<context>.gen.json`. The module creates the queue `<context>-events`, its dead-letter queue `<context>-events-dlq`, the rule that sends the envelope of each selected event to the queue, and the dead-letter queue of the target of the rule, `<context>-events-undelivered`, for an event that the bus cannot deliver. `make aws-apply` applies it to AWS Emulator. In AWS, the unit of the consumer, `infra/live/_units/contexts/<context>.hcl`, reads the same file into its `subscription`; `make validate-live` builds it. An event that the context receives later needs no change to either.
3. Its handler and its command: `NewHandler` in `module.go` returns an `event.Handler`, and `cmd/<context>` runs the consumer of `platform/awsevents` with it ([Add a context](add-a-context.md), step 3). In a context with an API, `NewHandler` returns the handler of the API, so `NewEventHandler` returns the `event.Handler`, and the command runs the consumer as its mode `consumer`, as `runConsumer` of `cmd/reservation` does. The handler lives in `internal/adapter/event/`: it reads the data of each event, translates it into the words of the context, and calls a use case (TPL-0031). It switches on `receivedType(e.Type)`, the type of `subscription.gen.go`, with a case for each constant: the linter exhaustive reports an event without a case, and a case for an event that the document no longer receives does not compile. It answers an event of any other type with an error, so that the event ends in the dead-letter queue of the consumer, where a person finds it.
   The use case is idempotent through the inbox of `platform/postgres`. A table in `schema.sql` of the context holds the `factid` of each event that it handled, unique, and a query records a fact and says whether it is new, such as `INSERT ... ON CONFLICT DO NOTHING` with `:execrows`. For an effect inside the database, `postgres.HandleFact` records the fact and runs the work in one function of `Run`, and skips a fact that is there, as `RetireRoom` of Reservation does when it cancels the reservations of a retired room. For an effect outside the database, such as the mail of Notification, `postgres.ActOnFact` records the fact, acts, and commits, once: it never runs again, so the error goes back to the handler and the event comes again. A fact recorded and committed sends nothing a second time, whether it comes as the same envelope or as another version of its event.
4. Its service in `compose.yaml`, in the form of `notification`, or of `reservation-consumer`, which runs the image of the context with `command: [consumer]`, with `EVENTS_QUEUE_URL` set to `https://sqs.us-east-1.amazonaws.com/000000000000/<context>-events`: the emulator names its queues as AWS does, and answers for that URL on its own endpoint. In AWS, the unit gives every process of the context the URL of its queue in `EVENTS_QUEUE_URL`, and a context with an API runs its consumer as a worker of its unit, such as `consumer = { command = ["consumer"] }` in `workers`.

Check: `make up` starts the worker, and `make test-integration` runs its integration tests. `make smoke` covers the subscription only if its scenario waits for what the worker does, as the smoke test of the samples waits for the mail of Notification.
