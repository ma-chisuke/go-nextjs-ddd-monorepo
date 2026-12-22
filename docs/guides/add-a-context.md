# Add a context

A bounded context has the same name in the code, its contracts, the database, and the documents (TPL-0003): the API document of a context with an API, the AsyncAPI document of a context that publishes or consumes events.
Choose that name first: one lowercase word, such as `payment` for a context that takes payments, because it becomes a Go package, a schema, and the prefix of two roles.
Then decide the kind of subdomain, and whether the context answers requests or only consumes events, because these decide what to copy ([ARCHITECTURE.md](../../ARCHITECTURE.md)):

- Facility, for a supporting context with an API: transaction scripts. It also publishes an event without a domain layer: the use case that retires a room names the fact, and the row of the room keeps the version that orders the events of the room.
- Reservation, for a core context: a domain model with ports and adapters. It also has every process that a context can have: its API, the relay of the events that it publishes, and the consumer of the events of Facility, the last two as modes of its command.
- Notification, for a context without an API: a worker that consumes the events of other contexts, with transaction scripts.

The models named here belong to the sample contexts of the template, Facility, Reservation, and Notification; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

## Steps

1. Write the contracts of the context.

   For an API, write the API document `contracts/http/<context>.openapi.yaml`. Copy the parts of `facility.openapi.yaml` that every API shares: `info`, `servers`, `security` with its comment, the security scheme `bearer` with the name of the new context as the audience in its description (TPL-0030), the responses `Problem` and `Unauthenticated`, and the schemas `Problem` and `InvalidParam`. Then describe the operations, each with the answer 401.

   Name the callers of the API in `x-callers` at the root of the document, after `security`, with a comment that says who they are, as Facility does: `web` when the frontend calls the API, and each context that calls it; the kind of each follows from its name (TPL-0033). The API trusts the tokens of these callers and of no other issuer, and in AWS its security group accepts port 8080 from the groups of these callers alone (step 6). A name is `web` or a context of the repository other than this one, and it has a client of the API: the frontend imports the types of the API (step 1 of [Add a screen](add-a-screen.md)), and a context generates a client from the document (step 2). So name a caller in the same commit as its client. An API that nobody calls yet names the caller that its first client will be, and gets the client in the same commit.

   For a context that consumes events, write `contracts/events/<context>.asyncapi.yaml` in the form of `notification.asyncapi.yaml`: a `receive` operation for each event that it consumes, which refers to the channel and the message in the document of the publisher. A context that publishes events too has one document for both, as `reservation.asyncapi.yaml` sends the events of Reservation and receives `facility.RoomRetired.v1`; a context without an API has no API document. `make gen` writes the subscription of the context from this document, for the infrastructure and for its handler; [Change an event](event-changes.md#subscribe-to-events) describes the rest.

   For a context that publishes events, write its AsyncAPI document in the form of `facility.asyncapi.yaml`, which sends one event, or of `reservation.asyncapi.yaml`, which sends several, and the JSON Schema of each event in `contracts/events/<context>/`, as [Add an event](event-changes.md#add-an-event) describes.

   Check: `make check` runs `lint-contracts` on both kinds of document, which fails on an API document without `x-callers` and on a list that breaks its rules (`callers/*`), and `lint-events` on the schemas of the events and on what each AsyncAPI document receives. `lint-callers` fails on a name without a client (`callers/no-client`).

2. Copy the code of the model context to `backend/internal/<context>/`, and rename what carries the old name:

   - `module.go`, with `Deps` and `NewHandler`. The `NewHandler` of an API returns its `http.Handler`; that of a worker returns an `event.Handler` (`platform/event`), as in Notification. It hands each use case to its adapter, in the struct `UseCases` of the adapter, through `usecase.Change`, `usecase.ChangeWithoutResult`, or `usecase.Read` of `platform/usecase`, so that each use case that changes something writes the line of who did what (TPL-0035, [Add an endpoint](add-an-endpoint.md), step 6);
   - `internal/app/`: the use cases and the business errors, whose method `Refused` tells a refusal from a failure of the system, and the ports and the in-memory fakes in `app/apptest/`, in a core context and in a supporting context that has a port, such as the `Mailer` of Notification;
   - `internal/domain/`, in a core context only;
   - the type `Actor` of the context, in `domain/actor.go`, or in `app/actor.go` in a context without a domain layer: who runs a use case, a person with an id and roles or the process of a context (TPL-0030). Each use case takes it as the field `Actor` of its input;
   - `internal/adapter/http/`, in a context with an API: `oapi-codegen.yaml` unchanged, `handler.go`, whose function `actor` builds the actor of the use cases from the caller of the request, `problems.go`, and `problems_test.go`;
   - `internal/adapter/postgres/`: `schema.sql`, `queries/`, and `sqlc.yaml`, whose settings `database`, `analyzer`, and `rules`, and the rule `no-unfiltered-write` at its end, stay as they are, because `lint-sqlc` relies on them;
   - in a context that publishes events, what Reservation has for them, or Facility in a context without a domain layer (TPL-0013):
     - the facts that its events report: the domain events that the aggregate records, in `domain/events.go`, or, without a domain layer, the facts that the use case names, as Facility names `RoomRetired` in `app/events.go`. The use case hands them to the mapping with the version that the statement of the change returned, which each envelope carries as its sequence (TPL-0031); Facility keeps that version in the column `version` of the row of the room;
     - `RelayDeps` and `NewRelay` in `module.go`, which build the relay of `platform/outbox` over the outbox of the context;
     - in `internal/adapter/event/`: `events.go`, the mapping that implements the port `EventMapping` of `app` and maps each of those facts to its integration events, with its test `events_test.go` (TPL-0031); `module.go` hands it to the use cases;
     - in `internal/adapter/postgres/`: `events.go`, the store that writes the envelopes of a change to the outbox in the transaction of the change; `outbox.go` and `queries/outbox.sql`, from which the relay takes the events and the age of the oldest event that waits; and the table `outbox` in `schema.sql`, with its indexes, its `GRANT`, and its comments;
     - the integration tests of the outbox, `outbox_integration_test.go`, and the tests in `store_integration_test.go` that look at the events of each change.

   Leave out the generated `*.gen.go` files, and run `make gen`. For a context with an API, `gen-backend.sh` finds its API document from the directory `adapter/http/` and the name of the context, and writes the callers of `x-callers` into `adapter/http/callers.gen.go`, from which `NewHandler` builds the verifier of the tokens of the API with `apitoken.Trust`; when the frontend lists operations of the API in `frontend/src/lib/api/<context>.operations.yaml`, `gen-frontend.sh` writes their TypeScript types, `frontend/src/lib/api/<context>.gen.ts`. To give the context screens, follow [Add a screen](add-a-screen.md).
   Before the context depends on another, decide whether it calls the API of the other or keeps a copy that the events of the other feed, as [Depend on another context](depend-on-a-context.md) describes. To call the API of another context, add `internal/adapter/<other>/oapi-codegen.yaml` with `client: true` and `models: true`, as in Reservation's `adapter/facility/`, and list the operations that the context calls, by `operationId`, under `output-options`, in `include-operation-ids`. `make gen` reads `contracts/http/<other>.openapi.yaml` for it, and the client holds the listed operations and the types that they use alone, so a change to another operation of the other API changes nothing of the context (TPL-0033). To call one more operation, add it to the list first, and run `make gen`; `lint-callers` fails on a client without a list (`callers/no-list`), and on an `operationId` that the document does not have (`callers/unknown-operation`). The client signs a token of the process of the context for each call, with `WithRequestEditorFn(signer.Authorize("<other>"))`, as `adapter/facility/directory.go` does; `module.go` takes the `*apitoken.Signer` in its `Deps` (TPL-0030). Name the context in `x-callers` of `contracts/http/<other>.openapi.yaml` in the same commit: until then, `lint-callers` fails on the client (`callers/not-named`), and the other API refuses the tokens of the context with 401 (TPL-0033). A context that another context calls does not call a context itself: `lint-arch` fails on each client of a context whose API document names a context in `x-callers` (`arch/one-step`), and such a context keeps a copy that the events of the other feed instead (TPL-0033).
   A worker reads the data of each event in its handler in `internal/adapter/event/`, its anticorruption layer, as Notification does, and calls the use case as the process of its context, `app.ProcessActor("<context>")` or `domain.ProcessActor("<context>")`; so does the job of `NewPruner`. Its use case records the `factid` of each event that it handled in the inbox of the context, a table of its `schema.sql`, in the transaction of its effect, because delivery is at least once and a fact can come in two versions of its event (TPL-0013, TPL-0031). Of the two forms of the inbox in `platform/postgres`, take `HandleFact` for an effect inside the database, as `RetireRoom` of Reservation does: it runs in `Run`, again after a conflict. Take `ActOnFact` for an effect outside it, such as the mail of Notification: it runs once, because a second try would act twice ([Change an event](event-changes.md#subscribe-to-events)). A context with an API reads its events in the same way, and `NewEventHandler` in its `module.go` returns the handler, next to the `NewHandler` of its API, as in Reservation. A worker that stores personal data from its events also deletes it in time, through `NewPruner` in `module.go` ([Keep personal data for a limited time](event-changes.md#keep-personal-data-for-a-limited-time)).
   For a core context, add its `internal/domain` and `internal/app` to `MUTATION_PACKAGES` in `make/go.mk`, so that `test-mutation` checks that their tests notice a change to the code ([Mutation tests](mutation-tests.md)).

   Check: `make check`. `lint-arch` derives every rule from the directories, so the new context needs no configuration.

3. Write the command `backend/cmd/<context>/main.go`. Only this command may import the package of `module.go`.
   Each process, an API, a worker, or a mode, makes its logger with `logging.New` and the name of the process as its service, such as `reservation-relay`, then starts its traces and its metrics with `telemetry.Start` under the same name, and defers the function that `Start` returns, which sends the spans and the metrics that wait (TPL-0035). `Start` reads `OTEL_EXPORTER_OTLP_ENDPOINT` and the other variables of OpenTelemetry; without an endpoint, the process sends no span and records no metric. No check notices a process without telemetry: its spans, its metrics, and the ids in its log are then missing.

   - For an API, start from `cmd/facility/main.go`. It reads `DATABASE_URL`, the optional `DATABASE_READ_URL`, `HTTP_ADDR`, and `LOG_LEVEL`, and passes `apitoken.ReadPublicKeys` to `<context>.NewHandler`, which reads the public key of each caller that the API document names from `API_TOKEN_PUBLIC_KEY_1_<ISSUER>`, and one more key while a key is replaced from `API_TOKEN_PUBLIC_KEY_2_<ISSUER>`; without the first key of one of them, the API does not start. It opens the database with `postgres.OpenDB`, imports `time/tzdata`, and serves `<context>.NewHandler` with `httpserver.Run`. An API that calls another also reads its own private key, `API_TOKEN_SIGNING_KEY`, with `apitoken.ReadSigner`, as `cmd/reservation/main.go` does.
   - For a worker, start from `cmd/notification/main.go`. It also reads the queue (`EVENTS_QUEUE_URL`) and the region (`AWS_REGION`), loads the configuration of the AWS SDK with `awsconfig.Load`, and runs the consumer of `platform/awsevents` with the handler of the context inside `httpserver.RunWorker`, next to the job of `NewPruner` if the context has one. `RunWorker` also serves the health check.
   - A worker next to an API is a mode of the same command, as `relay` and `consumer` are for Reservation: pass `httpserver.Mode{Name: "<mode>", Run: ...}` to `httpserver.Main`. A context that publishes events has the relay as such a mode: start from `runRelay` in `cmd/reservation/main.go`, which also reads the bus (`EVENT_BUS_NAME`) and the region (`AWS_REGION`), and checks that the bus exists before it starts the relay. A context with an API that consumes events has the consumer as such a mode: start from `runConsumer` in the same file, which runs the handler of `NewEventHandler` as the worker of Notification runs its own.

   Check: `make check` fails when another package imports the package of `module.go` (`arch/module-import`).
   From this step until step 6, it also fails on `lint-infra-live`: each directory in `backend/cmd/`, an empty one too, needs its name in `contexts` and its units, and `contexts` names only contexts that have a command. So commit the command together with the units of step 6.

4. Give the context its schema and roles. Copy the block of Facility in `db/bootstrap.sql`, and replace `facility` with the name of the context: the roles `<context>_owner` and `<context>_runtime`, the schema that the owner role owns, the privileges of the runtime role on it, and the search path `<context>, extensions` of both roles. Add the passwords of the two roles to `db/local.sql`. Then write `schema.sql` as [Change a schema](change-a-schema.md) describes, with the `GRANT` to `<context>_runtime` on each table.

   ```sh
   make db-up        # runs both files again, and applies every schema
   make gen-db-docs  # writes docs/generated/db/<context>/
   ```

   PostgreSQL runs the two files by itself only when it creates its data directory, so on a local database that exists already, `make db-up` runs them.
   In a Git worktree, `make db-up` recreates the container that another checkout started. Run `make db-server` instead, and give the work a database of its own: `PGDATABASE=<name> tools/scripts/db.sh init` creates that database, runs the two files, and applies every schema to it.

5. Run the processes of the context in the local system: give each a service in `compose.yaml`, named as the section [Processes](../../ARCHITECTURE.md#processes) of `ARCHITECTURE.md` says. Every service of a context takes `<<: *context-service`, the image built from `backend` with the build argument `CONTEXT` set to the name of the context, the `DATABASE_URL` of its runtime role, `postgres://<context>_runtime:<context>_runtime@postgres:5432/app?sslmode=disable`, and a dependency on `postgres`.

   - The API, the service `<context>`, in the form of `reservation`, publishes its port on the loopback address: `127.0.0.1:${<CONTEXT>_PORT:-<port>}:8080`, whose variable carries the name of the context in upper case. Choose a port below 20000 that no other service publishes, as the samples did with 18081 and 18082: `make test-api-fuzz` starts APIs on ports from 20000 up, and the system hands out ports from 32768 up. For each API that it calls, the service gets its base URL, such as `FACILITY_API_URL: http://facility:8080`, and a dependency on its service. Add a row for the API to the table of ports in [Run the services locally](run-locally.md#start-the-system).
   - The environment of the API takes the public keys of every issuer of the local system, `<<: *api-token-keys`, which `tools/scripts/stack.sh` fills; which of them the API trusts, its document says. An API that calls another gets its private key, `API_TOKEN_SIGNING_KEY: ${LOCAL_API_TOKEN_SIGNING_KEY_<CONTEXT>:-}`, and the name of the context in `token_issuers` of `tools/scripts/stack.sh`, which makes its keys, and in `x-api-token-keys` at the top of `compose.yaml`, `API_TOKEN_PUBLIC_KEY_1_<CONTEXT>: ${LOCAL_API_TOKEN_PUBLIC_KEY_<CONTEXT>:-}`, as Reservation has.
   - The relay of a context that publishes events, the service `<context>-relay`, in the form of `reservation-relay`, runs the same image with `command: [relay]`. It takes the environment of `x-aws-emulator` (`<<: *aws-emulator`) and `EVENT_BUS_NAME: contexts` next to `DATABASE_URL`, mounts the volume `aws-emulator` at `/aws-emulator` for the CA, depends on `aws` too, and publishes no port.
   - The worker of a context without an API, the service `<context>`, in the form of `notification`, or the consumer of a context with an API, the service `<context>-consumer`, in the form of `reservation-consumer` with `command: [consumer]`, takes the environment of `x-aws-emulator`, the volume `aws-emulator`, the URL of its queue in `EVENTS_QUEUE_URL`, and a dependency on `aws`. In `infra/local/main.tf`, subscribe the context with `infra/subscriptions/<context>.gen.json`, as [Change an event](event-changes.md#subscribe-to-events) describes.

   Check: `make up` starts every service and waits until each is healthy, and `curl -i http://127.0.0.1:<port>/healthz` answers `204 No Content` for the API.

6. Give the context its units in AWS (TPL-0014, TPL-0015). Every environment has the same units, so each change below is made once, for stg and prd together.

   - Add the name of the context to `contexts` in `infra/live/system.hcl`. From that list, the unit `registry` creates the repository of its image, and the unit `database` the secrets of its two roles, whose passwords the task that prepares the database sets.
   - Write `infra/live/_units/contexts/<context>.hcl`: copy the unit of the model context, and change `name`. Keep what the context runs and calls: `api` for an API; `workers` for each worker, with its mode as `command`, such as `["relay"]` or `["consumer"]`, or `[]` for a context without an API; `publishes_events = true` for a publisher; and `subscription`, which reads `infra/subscriptions/<context>.gen.json`, for a context that consumes events. A context with scheduled jobs reads them from `<context>.jobs.json` beside the unit as its input `jobs`, as the unit of Reservation does ([Add a scheduled job](add-a-job.md)); a context whose jobs all run as tasks of their own needs no worker and no API. A permission beyond these goes into `iam_statements`, such as `ses:SendEmail` for Notification. Keep `calls` as every unit of the models has it, with the list that it reads, and `working_hours = local.env.working_hours`, which gives every service of the context the scheduled actions that stop and start it in an environment with working hours (TPL-0034, [Deploy](deploy.md#working-hours)).
   - Copy a `terragrunt.hcl` of the tree to `infra/live/<environment>/contexts/<context>/terragrunt.hcl`, for every environment. Every `terragrunt.hcl` is the same file.
   - The context gets a security group of its own, which its API and its workers share (TPL-0033). Its unit reads `infra/callers/<context>.gen.json`, the APIs whose documents name the context in `x-callers`, which `make gen` writes, and passes the group of each of them as `calls`: the module then lets the context reach those APIs on port 8080, and each of them accept it. Never name an API in `calls` by hand. The group of an API accepts the callers that its document names and nothing else; the unit of each caller adds the rule for that caller, so the unit of an API needs nothing for it, and a context without an API accepts nothing on 8080.
   - To call the API of another context, add a `dependency` on its unit, with `local.mocks.contexts["<other>"]` as its mock outputs, and put its `api_url` in `environment_variables`, as the unit of Reservation does for Facility. The dependency also gives the group of the other API to `calls`. A list that names an API without that dependency fails the unit, in `validate-live` and `rehearse-infra`. If the frontend calls the new API, add the dependency to `infra/live/_units/web.hcl` the same way; that unit reads `infra/callers/web.gen.json`.
   - Keep the `dependency` on the unit `keys` and the `secrets` of `api`, as in the units of the models (TPL-0030). The API then gets the public keys of the callers that its document names, and the private key of the context when the context calls an API. A worker that calls an API gets the private key too, `secrets = dependency.keys.outputs.signing_secrets[local.name]` among its settings; a worker that calls none, such as a relay, gets no key. A context that calls an API also needs its entry in `key_generations.api_token`, such as `<context> = ["1"]`, in the `env.hcl` of every environment: the one change of a context to an `env.hcl` ([Replace a key](replace-a-key.md#the-generations-of-a-key)).
   - The roles of step 4 are what the task that prepares the database creates in AWS, as the master user of Aurora, which is not a superuser. The block of Facility in `db/bootstrap.sql` makes that user a member of the owner role; keep that part when you copy it.
   - Add a `dependency` on the unit of the context to `infra/live/_units/monitoring.hcl`, with `local.mocks.contexts["<context>"]` as its mock outputs, as the unit has for the contexts of the models. The unit then gives the services, the subscription, and the relay of the context their alarms ([Alarms](alarms.md)); without the dependency it fails at `Invalid index`, in `validate-live` and `rehearse-infra`, and `rehearse-infra` fails on a service, a dead-letter queue, or a rule without an alarm, and on the target of a rule without its dead-letter queue (`rehearse/alarms`).

   ```sh
   make check                                        # lint-infra-live
   make validate-live rehearse-infra test-db-image   # Docker, about five minutes
   ```

   Check: `lint-infra-live` fails until the command in `backend/cmd/<context>/` is in `contexts`, has `_units/contexts/<context>.hcl`, and has a unit in every environment. [Deploy to AWS](deploy.md#change-an-environment) describes the rest of the tree.

7. Write the glossary, `docs/contexts/<context>/glossary.md` and `glossary.ja.md`: one table with the header `| Identifier | Term | Meaning |` (`| 識別子 | 用語 | 意味 |` in Japanese), and a row for each type that `domain` exports, or `app` in a supporting context.

   Check: `make check` fails on each exported type without a row (`arch/glossary`).

8. Write the README of the context, `docs/contexts/<context>/README.md` and its translation, in the form of those of Facility, Reservation, and Notification: what it is responsible for, its kind of subdomain and why, its API and problems or that it has none, its events, its rules, and what it needs from other contexts. Add the context to `ARCHITECTURE.md`, as its section on the bounded contexts says: a row in the table of the contexts, a place in the diagram of how they connect, and its processes in the section on the processes.

9. For a context with an API, write a page in `docs/problems/` for each new slug of `problems.go`. Then run `make i18n-stamp`.

   Give the API a block of its own in `tools/schemathesis/schemathesis.toml` when one of its operations refuses, with a status that it declares, a request that its document allows, because a JSON Schema cannot predict that answer: a request that breaks a rule across two properties, one whose `Idempotency-Key` an earlier request with another body used (422), or one whose `If-Match` is missing (428) or names an old version (412). Without the block, `make test-api-fuzz` reports each such refusal. The `title` of the block is exactly the `info.title` of the API document: Schemathesis ignores a block with another title without a warning. The blocks of Facility and Reservation in that file are the models, and [Add an endpoint](add-an-endpoint.md) step 7 says which statuses an operation adds. For an operation that takes an `Idempotency-Key`:

   ```toml
   [[project]]
   title = "<Context> API"

   # The Idempotency-Key came before with another body: <slug>, 422.
   [[project.operations]]
   include-operation-id = "<operationId>"
   checks.positive_data_acceptance.expected-statuses = ["2xx", "3xx", "401", "403", "404", "409", "422", "429", "5xx"]
   ```

   The list holds the statuses that the check accepts by default, and the status of the rule.

10. Finish:

   ```sh
   make fmt
   make check
   CHECK_SCOPE=changed make check-all
   ```

   `make check-all` runs every slow check, and takes ten minutes or more. Where one command has a limit of time, as it has for an agent, run it in parts: `make lint-sqlc lint-db-docs test-integration test-api-fuzz`, then `make validate-live rehearse-infra test-db-image`, then `make smoke`.

## What the checks tell you is missing

| Missing | The check that tells |
|---|---|
| The API document of a context with an API | `make gen` and `gen-check-api` (`gen/no-document`) |
| An operation in `handler.go` | The compiler, in `lint-go` and `test-go` |
| `x-callers` in the API document, or a list that names no caller, an unknown name, the context itself, or a name twice | `lint-contracts` (`callers/required`, `callers/unknown`, `callers/own`, `callers/duplicate`) |
| The name of a context, or of web, in `x-callers` of an API that it calls, or the client of a name | `lint-callers` (`callers/not-named` at the client, `callers/no-client` at the name) |
| The list of the operations that a client calls, or an operation of the list in the API document | `lint-callers` (`callers/no-list` at the client, or at the import of the frontend; `callers/unknown-operation` and `callers/duplicate` at the entry) |
| The public key of a caller in the environment of the API | The API, which refuses to start and names the variable; `make up` then fails |
| Generated code that is current | `gen-check-api` (`gen/missing` also for `callers.gen.go` and for `infra/callers/<caller>.gen.json`), `gen-check-sqlc`, `gen-check-api-ts` (`gen/missing` for the TypeScript types of a new list of the frontend), `gen-check-events` (`gen/missing` for the subscription of a new consumer), `gen-check-edges` (the map of the edges between the contexts, `docs/generated/edges.md`) |
| A row of the glossary, or a glossary | `lint-arch` (`arch/glossary`) |
| The actor in the input of a use case | `lint-arch` (`arch/actor-input`) |
| A translation | `lint-i18n` |
| A problem for a kind of business error, or its page | `lint-go` (exhaustive), and the test in `problems_test.go` |
| The block of `sqlc.yaml` that prepares the queries | `lint-sqlc` (`sqlc/no-db-prepare`) |
| The roles or the schema in `db/bootstrap.sql`, or the passwords in `db/local.sql` | `make db-up`, and each check of `make check-all` that applies the schema (`pgschema/apply`) |
| A `GRANT` to the runtime role | The integration tests of the context, which connect as that role (`test-integration`) |
| A comment on a table or a column, or the schema documents | `lint-db-docs` |
| The JSON Schema of an event that the context publishes, or its message in the AsyncAPI document | `lint-events` |
| The mapping to integration events, the outbox, their tests, or the relay of a context that publishes events | No check yet; review (TPL-0013). `lint-events` reads the schemas and the AsyncAPI document, not the code |
| The context in `contexts` of `infra/live/system.hcl`, the definition of its unit in `infra/live/_units/contexts/`, or its unit in an environment | `lint-infra-live` |
| An output that a unit reads and another unit does not have, or an input that a module rejects | `validate-live`, `rehearse-infra` |
| The jobs of the context in `<context>.jobs.json`, its list of jobs in `cmd/<context>`, and the mode `job` for a job of the way task | `lint-arch` (`arch/job-list`, `arch/job-lock`), `validate-live` |
| `working_hours` in the unit of the context, and the scheduled actions of its services | `rehearse-infra`: the plan of the unit, for an input without a value, and `rehearse/hours`, which reads the actions of every service of stg on the emulator |
| The `dependency` of a caller on the unit of an API that `infra/callers/<caller>.gen.json` lists | `validate-live`, `rehearse-infra` (`Invalid index` at `calls` of the unit) |
| The `dependency` of the unit `monitoring` on the unit of the context, and the alarms of its services, its dead-letter queues, and its rule | `validate-live` (`Invalid index` in `infra/live/_units/monitoring.hcl`), `rehearse-infra` (`rehearse/alarms`) |
| The entry of a caller of an API in `key_generations.api_token` of every `env.hcl`, or an entry of a name that calls no API | `rehearse-infra`, and the plan of the unit `keys`, which names each (`generations` of the module `keys`) |
| The rule that lets a caller reach an API, or a rule on port 8080 that no list names | `rehearse-infra` (`rehearse/callers`), which compares the rules of the groups of the tasks of stg on the emulator with `infra/callers/` |
| The block of an API in `tools/schemathesis/schemathesis.toml` | `test-api-fuzz`, which reports each refusal that the block would allow. A block whose `title` is not the `info.title` of the document is ignored, and no check notices it |
| The service of a process of the context in `compose.yaml`, or the row of its port in `run-locally.md` | No check yet; review. `make up`, `make smoke`, and `make e2e` start only the services that `compose.yaml` lists |
| A case in the handler of a consumer for an event that its AsyncAPI document receives | `lint-go` (exhaustive) |
| The AsyncAPI document of a consumer, or the call of `event-subscription` in `infra/local/main.tf` or the `subscription` in its unit | No check yet; review (TPL-0013). `make smoke` notices a missing subscription only if it waits for what the worker does |
| The README of the context | No check yet; review (TPL-0003) |
