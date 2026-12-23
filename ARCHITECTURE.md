# Architecture

The map of the product: its bounded contexts and their processes, the layers inside each, the frontend that shows them, the path of a request from a screen through an API, the path of an event, the database, the environments in AWS, and the checks that keep the structure in place.
The reasons are in the decision records ([docs/adr/](docs/adr/README.md)), and the procedures in the guides ([docs/guides/](docs/guides/)).
The sample bounded contexts of the template, Facility, Reservation, and Notification, which book rooms, show each part of this map in full; `make init` removes them, and the README of a repository that it initialized says where to read them.

## Bounded contexts

- Each context is built from `backend/cmd/<context>` into an image of its own. The contexts share no code but `backend/internal/platform/`, and no data: each sees only its own schema.
- A context that needs what another holds asks the API of the other over HTTP, through a client that oapi-codegen generates from the API document of the other. An adapter of its own, `adapter/<other>`, translates the answer into its own types, so no type of the other context reaches its use cases or its domain (TPL-0005).
- The configuration of that client lists the operations that the context calls, by `operationId`, and the client holds those alone, so a change to another operation of the other API changes nothing of the context. The frontend lists the operations that it calls of each API in the same way, and its types hold those alone. So the lists say who calls which operation (TPL-0033).
- A context that another context calls does not call a context itself, so a request waits for one other context at most; the web server is no context in this rule. A context that needs more keeps a copy that the events of the other feed (TPL-0033).
- `make gen` writes the edges between the contexts into [docs/generated/edges.md](docs/generated/edges.md): who calls which operations of which API, from the lists of the clients, and who receives which versions of which events from whom, from the AsyncAPI documents (TPL-0033). [Depend on another context](docs/guides/depend-on-a-context.md) says when a context calls another and when it keeps a copy.
- A context tells the others what happened through integration events (TPL-0013), and does not know which contexts consume them. [The path of an event](#the-path-of-an-event) follows one from the change to what a consumer does with it.
- A context without an API runs as a worker (TPL-0014). A worker that consumes events reads them from the queue of its context.
- The frontend, in `frontend/`, is not a context. It shows the contexts in screens, with one feature for each, and only its server calls their APIs (TPL-0014). [The frontend](#the-frontend) describes it.
- Each context has a README and a glossary in `docs/contexts/<context>/`. It also gets a row in the table of the contexts in this section, with its kind of subdomain, what it is responsible for, and its contracts, and a place in the diagram of how the contexts connect; the first context of a repository starts both ([Add a context](docs/guides/add-a-context.md)).

<!-- init:remove:begin -->
The samples have three contexts:

```mermaid
flowchart LR
    browser["Browser"]
    web["Frontend<br/>Next.js, the one public entry"]
    reservation["Reservation<br/>core subdomain"]
    facility["Facility<br/>supporting subdomain"]
    notification["Notification<br/>supporting subdomain"]
    bus["EventBridge<br/>event bus contexts"]
    queue["SQS queue<br/>notification-events"]
    reservationqueue["SQS queue<br/>reservation-events"]
    mail["Mail<br/>Mailpit locally, Amazon SES in AWS"]
    db[("PostgreSQL 18<br/>a schema per context")]
    browser -- "pages and Server Functions" --> web
    web -- "reservation.openapi.yaml" --> reservation
    web -- "facility.openapi.yaml" --> facility
    reservation -- "GET /rooms/{roomId}<br/>through a generated client" --> facility
    reservation -- "events, through<br/>its outbox and relay" --> bus
    facility -- "RoomRetired, through<br/>its outbox and relay" --> bus
    bus -- "the rule of Notification" --> queue
    bus -- "the rule of Reservation" --> reservationqueue
    queue --> notification
    reservationqueue --> reservation
    notification -- "SMTP or SES" --> mail
    reservation -- "as reservation_runtime" --> db
    facility -- "as facility_runtime" --> db
    notification -- "as notification_runtime" --> db
```

| Context | Kind | Responsible for | Contracts |
|---|---|---|---|
| [Facility](docs/contexts/facility/README.md) | Supporting | Rooms: their names, capacities, opening hours, and time zones, and the retirement of a room | API: `contracts/http/facility.openapi.yaml`; the events that it publishes: `contracts/events/facility.asyncapi.yaml` |
| [Reservation](docs/contexts/reservation/README.md) | Core | Booking, rescheduling, and cancelling a room, without overlaps | API: `contracts/http/reservation.openapi.yaml`; the events that it publishes: `contracts/events/reservation.asyncapi.yaml` |
| [Notification](docs/contexts/notification/README.md) | Supporting | Mail to the organizer when a reservation is confirmed, rescheduled, or cancelled | No API; the events that it consumes: `contracts/events/notification.asyncapi.yaml` |

- Reservation needs the capacity, the opening hours, and the time zone of a room for each booking. It asks Facility over HTTP, through a client that oapi-codegen generates from Facility's API document, which holds the one operation that its configuration lists, `getRoom`. Its adapter `adapter/facility` translates the answer into Reservation's own `domain.Room`. When Facility fails, or does not answer within 3 seconds, the booking fails with status 503 and a `Retry-After` header. Reservation asks once for each request, before the transaction of the use case, and Facility, which Reservation calls, calls no context.
- Reservation tells Notification about bookings, reschedules, and cancellations through integration events, and does not know that Notification exists. The path of an event follows one from the booking to the mail.
- Facility tells when a room is retired through the integration event `facility.RoomRetired.v1`, through an outbox and a relay of its own. Reservation receives it in a queue of its own, and cancels the reservations of the room that have not ended; their cancellations reach Notification as any other.
- Notification has no API. It is a worker that reads the events for it from its own queue, and sends mail.
- The frontend shows Facility and Reservation, with one feature for each.

<!-- init:remove:end -->
## Processes

Each process of a context runs from the image of its context, with the command of the context or one of its modes (TPL-0014). The frontend runs from an image of its own.

| Process | Command | Service in `compose.yaml` | ECS service in AWS |
|---|---|---|---|
| The API of a context | `<context>` | `<context>` | `<context>` |
| A worker next to the API of a context, such as the relay of its outbox | `<context> <mode>` | `<context>-<mode>` | `<context>-<mode>` |
| The worker of a context without an API | `<context>` | `<context>` | `<context>-<worker>`, after the key of the worker in its unit |
| The frontend: the server of Next.js | `frontend/server.js`, the standalone server, on Node | `web` | `web` |

<!-- init:remove:begin -->
The processes of the samples:

| Context | Process | Command | Service in `compose.yaml` | ECS service in AWS |
|---|---|---|---|---|
| Facility | The API | `facility` | `facility` | `facility` |
| Facility | The relay of its outbox, a worker | `facility relay` | `facility-relay` | `facility-relay` |
| Reservation | The API | `reservation` | `reservation` | `reservation` |
| Reservation | The relay of its outbox, a worker | `reservation relay` | `reservation-relay` | `reservation-relay` |
| Reservation | The consumer of its queue, a worker | `reservation consumer` | `reservation-consumer` | `reservation-consumer` |
| Notification | The consumer of its queue, a worker | `notification` | `notification` | `notification-worker` |

The frontend reads the base URLs of the two APIs from `FACILITY_API_URL` and `RESERVATION_API_URL`.

<!-- init:remove:end -->
- `platform/httpserver.Main` runs the command of a context, a mode named by its argument (`httpserver.Mode`), or the health check (`<command> healthcheck`). A command reads its configuration from the environment, and the comment at the top of `backend/cmd/<context>/main.go` lists the variables.
- An API runs on `platform/httpserver.Run`. A worker runs on `platform/httpserver.RunWorker`, which serves `GET /healthz` next to the work, so the health check of the image watches an API and a worker the same way. The health check of a worker says only that the process runs: a worker that cannot reach its database or its broker stays healthy, logs the failure, and tries again.
- Every process of the backend writes its log as lines of JSON with `platform/logging`, whose field `service` names the process, and traces its work with OpenTelemetry through `platform/telemetry`, under the same name (TPL-0035). `telemetry.Start` sends the spans with OTLP over HTTP, in protobuf, to the endpoint that `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` names, and reads the other variables of OpenTelemetry, such as `OTEL_TRACES_SAMPLER`; without an endpoint it builds no exporter, which is the state of the local system and of the tests, and the spans and their ids exist all the same. The trace travels in `traceparent` of W3C Trace Context alone, without baggage: from a caller to an API, from an API to another API, and through the envelope of an event to its consumer. Each line of a log written in a span carries `trace_id` and `span_id` at the top level, and each problem carries `trace_id`. `telemetry.Start` sends the metrics of the process to the same collector, to the endpoint that `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` names, and records none without one: the duration of each request that an API serves and of each call to another API, of the handling of each event, and the age of the oldest event that waits in an outbox, none of them by an id. Each use case that changes something writes one line of who did what, through `platform/usecase` in `module.go`. [Observe the backend and the web server](docs/guides/observe.md) lists the fields of a log and the metrics, and shows how to find the lines of one trace, one actor, or one aggregate.
- A process that calls AWS, such as a relay or a worker, reads the configuration of the AWS SDK with `platform/awsconfig`: the region, and locally the endpoint of AWS Emulator and its CA (TPL-0017). In AWS, the SDK reaches the services at their usual names, which resolve to the VPC endpoints.
- `frontend/Dockerfile` builds the image of the frontend: the standalone output of `next build` on distroless Node. The server reads the base URL of the API of each context from a variable of its own, `<CONTEXT>_API_URL`, and the key with which it signs the tokens for the APIs from `API_TOKEN_SIGNING_KEY`. Its health check, `GET /healthz`, answers 200 and calls no API, so a context that is down does not restart the frontend. Node runs the check (`healthcheck.mjs`), because the image has no shell.
- The server of Next.js writes its log as lines of JSON in the form of the backend, through `frontend/src/lib/telemetry/log.ts` alone, and traces its work with OpenTelemetry through `frontend/src/lib/telemetry/`, under the name `web`, with the variables that the backend reads (TPL-0035). Next.js starts a span for each request, and each call to an API adds a span and sends `traceparent`, so a request of a page and the calls that it makes are one trace. Before it answers a request, `register` of `frontend/src/instrumentation.ts` checks the settings that each request of a person who signed in needs, and ends the process with status 1 when one is missing or wrong.

## Layers inside a context

The kind of subdomain decides the layers (TPL-0003, TPL-0004).

```text
backend/internal/<context>/
├── module.go          wires the adapters, the use cases, and the handler (NewHandler); only cmd/<context> imports it
└── internal/
    ├── domain/        in a core context only: the aggregates, their rules, domain events, and business errors; no I/O
    ├── app/           the use cases, their errors, and the ports, with in-memory fakes of the ports in app/apptest/
    └── adapter/
        ├── http/      in a context with an API: the operations of the generated strict server, and the table from
        │              error to problem
        ├── postgres/  schema.sql, queries/, and the code that sqlc generates; in a core context also the stores
        │              over it, which a use case receives in a transaction (store.go); in a context that publishes
        │              events also the store that writes them to the outbox (events.go) and the outbox (outbox.go)
        ├── event/     the code of events (TPL-0031): in a context that publishes, the mapping from domain events
        │              to integration events, behind a port of app; in a context that consumes, the handler, which
        │              reads the data of each event and calls a use case in the words of the context
        └── <other>/   the client generated from the API document of another context, of the operations that
                       its oapi-codegen.yaml lists, and the adapter over it
```

A core context holds the rules that the product exists for, in a domain model with ports and adapters.
The rules live in `domain`, which takes the current time and new ids as arguments, so a test of a rule is a plain function call.
The use cases in `app` load what the domain needs through ports, and `module.go` plugs the adapters into them.
A use case runs its work on the database as a function in one transaction, through a port with two entries: `Run` on the writer, which runs the function again after a conflict with another transaction, and `ReadStale` for a read that may lack the changes of the last moments (TPL-0032).
The function receives the stores of that transaction, and `platform/postgres` opens, ends, and runs it again.
A context that publishes events hands the domain events of a change, in the function of the change, to the mapping behind a port of `app`, which `adapter/event/` implements, and stores the envelopes that it returns with the change. `app` passes the envelopes on, and never reads or builds their data (TPL-0031).

A supporting context is a set of transaction scripts (TPL-0003).
It has few rules of its own, and a domain layer, with the mapping between it and the rows, would cost more than they do, so the use cases call the `Querier` that sqlc generates and map rows to the types of `app` directly.
They call it in a function that they hand to the port `Transactions` of `app`, which gives the function the queries of one transaction, or the queries that only read to `ReadStale` (TPL-0032).

The use case of a worker is not called by an operation of an API but by the consumer of its queue, through the `event.Handler` that `NewHandler` in `module.go` returns: the handler in `adapter/event/`, which reads the data of each event and calls the use case in the words of its context (TPL-0031).

Every use case takes who runs it, the actor, as the field `Actor` of its input: a person with an id and roles, and the email address of the person where the context needs it, or the process of a context (TPL-0030). The adapter that calls the use case builds it. An operation of an API builds it from the caller that the token of the request names; a handler of events and scheduled work, such as the deletion of old data, build the process of their own context. No code of `domain` or `app` reads the actor, or any other value, from a `context.Context`. Each context declares its type `Actor` in `domain`, or in `app` when it has no domain layer, and a rule by role, which lets only the people with a role run a use case, is a function of the context that the use case calls first. A rule by object, which lets only some people change one object, such as only the person who created it, is a method of the domain object that takes the actor as a value; the use case asks it as soon as it has read the object, before any other rule about the object.

`lint-arch` tells the two kinds apart by the directory `internal/domain/`: only in a context without it may `app` import its own `adapter/postgres`.

<!-- init:remove:begin -->
In the samples, Reservation is the core context, and Facility and Notification are supporting contexts:

```text
backend/internal/reservation/    core: a domain model with ports and adapters
├── module.go                    wires the adapters, the use cases, and the handler, and the relay (NewRelay); only cmd/reservation imports it
└── internal/
    ├── domain/                  the aggregate Reservation, its rules, domain events, and business errors; no I/O
    ├── app/                     one file per use case, the ports, and the errors of the use cases
    └── adapter/
        ├── http/                the operations of the generated strict server, and the table from error to problem
        ├── postgres/            schema.sql, queries/, the code that sqlc generates, the stores over it and Transactions,
        │                        which hands them to a function of a use case (store.go), the store that writes the
        │                        envelopes of a change to the outbox (events.go), and the outbox (outbox.go)
        ├── event/               the mapping from domain events to integration events, behind the port EventMapping:
        │                        the only code that knows the published contract of Reservation
        └── facility/            the client of getRoom generated from Facility's API document, and RoomDirectory over it

backend/internal/facility/       supporting: transaction scripts
├── module.go                    wires the adapters, the use cases, and the handler, and the relay (NewRelay)
└── internal/
    ├── app/                     the use cases, which call the generated queries, the facts that they publish, the port
    │                            EventMapping, and the business errors
    └── adapter/
        ├── http/
        ├── postgres/            schema.sql, queries/, the code that sqlc generates, Transactions, the store that writes
        │                        the envelopes of a change to the outbox (events.go), and the outbox (outbox.go)
        └── event/               the mapping from the facts of the use cases to integration events, behind the port
                                 EventMapping: the only code that knows the published contract of Facility

backend/internal/notification/   supporting, a worker: a transaction script
├── module.go                    NewHandler returns the event.Handler of the context
└── internal/
    ├── app/                     the use cases of Notifier, the texts of the mails, and the port Mailer
    └── adapter/
        ├── event/               the handler of the events of Reservation, the anticorruption layer: it reads their data,
        │                        and calls the use cases with a Confirmation, a Rescheduling, or a Cancellation
        ├── postgres/            schema.sql, queries/, and the code that sqlc generates; the table notifications is the
        │                        inbox of the context
        ├── smtp/                the Mailer over SMTP, to Mailpit in the local environment
        └── ses/                 the Mailer over Amazon SES, in AWS
```

Reservation holds the rules that the product exists for, and they depend on each other: the time zone of a room decides on which day a period falls, that day decides the opening hours, and an overlap can arise between two requests that arrive at the same moment.
Its use cases load what the domain needs through the ports `RoomDirectory`, `Clock`, and `IDGenerator`, and run their work on the database through the port `Transactions`, whose functions receive the stores of reservations, idempotency keys, and events. They turn the domain events of a change into integration events through the port `EventMapping`.

Facility checks a few rules, that a room opens before it closes, that its time zone exists, and that a room is retired once, and stores rows.
It has no domain layer, and publishes all the same, as TPL-0031 lets a transaction script do: the use case that retires a room names its fact, `RoomRetired`, keeps a version on the row of the room, and hands the fact to the port `EventMapping`, whose envelopes the store of events writes to the outbox of Facility in the transaction of the retirement.

Notification has one rule of its own, that each fact sends its mail once, so it is a transaction script like Facility.
It sends its mail through the port `Mailer`, so its tests use a fake in `app/apptest/`. The command picks the adapter from its environment: `adapter/smtp` when `SMTP_ADDR` is set, as in the local system, and `adapter/ses` otherwise, as in AWS.

<!-- init:remove:end -->
## The frontend

`frontend/` is a Next.js 16 app with the App Router, React 19, and TypeScript 6 (TPL-0002).
The browser talks to it alone. Its server renders the pages, runs the Server Functions of the forms, and calls the APIs of the contexts on the private network, through clients that the API documents type (TPL-0006, TPL-0014). So no API needs CORS, and no address of an API reaches the browser.

```text
frontend/src/
├── app/                         the routes: each page composes features, and wraps what reads live data in <Suspense>
│   ├── page.tsx                 the home page
│   ├── error.tsx, global-error.tsx
│   │                            the screen of an error that no screen expects, with the digest to quote
│   ├── healthz/                 the health check
│   ├── auth/                    the start of a sign-in, the answer of the provider, and the page of a sign-in that failed
│   └── _compose/                what one context gives, turned into what another needs, once a page shows two contexts
├── features/<context>/          one feature per bounded context; a feature never imports another
│   ├── server/                  the calls to the API of the context, through outcome; server-only
│   ├── actions.ts               the Server Functions of the forms
│   ├── <name>.ts                pure logic, such as reading a form and the words for each kind of problem,
│   │                            with its unit tests in <name>.test.ts
│   └── components/              server components, and the forms as client components
├── lib/
│   ├── api/                     <context>.operations.yaml: the operations that the frontend calls of an API;
│   │                            <context>.gen.ts: their types, which openapi-typescript generates from its document
│   ├── api/server/              the clients of the APIs (openapi-fetch), and outcome; server-only
│   ├── problem.ts               problems: their kind, and the messages for the fields of a form
│   ├── input.ts, zoned-time.ts  the values of a form; dates and times of day in a time zone
│   ├── components/              Field, ProblemNotice, IdToQuote, UnexpectedError, and useFocusOnProblem
│   ├── session/                 the sign-in with OpenID Connect and the session in an encrypted cookie;
│   │                            currentPerson and the calls to the provider in server/
│   ├── telemetry/               OpenTelemetry, the spans of the clients, the metrics, and the log; nothing else
│   │                            imports a package of telemetry or writes to the console
│   └── settings.ts, start.ts    the check of the settings, and the start of the server
├── instrumentation.ts           register, which runs lib/start.ts, and onRequestError, which logs an error
└── proxy.ts                     sends a person who goes to a page without a session to sign in
```

- A page is static by default, and each part that reads data of the contexts streams in behind `<Suspense>` (Cache Components). `outcome` waits for the request (`connection()`), so no data of the build reaches a static page.
- Every call to an API becomes a `Result`: the value of the answer, or a problem. An API that does not answer, or that answers with something other than a problem, becomes a problem too, so a screen shows every failure in one way. That problem carries the id of the trace of the request in `trace_id`, as the problems of the APIs do, and never the message of the error, which goes to the log under the same id. Every screen that shows a problem shows its id with `IdToQuote`, and the screen of an error that no screen expects shows the digest of the error, which the line of the log holds beside the ids of the trace (TPL-0035).
- A screen chooses its words by `problemKind`, the name of the page of the problem in `docs/problems/`, and shows the invalid parts of a request at their fields (`fieldErrors`). It never parses a title or a detail (TPL-0008).
- The forms follow the rules of the APIs. A form whose operation takes an Idempotency-Key sends one that the server makes when it renders the form. A form whose operation takes `If-Match` sends the version that the page showed, and nothing goes out without one.
- `lib/zoned-time.ts` converts dates and times of day in a time zone to and from the instants of the APIs with `Intl.DateTimeFormat`. It uses no date library, and not `Temporal`, which not every current browser has.
- A person signs in with OpenID Connect at the provider that the environment names, and the session is a cookie that the server of Next.js encrypts (TPL-0030). Every Server Function, and every page or component that calls an API, reads the session first with `currentPerson()`, which sends a person without one to sign in. `proxy.ts` does so earlier for a request for a page. Only a request with which a person goes to a page starts a sign-in: a request in the background without a session, such as a prefetch of the router, is refused, because a second sign-in would replace the state of the one that is under way (`lib/session/navigation.ts`). That state is one cookie, so of two sign-ins that a person starts in two tabs, the later one alone ends well: the earlier tab shows the page of a sign-in that failed. A product that must end both keeps the state of each sign-in under a name of its own. In the local system, the provider is a stand-in ([Run the services locally](docs/guides/run-locally.md#sign-in)).
- The server is a public client of the provider in AWS: it has no secret, and PKCE proves that a code is its own. Where the environment gives it `OIDC_CLIENT_SECRET`, as the stand-in does, it sends the secret with the code (`lib/session/client.ts`). It signs a person out at `OIDC_SIGN_OUT_URL` where the environment names one, an address that the infrastructure builds whole for Amazon Cognito, and otherwise at the `end_session_endpoint` of the discovery document. No code of the frontend names Amazon Cognito.
- No token of the provider reaches an API. For each call, the client of the API signs a token of the person who signed in (`lib/api/token.ts`): a JWT signed with ES256 with the private key of web in `API_TOKEN_SIGNING_KEY`, for the API of one context, which names the person, the email address of the person, and the roles, and ends a minute later (TPL-0030).
- The CSS is plain, with no component library: the template leaves the design system to the team that copies it.

<!-- init:remove:begin -->
In the samples, the routes are these:

```text
frontend/src/app/
├── page.tsx                     the rooms (Facility)
├── rooms/new/                   the form that registers a room (Facility)
├── rooms/[roomId]/              a room (Facility), its reservations on one day, and the form that books it (Reservation);
│                                for staff, the retirement of the room (Facility)
├── reservations/[reservationId]/
│                                a reservation (Reservation) with its room (Facility), and the forms that change it
└── _compose/                    a room of Facility, turned into the Room of Reservation
```

A booking sends an Idempotency-Key that the server makes when it renders the form. The form keeps the key with a fingerprint of the booking that went out with it, so the same booking, sent again, books once, and another booking from the same form gets a new key (`features/reservation/booking.ts`). A change sends the version that the page showed in `If-Match`; on 412, the page shows a notice and the reservation as it is now.
A person reads and enters times in the time zone of the room.

<!-- init:remove:end -->
## The path of a request from a screen

A page shows what the APIs of the contexts hold, and a person changes it with a form on the page.

<!-- init:remove:begin -->
In the samples, the page of a room shows the room and its reservations, and a person books the room with the form on that page.
The page reads the room through the facility feature, turns it into the `Room` of Reservation in `app/_compose/`, and hands it to the components of the reservation feature:

```mermaid
sequenceDiagram
    participant browser as Browser
    participant page as app/rooms/[roomId]
    participant facility as features/facility
    participant reservation as features/reservation
    participant api as The APIs
    browser->>page: GET /rooms/{roomId}
    page-->>browser: the static shell, with fallbacks
    page->>facility: getRoom(roomId), through outcome
    facility->>api: GET /rooms/{roomId} of Facility, with a token of the person
    page->>page: reservationRoom (app/_compose)
    page->>reservation: DayReservations and BookingSection(room)
    reservation->>api: GET /reservations of Reservation
    page-->>browser: the streamed parts: the room, its reservations, and the form with an Idempotency-Key
    browser->>reservation: submit: the Server Function bookRoom(state, FormData)
    reservation->>reservation: readBooking: the request, and the key to send it with
    reservation->>api: POST /reservations of Reservation, with a token of the person and an Idempotency-Key
    reservation-->>browser: redirect to /reservations/{id}, or the state of the form with the problem
```

<!-- init:remove:end -->
1. Next.js sends the static shell of the page at once: the layout, the links, and the fallback of each `<Suspense>`. The parts inside render on the server and stream in when their data is there.
2. The page reads what it shows through the feature of each context, and hands it to the components of the features. What one context gives and another needs goes through a function in `app/_compose/`, so two features never import each other.
3. Each server module calls the API through `outcome`, with the typed client of `lib/api/server/clients.ts` and a timeout of 5 seconds, and gets a `Result`. The base URL of each API comes from the environment. The client gives each request a new token of the person, which it reads with `currentPerson()`, for the API of its context.
4. A form posts to its Server Function, which anyone can post to. The function reads the session first, narrows each value of the form, and calls the API. It then goes to the next page (`redirect`), reads the page again (`refresh`), or returns the state that the form shows: the values, a message at each field, and a notice about the whole form.
5. In each API, the request takes the path of the next section.

## The path of a request

In the API of a core context, a request that changes what the context holds goes through the layers in six steps.

<!-- init:remove:begin -->
In the samples, `POST /reservations` books a room in the API of Reservation:

```mermaid
sequenceDiagram
    participant client as Client
    participant server as platform/httpserver
    participant http as adapter/http
    participant app as app
    participant facility as adapter/facility
    participant domain as domain
    participant store as adapter/postgres
    participant mapping as adapter/event
    participant db as PostgreSQL
    client->>server: POST /reservations, with a token
    server->>server: verify the token, then validate the request against the API document
    server->>http: generated route and strict handler
    http->>app: BookRoom(BookRoomInput)
    app->>domain: NewOrganizer(the id and the email address of the actor)
    app->>store: Run: Find(Idempotency-Key)
    app->>facility: Room(roomId)
    facility->>facility: GET /rooms/{roomId} of Facility, with a token of reservation, then translate
    app->>domain: Book(id, room, period, attendees, organizer, now)
    app->>store: Run: Overlaps, then Add the reservation and its key
    app->>mapping: Envelopes(the domain events, the version that Add returned)
    app->>store: Add the envelopes, in the same function
    store->>db: one transaction as reservation_runtime, run again after a conflict
    app-->>http: the reservation and its version
    http-->>client: 201 with Location and ETag
```

The use case `BookRoom` first makes the organizer from the actor, the person of the token, and refuses a process. Then it looks up the idempotency key, gets the room through the port `RoomDirectory`, a new id from `IDGenerator`, and the time from `Clock`, and calls `domain.Book`, which returns the reservation and its domain event `ReservationConfirmed`.
Then a function that `Run` runs in one transaction checks that the period is free, and adds the reservation and its idempotency key through the stores of the transaction. It turns the domain event into its integration event through the port `EventMapping`, with the version that the insert of the reservation returned, and adds the envelope to the outbox through the store of events. The exclusion constraint of `schema.sql` refuses an overlap that another request stored in the meantime, and the transaction then stores nothing.

<!-- init:remove:end -->
1. `cmd/<context>` reads its configuration from the environment (`platform/config`), the public keys of the callers of its API included (`platform/apitoken`), opens a connection pool (`platform/postgres`), and serves the handler that `module.go` wires (`platform/httpserver.Run`). The API trusts the tokens of the callers that `x-callers` of its API document names, and of no other issuer: `make gen` writes that list into `adapter/http/callers.gen.go`, from which the handler builds its verifier (TPL-0033). Without the keys of a caller, it refuses to start.
2. `platform/httpserver.NewHandler` puts the span of the server, the access log, and the recovery from panics around every request, and answers the health check `GET /healthz` itself, which needs no token, lies outside the API document, and makes no span. The span continues the trace that the header `traceparent` of the request names, or starts one, and is named after the method and the route of the operation in the API document, such as `GET /orders/{orderId}`, never after a path with an id in it (TPL-0035). Every other request needs a token in `Authorization: Bearer`, unless the document marks its operation as open (`security: []`): a JWT signed with ES256 by an issuer that the API trusts, for this API, that has not ended. Without one, the API answers 401 with [unauthenticated](docs/problems/unauthenticated.md), whose detail never says why; the log does. Then it validates the rest of the request against the API document with kin-openapi, and answers a request that the document does not allow with a problem before any code of the context runs. The caller, a person with an id, an email address, and roles, or the process of a context, reaches the operation in the context of the request, and the access log names its kind and its id in `actor_kind` and `actor_id`, never the address (TPL-0030).
3. The generated code in `adapter/http/api.gen.go` routes the request on `http.ServeMux`, decodes its parameters and body into generated types, and calls the operation in `adapter/http/handler.go`. The operation builds the actor from the caller of the request (`apitoken.CallerFrom`), maps the actor and those types to the input of the use case, and does nothing else. A request that reaches an operation without a caller is a bug, and answers 500.
4. In a core context, the use case in `app` gets what the domain needs through the ports, new ids, the time, and the answers of other contexts included. Then it runs a function in one transaction through the port `Transactions` (TPL-0032). The function reads through the stores of the transaction, calls the domain, which applies the rules and returns the result and its domain events, and stores the result together with the integration events that the mapping makes of the domain events.
5. The stores in `adapter/postgres` read and write with the queries that sqlc generated from `queries/*.sql`, and `platform/postgres` commits the transaction when the function returns nil. A write that finds its row changed since the function read it, a failure of serialization, or a deadlock makes the function run again from its read, up to three runs; after them, the API answers 409 with [too-many-conflicts](docs/problems/too-many-conflicts.md). A version that the client read and that is no longer current is a business error, which no run changes. A constraint of `schema.sql` refuses a change that conflicts with one that another request stored in the meantime, and then no event is stored either.
6. On the way back, `adapter/http/problems.go` turns a business error of `domain` or `app` into its problem, such as [forbidden](docs/problems/forbidden.md) (403) for an actor without the role that a rule by role needs, or a problem of the context, with 403, for an actor that a rule by object refuses, and `platform/httpserver.ResponseError` writes it as `application/problem+json`. Any other error goes to the log and becomes a 500 that says nothing about its cause. `problem.Write` writes every problem, those of the request validation included, and adds the id of the trace of the request as `trace_id`, which the lines of the log about the request carry as well (TPL-0035).

A request to a supporting context takes the same path, with steps 4 and 5 in one: the use case calls the generated queries itself.

## The path of an event

An event goes from the transaction of a change in its publisher to the handler of each context that consumes it.

<!-- init:remove:begin -->
In the samples, the booking of the preceding section reaches the organizer as a mail:

```mermaid
sequenceDiagram
    participant store as Reservation<br/>adapter/postgres
    participant db as PostgreSQL
    participant relay as reservation relay<br/>platform/outbox
    participant bus as EventBridge
    participant queue as SQS
    participant worker as notification<br/>platform/awsevents
    participant handler as Notification<br/>adapter/event
    participant app as Notification<br/>app
    participant mail as Mailpit or SES
    store->>db: INSERT into outbox, in the transaction of the change
    relay->>db: take the waiting events, the first of each subject (FOR UPDATE SKIP LOCKED)
    relay->>bus: PutEvents, one event per call
    relay->>db: mark them as published, and commit
    bus->>queue: the rule of Notification sends $.detail
    worker->>queue: ReceiveMessage
    worker->>handler: handle(envelope)
    handler->>app: NotifyConfirmation(the process of Notification, fact, confirmation)
    app->>db: INSERT into notifications (unique fact_id)
    app->>mail: SMTP or SES
    app->>db: commit
    worker->>queue: DeleteMessage
```

Reservation publishes the types `reservation.ReservationConfirmed.v1`, `reservation.ReservationRescheduled.v1`, and `reservation.ReservationCancelled.v1`, with the `source` `/contexts/reservation`, and its relay is the command `reservation relay`.
Facility publishes the type `facility.RoomRetired.v1` in the same way, with the `source` `/contexts/facility`, through its own outbox and its relay, the command `facility relay`.
The rule of Notification selects the three types into the queue `notification-events`, whose dead-letter queue is `notification-events-dlq`, and keeps what it cannot deliver in `notification-events-undelivered`. The worker is the command `notification`.
Its handler, in `adapter/event/`, reads the data of each event and calls a use case of `Notifier`. The use case records the fact id of the event in `notifications`, the inbox of Notification, whose unique index refuses a second record, and sends the mail through the `Mailer`.
The rule of Reservation selects `facility.RoomRetired.v1` into the queue `reservation-events`, with `reservation-events-dlq` and `reservation-events-undelivered`, and the consumer is the command `reservation consumer`. Its handler calls `RetireRoom`, which runs through `HandleFact`: in one transaction, it records the fact id in `inbox`, the inbox of Reservation, records the room in `retired_rooms`, and cancels the reservations of the room, whose events go into the outbox of Reservation and reach Notification by the path above.

<!-- init:remove:end -->
1. In the function of a change, the use case of the publisher hands the domain events of the change to the mapping, through a port of `app` that `adapter/event/` implements (TPL-0031). The mapping returns the integration events of each domain event: none for a domain event that stays inside the context, which has a case that says so, one, or several, such as two versions of one event. Each is a CloudEvents 1.0 envelope (`platform/event`) whose `type` is `<context>.<Name>.v<N>`, whose `source` is `/contexts/<context>`, and whose `data` matches the JSON Schema of the type in `contracts/events/<context>/`. The envelope carries the version of the aggregate after the change, which the statement of the change returned, as its `sequence`, and the id of the fact that it reports as its `factid`; the envelopes of one domain event share both. The use case hands the envelopes to the store of events (`adapter/postgres/events.go`), which writes them to the table `outbox` in the transaction of the change, with the `subject` and the `sequence` of each in columns of their own. The store writes the `traceparent` of the span of the change into each envelope, so that the event continues the trace of its request; neither the mapping nor the use case touches it (TPL-0035). A domain event for which the mapping has no case fails the change.
2. The relay is a mode of the command of the publisher, `<context> relay`. It runs `platform/outbox.Relay` over the outbox of the context (`adapter/postgres.Outbox`), which `NewRelay` in `module.go` builds. Once a second, it takes up to 20 waiting events in the order of their ids with `FOR UPDATE SKIP LOCKED`, so that several relays can run at once. It leaves out an event while an earlier event of the same `subject` waits, one with a lower `sequence`: the events of one aggregate leave in their order, and the events of other subjects go on (TPL-0031). It hands each event to the publisher in a span of its own, `publish <type>`, a child of the span that the `traceparent` of the envelope names, marks the published ones in the same transaction, and takes the next batch while a batch publishes events. The relay leaves the `traceparent` as it is, so a consumer continues the trace of the request too (TPL-0035). An event that the broker refuses stays in the outbox, holds up the later events of its subject, and comes again with the next look. Published events are deleted after seven days.
3. `platform/awsevents.Publisher` puts each event on the bus `contexts` with `PutEvents`, as an entry whose `source` and `detail-type` are the `source` and the `type` of the envelope, and whose `detail` is the envelope. Before the relay starts, `Publisher.Ready` checks that the bus exists.
4. The rule of each consuming context, which `infra/modules/event-subscription` creates, selects the types that it consumes by `source` and `detail-type`, and sends the `detail` alone, the envelope, to the queue `<context>-events` of the consumer. A delivery that fails is tried again for up to a day, and an event that the queue still refuses then, or refuses for good, such as for a policy that refuses the rule, goes to the dead-letter queue of the target, `<context>-events-undelivered` (TPL-0035). In AWS, the archive of the bus keeps every event for the days that `env.hcl` names, so that a person can replay it to the rule ([Send events again](docs/guides/redeliver-events.md)).
5. The worker of the consumer runs `platform/awsevents.Consumer`, which waits for messages with long polling, reads each body as an envelope, and calls the `event.Handler` of its context in a span `process <type>`, a child of the span that the `traceparent` of the envelope names; an envelope without one, or with one that W3C Trace Context does not accept, starts a new trace and fails nothing (TPL-0035). It deletes a message only after the handler returned nil. Otherwise SQS shows the message again after its visibility timeout, and moves it to `<context>-events-dlq` after five receives.
6. The handler of the consumer, in `internal/adapter/event/`, is its anticorruption layer: it reads the data of the event, translates it into the words of its context, and calls a use case as the process of its context (TPL-0030, TPL-0031). It answers an event of a type that it does not read with an error, so that the event ends in the dead-letter queue. The use case records the `factid` of the event in the inbox of its context, a table of its schema that is unique on the fact id, in the transaction of its work, and skips a fact that is there. `platform/postgres` offers two forms: `HandleFact` for an effect inside the database, a function of `Run` that runs again after a conflict, and `ActOnFact` for an effect outside it, such as a mail, which records the fact, acts, and commits, once. A second delivery of the fact, as the same envelope or as another version of its event, finds the record and does nothing.
7. Next to the consumer, the worker runs `platform/retention.Pruner`, which `NewPruner` in `module.go` builds over a use case of the context, which runs as the process of the context. At its start and then once an hour, it deletes what the context stored from the events longer ago than it may keep their personal data. The AsyncAPI document of the context declares that time, and the queue and its dead-letter queue follow the same number (TPL-0031).

Delivery is at least once, and events can arrive out of order, so every consumer is idempotent (TPL-0013). A consumer that keeps state compares the `sequence` of the events of one `subject`, and the `time` of an envelope is for a person who reads it (TPL-0031).
In AWS, the bus and the queues come from the same modules as locally, through the unit `platform` and the unit of each consuming context, `contexts/<context>` ([Infrastructure](#infrastructure)); in the local environment, Terraform applies them to AWS Emulator (`infra/local/`, TPL-0015, TPL-0017).

Scheduled work takes the same path from step 5 on (TPL-0036). At the time of a job, a schedule of Amazon EventBridge Scheduler puts the envelope of an invocation, of the type `<context>.job.<job>`, on the queue of its context, with a retry policy of its own and the dead-letter queue `<context>-jobs-undelivered` (`infra/modules/job-schedules`). The consumer hands it to the handler of the job that `cmd/<context>` names in its list of jobs (`platform/job`), and answers an invocation of a job that the list does not name with an error, so that it ends in the dead-letter queue. The handler runs a use case as the process of its context, which records the fact of the invocation and takes the lock of the job in one transaction (`platform/postgres.RunJob`): a second delivery of the invocation does nothing, and a run while another holds the lock ends at once and says so in its log. Next to the consumer, the worker of such a context runs a second `platform/retention.Pruner`, which deletes from the inbox the facts of the invocations of its jobs once no delivery of them can come, after `job.InvocationRetention`, 29 days, and keeps the facts of events.
That is the first way of TPL-0036, for a job whose run ends in seconds. A job of the second way, for a long run, has a task of ECS of its own: its schedule starts a task of the task definition `<environment>-<context>-job-<job>` (`infra/modules/context-service`), which runs the mode `job <job>` of the command of its context. The mode, `platform/job.RunTask`, holds the lock of the job for the whole run, a session lock of `platform/postgres.HoldJobLock`, runs the handler of the job once, and ends with the status 0 when the work is done or another run holds the lock, and with another status when it failed. Such a run has no envelope and leaves no fact in an inbox: its use case decides by its data what is left to do, so it is safe to run twice. The run is one span, `run <context>.job.<job>`, which begins a new trace, so the lines of its log carry the ids of that trace. The rule `<environment>-job-failed` of `infra/modules/monitoring` sends each task of such a job that failed to the topic of the alarms ([Alarms](docs/guides/alarms.md#a-job-failed)).
The file `infra/live/_units/contexts/<context>.jobs.json` gives each job its schedule and its way, for the unit and for the local system; locally, AWS Emulator invokes the schedules of the first way too, and `make job` puts the message of one on the queue at once, without waiting for its time, or runs the mode of a job of the second way in a container ([Run the services locally](docs/guides/run-locally.md#run-a-job), [Add a scheduled job](docs/guides/add-a-job.md)).
<!-- init:remove:begin -->
With the samples, Reservation has the job `remind-organizers`, every five minutes: it reminds the organizer of each confirmed reservation that starts within the next 30 minutes, once for each start, with the event `reservation.ReservationReminderDue.v1`, which Notification turns into a mail.
It also has the job `summarize-usage` of the second way, every night at 03:00 in Tokyo: it writes the usage of each room on each of the seven days of UTC before the run, the number of the confirmed reservations that start on the day and the minutes that they hold the room, into the table `room_usage`, which nothing reads yet.
<!-- init:remove:end -->

## The database

One PostgreSQL 18 database holds every context (TPL-0009). `db/bootstrap.sql` creates for each context what pgschema does not manage: the schema `<context>`, the owner role `<context>_owner`, which owns the schema and as which pgschema runs, and the runtime role `<context>_runtime`, as which the service connects. The tables come from the `schema.sql` of the context.

- The runtime role may use its own schema, and the `schema.sql` of the context grants it `SELECT`, `INSERT`, `UPDATE`, and `DELETE` on each table. It has no privilege in another schema, cannot change its own, and nobody may create objects in `public`.
- Each role of a context has the search path `<context>, extensions`, so no SQL names a schema. Extensions live in the schema `extensions`.
- The `schema.sql` of a context is its desired state. pgschema applies it to a database (`make db-apply`), sqlc reads it to type the queries (`make gen`), and tbls writes `docs/generated/db/<context>/` from it (`make gen-db-docs`).
- Locally, `compose.yaml` runs PostgreSQL on `127.0.0.1:15432`, and `db/local.sql` gives each role its own name as its password. The local system uses the database `app`, and the integration tests a database of their own, `app_test`, on the same server.
- In AWS, the database is Aurora PostgreSQL. Before each deployment, a task runs the image of `db/Dockerfile` as the master user, which is not a superuser: it runs `db/bootstrap.sql`, sets the password of each role from its secret in Secrets Manager, and applies every `schema.sql` (TPL-0016).

<!-- init:remove:begin -->
The parts of the samples:

| Part | Facility | Reservation | Notification |
|---|---|---|---|
| Schema | `facility` | `reservation` | `notification` |
| Owner role: owns the schema; pgschema runs as it | `facility_owner` | `reservation_owner` | `notification_owner` |
| Runtime role: the service connects as it | `facility_runtime` | `reservation_runtime` | `notification_runtime` |
| Tables, from `schema.sql` | `rooms`, `outbox` | `reservations`, `idempotency_keys`, `outbox`, `retired_rooms`, `inbox` | `notifications`, its inbox |

The extension `btree_gist`, which the exclusion constraint of Reservation needs, lives in the schema `extensions`.

<!-- init:remove:end -->
## Infrastructure

`infra/` holds the Terraform of the environments in AWS, stg and prd, and of the local environment (TPL-0015).
Nothing has been applied to AWS yet: the modules are tested against a mock of the AWS provider, every unit is validated, and the units of stg are rehearsed on AWS Emulator. [Deploy to AWS](docs/guides/deploy.md) prepares an account, and lists what the first apply must confirm.

### What runs in an account

Each environment is an AWS account of its own, with the same parts.
A VPC holds the one load balancer and a NAT gateway in its public subnets, the services on ECS on Fargate, with Service Connect, and the VPC endpoints of the AWS services in its private subnets, and Aurora PostgreSQL 18 in its database subnets.
The event bus of EventBridge, the queues of SQS, and the user pool of Amazon Cognito lie outside the VPC.

<!-- init:remove:begin -->
In the samples:

```mermaid
flowchart LR
    browser["Browser"]
    subgraph vpc["VPC of one environment"]
        subgraph public["Public subnets"]
            alb["Load balancer<br/>HTTPS, the one public entry"]
            nat["NAT gateway<br/>the one way out, for web"]
        end
        subgraph private["Private subnets: ECS on Fargate, with Service Connect"]
            web["web<br/>Next.js"]
            facility["facility<br/>API"]
            reservation["reservation<br/>API"]
            facilityrelay["facility-relay"]
            relay["reservation-relay"]
            consumer["reservation-consumer"]
            worker["notification-worker"]
            endpoints["VPC endpoints<br/>ECR, S3, Logs, Secrets Manager,<br/>ECS agent, EventBridge, SQS, SES,<br/>X-Ray, CloudWatch"]
        end
        subgraph data["Database subnets"]
            aurora[("Aurora PostgreSQL 18<br/>a schema per context")]
        end
    end
    bus["EventBridge<br/>bus contexts"]
    queue["SQS<br/>notification-events"]
    reservationqueue["SQS<br/>reservation-events"]
    ses["Amazon SES"]
    telemetry["AWS X-Ray, Amazon CloudWatch<br/>spans and metrics"]
    cognito["Amazon Cognito<br/>user pool, managed login"]
    browser -- "HTTPS" --> alb
    browser -- "sign-in" --> cognito
    web -- "HTTPS, OpenID Connect" --> nat
    nat --> cognito
    alb --> web
    web -- "http://facility:8080" --> facility
    web -- "http://reservation:8080" --> reservation
    reservation -- "http://facility:8080" --> facility
    facility --> aurora
    reservation --> aurora
    facilityrelay --> aurora
    relay --> aurora
    consumer --> aurora
    worker --> aurora
    facilityrelay -- "PutEvents" --> endpoints
    relay -- "PutEvents" --> endpoints
    worker -- "ReceiveMessage, SendEmail" --> endpoints
    consumer -- "ReceiveMessage" --> endpoints
    endpoints --> bus
    bus -- "the rule of Notification" --> queue
    bus -- "the rule of Reservation" --> reservationqueue
    endpoints --> queue
    endpoints --> reservationqueue
    endpoints --> ses
    endpoints --> telemetry
```

The diagram leaves out the task that prepares the database before each deployment, the collector beside each process, which sends the spans and the metrics through the endpoints, the image repositories, the logs in CloudWatch Logs, and the roles of GitHub Actions.

<!-- init:remove:end -->
- Each process of `compose.yaml` runs as an ECS service, from the same image and with the same command: the API of a context is the service `<context>`, and each worker the service `<context>-<worker>` ([Processes](#processes)). The services of a context share one task execution role and one task role, and the task role allows only what the context calls (TPL-0014).
- Every task, those of web included, runs the collector of OpenTelemetry (`infra/collector`) as a second container, essential as the process is. The process sends its spans and its metrics to it on the loopback address of the task, and the collector sends them on, signed with the task role, to AWS X-Ray and Amazon CloudWatch through their VPC endpoints. X-Ray writes the spans to the log group of the service, beside its lines. `trace_sampling_ratio` in `env.hcl` is the share of the traces that the processes keep: all of them in stg (TPL-0035, [Observe the backend and the web server](docs/guides/observe.md#in-aws)).
- Only the load balancer of the module `web` can be reached from the internet. The APIs have no load balancer and no public address: a service calls an API through ECS Service Connect at `http://<context>:8080`, the address that it has in Docker Compose (TPL-0014).
- Each context has a security group of its own, which its API and its workers share, and the web tasks have theirs. The API of a context accepts port 8080 from the groups of the callers that `x-callers` of its document names, and from no other, so a task of web or of a context, its relay and its worker included, reaches only the APIs whose documents name web or that context (TPL-0033). The group that every task joins, from the unit `platform`, reaches the endpoints of the VPC alone.
- The tasks reach the AWS services through VPC endpoints. The private subnets have a route to the internet through one NAT gateway, for the web tasks alone: they sign a person in at Amazon Cognito, whose domain no VPC endpoint serves (TPL-0030). The group of the web tasks allows HTTPS to any address, and no other security group names an address range outside the VPC (TPL-0014).
  The policy of each endpoint lets through a principal of the account calling on a resource of the account, and the gateway endpoint of Amazon S3 also the reading of the layers of the images that Amazon ECR keeps in a bucket of AWS, so a task can reach no resource and use no credentials of another account (TPL-0033, [README of the module](infra/modules/network/README.md)).
- Each service gets `DATABASE_URL` from the secret of its runtime role in Secrets Manager, and `DATABASE_READ_URL`, the reader endpoint, while the cluster has a reader (TPL-0032). The cluster is Aurora Serverless v2 from 0 ACU in stg, which pauses while no task runs, and two provisioned instances in prd (TPL-0016).
- In an environment with working hours, `working_hours` of `env.hcl`, every service has a scalable target of Application Auto Scaling and two scheduled actions: one stops its tasks at the end of the hours, every day, and one starts them at the start. stg works from 08:00 to 20:00 in Tokyo on the working days, and prd has no working hours (TPL-0034, [Deploy to AWS](docs/guides/deploy.md#working-hours)).
- The web server gets the secrets of its sessions and its private key, and the API of each context the public keys of the callers that its document names, from the unit `keys`, each as a secret of Secrets Manager. The execution role of each service reads the secrets of its tasks alone, so no task reads the private key of another caller (TPL-0030, [Replace a key](docs/guides/replace-a-key.md)).
- The unit `identity` creates the provider of OpenID Connect: a user pool of Amazon Cognito with managed login at a prefix domain of Amazon Cognito, the public client of the web server, and a group for each role, which Amazon Cognito lists in the claim `cognito:groups`. The unit of web gives its tasks the issuer, the client, that claim, the origin of the site, and the address of the sign-out from the outputs of `identity` (TPL-0030, [README of the module](infra/modules/identity/README.md)). An operator gives a person a role by hand ([Deploy to AWS](docs/guides/deploy.md#after-the-first-apply)).
- The unit `platform` creates the event bus with its archive, and the unit of each consuming context its queue, its dead-letter queue, its rule, and the dead-letter queue of the target of the rule, with the modules that the local environment applies too (TPL-0013, TPL-0035). The local environment has no archive.
- The load balancer writes its access log through CloudWatch Logs to a bucket of the module `web`, encrypted with a key of the account, which keeps it for the days that `env.hcl` names ([Observe](docs/guides/observe.md#the-access-log-of-the-load-balancer)).
- The unit `monitoring` creates the alarms of the environment, one dashboard, and the topic of Amazon SNS that every alarm notifies, encrypted with a key of the account; `alarm_subscribers` in `env.hcl` names who subscribes to the topic. It reads what each alarm watches from the outputs of the other units, and owns nothing of them. Its module is the part of the monitoring that depends on CloudWatch, which a project that sends its data elsewhere replaces (TPL-0035, [Alarms](docs/guides/alarms.md)).

### The units

`infra/live/<environment>/` holds the same units in every environment, and Terragrunt applies each with its own state (TPL-0015).

| Unit | Module | What it creates |
|---|---|---|
| `ci` | `github-oidc` | The roles that GitHub Actions assumes: `github-plan`, `github-deploy`, and in stg `github-smoke`, for the smoke test (TPL-0018) |
| `network` | `network` | The VPC, its public, private, and database subnets, the endpoints of the AWS services, and the NAT gateway of the web tasks |
| `registry` | `registry` | A repository in Amazon ECR for each image: one for each context, `web`, `db`, and `collector` |
| `database` | `database` | The Aurora cluster, the secrets of the roles of each context, and the task that prepares the database |
| `platform` | `platform` | The ECS cluster, the namespace of Service Connect, the event bus with its archive (`event-bus`), and the security group of the services |
| `keys` | `keys` | The secrets of the sessions of the web server, and the key pair of each caller of an API: a secret for each generation in `key_generations` of `env.hcl`, and for each half of a pair (TPL-0030) |
| `contexts/<context>` | `context-service` | The services, the roles, the logs, the security group, and the subscription (`event-subscription`) of one context, and the rules that let it call the APIs that it may call |
| `identity` | `identity` | The user pool of Amazon Cognito, its domain with managed login, the client of the web server, and a group for each role (TPL-0030) |
| `web` | `web` | The service of Next.js, the public load balancer, the bucket of its access log, its certificate, its DNS record, and the rules that let the server call the APIs that it may call |
| `monitoring` | `monitoring` | The alarms of the environment, its dashboard, the topic that the alarms notify with its key, and the rule that sends a failed deployment of ECS to the topic (TPL-0035) |

- Every `infra/live/<environment>/<unit>/terragrunt.hcl` is the same file. What a unit creates is in `infra/live/_units/<unit>.hcl`, what an environment is in its `env.hcl`, and what all share in `infra/live/system.hcl`, such as the list of contexts.
- `infra/live/root.hcl` gives every unit its state in S3, a provider that accepts only the account of its environment, and the providers of `infra/live/providers.hcl` with the checksums of `providers.lock.hcl`.
- `infra/callers/<caller>.gen.json` holds the APIs that `web` and each context may call, which `make gen` writes from `x-callers` of the API documents (TPL-0033). The unit of the caller reads its file, takes the group of each API from the unit of that context, on which it depends for the address of the API already, and creates both rules of each call: the egress of its own group and the ingress on the group of the API. So the unit of an API needs nothing of its callers, and is applied before them.

### A deployment

The workflow `Deploy` runs `make deploy ENV=stg` and the smoke test of stg after each merge into `main`, then `make deploy ENV=prd` after a reviewer approved the job (TPL-0018). A deployment does five things, in this order (`tools/scripts/infra.sh`):

1. It applies the unit `registry`, then builds and pushes each image whose tag the registry does not hold. The tag is a hash of the files that the image is built from (`tools/scripts/images.sh`).
2. It applies the units `network`, `database`, and `platform`.
3. It runs the task that prepares the database, and waits for it: `db/bootstrap.sql` as the master user, the passwords of the roles, and the `schema.sql` of every context with pgschema (TPL-0010). The schema changes while the old code still runs.
4. It applies every unit. Only the services whose image changed get a new task definition and restart, and ECS rolls back a deployment whose tasks do not become healthy.
5. It waits until every service of the cluster is steady on the deployment that step 4 started, for 15 minutes at most, and fails otherwise: also when ECS rolled a service back, which leaves the service quiet on its old tasks (`tools/scripts/infra-steady.sh`, TPL-0035).

Outside the working hours of stg, step 4 sets every service back to its count, so a deployment starts the tasks, and step 5 waits for them; they run until the next end of the hours (TPL-0034).

The smoke test of stg, `make smoke-deployed ENV=stg`, follows (TPL-0035, `tools/scripts/smoke-deployed.sh`): it creates a user in the user pool for the run, runs the scenarios of `frontend/e2e/` tagged `@deployed` in a browser through the public entry of stg as that user, deletes the user, and waits for the line of the log of each context that records the sending of a mail that the scenarios expect. The mails go to the mailbox simulator of Amazon SES. The job of prd needs the job of stg, so prd waits for the smoke test, and then for the approval; prd runs no smoke test ([Deploy to AWS](docs/guides/deploy.md#the-smoke-test)).

On a pull request, the workflow `Plan` runs `make infra-plan` for stg and for prd, as a role that can read and cannot change.

### The local environment

| Path | What it is |
|---|---|
| `infra/modules/event-bus` | The EventBridge bus that carries the integration events of every context |
| `infra/modules/event-subscription` | The subscription of one consuming context: its queue, its dead-letter queue, and the rule that selects its events into the queue |
| `infra/local/` | The root that applies both modules to AWS Emulator: the bus `contexts`, and the subscription of each consuming context. It accepts only an endpoint on this machine |
| `infra/subscriptions/` | What each consuming context subscribes to, which `make gen` writes from its AsyncAPI document (TPL-0031). `infra/local/` and the unit of the context read the same file |
| `infra/local/aws-emulator/` | The Dockerfile of the image of AWS Emulator, with the public key that checks its package |

`make up`, `make smoke`, and `make e2e` apply `infra/local/` with `tools/scripts/aws.sh apply` (`make aws-apply`), in the Region `us-east-1` of the emulator. `make rehearse-infra` applies the units of stg to the same emulator, in `ap-northeast-1`, and leaves the local system alone (TPL-0017).

<!-- init:remove:begin -->
In the samples, Notification is the one consuming context: the unit `contexts/notification` and `infra/local/` create its subscription.
The unit `contexts/reservation` lets Reservation call Facility, and the unit `web` lets the server call both APIs; the group of Notification accepts nothing on 8080.

<!-- init:remove:end -->
## Rules and what enforces them

Each rule below holds because a check fails when a change breaks it.
`make check` runs in seconds without the network; `make check-all` adds the checks that are slow or need the local PostgreSQL and AWS Emulator, and CI runs it.

| Rule | What enforces it | Fails in |
|---|---|---|
| A context imports no package of another context (TPL-0005) | The Go compiler, for the packages under `internal/<context>/internal/`; `lint-arch` rule `arch/context-import`, for every package and every test | `make check` |
| Only `cmd/<context>` imports the package of `module.go` (TPL-0005) | `lint-arch` rule `arch/module-import` | `make check` |
| `platform/` knows no context (TPL-0004) | `lint-arch` rule `arch/platform-import` | `make check` |
| Only `platform/` imports OpenTelemetry beyond its API (`otel`, `trace`, `attribute`, `codes`): its SDK, its exporters, its propagators, and its instrumentation, and only `platform/` imports a kit of a vendor of monitoring, such as X-Ray, CloudWatch, Datadog, or New Relic; the code of a context names no vendor (TPL-0035) | `lint-arch` rule `arch/telemetry-import`, for every package outside `platform/`, tests and commands included | `make check` |
| A request, the calls of its API to other APIs, the events that it causes, their publication, and their handling share one trace, and each line of a log written in a span carries the ids of the trace and of the span (TPL-0035) | The tests of `platform/telemetry`, `platform/logging`, `platform/outbox`, and `platform/httpserver`, with an exporter in memory (`telemetrytest`); the test of each client of another API; the integration tests of `platform/awsevents` and of the relay of each publisher | `make check`, `make check-all` |
| A call of slog passes the context wherever a context is in scope, so that its line carries the ids of the trace (TPL-0035) | sloglint, `context: scope` (`lint-go`) | `make check` |
| The key of each field of a log is snake_case, and a field of the table of TPL-0035, such as `actor_id`, has no other name (TPL-0035) | sloglint, `key-naming-case` and `forbidden-keys` (`lint-go`) | `make check` |
| Each use case that changes something writes one line of who did what with its outcome, and a use case that changes nothing writes none (TPL-0035) | `lint-arch` rule `arch/use-case-line`, for each use case of `app` and each call of one outside `module.go`; the tests of `platform/usecase` and of the module of each context | `make check`, `make check-all` |
| A log holds no token, no query, and no body of a request, and the error of an adapter does not quote the address of a person that it was given (TPL-0035) | The tests of `platform/httpserver` (`secrets_test.go`), and the tests of each adapter that is given an address, such as a mailer | `make check` |
| A process sends its metrics only to an endpoint that its environment names, no metric carries an id, and a relay reports the age of the oldest waiting event (TPL-0035) | The tests of `platform/telemetry` and `platform/outbox`, with a reader in memory (`telemetrytest.Metric`); the integration test of the outbox of each publisher | `make check`, `make check-all` |
| Dependencies point inward, from `adapter` to `app` to `domain`, and adapters do not import each other (TPL-0004) | `lint-arch` rule `arch/layer` | `make check` |
| The domain does no I/O and reads no clock (TPL-0004) | `lint-arch` rules `arch/domain-purity`, an allow-list of standard library packages, and `arch/domain-clock`, against `time.Now` and the like | `make check` |
| Each operation of an API document has a handler with the right types (TPL-0006) | The Go compiler, through the strict server interface that oapi-codegen generates | `make check` |
| Generated code is what the generators write from the sources now (TPL-0007, layer 2) | `gen-check-api` for oapi-codegen, `gen-check-sqlc` for sqlc, `gen-check-api-ts` for openapi-typescript, on each API document that Redocly CLI cut down to the operations that the frontend lists | `make check` |
| A call of the frontend that the API document does not allow fails, in its path, its parameters, or its body (TPL-0007, layer 1) | The TypeScript compiler, on the types that openapi-fetch takes from the generated `paths` (`lint-frontend-types`) | `make check` |
| No HTTP route exists outside the API document (TPL-0007, layer 3) | `lint-arch` rule `arch/route-registration`: only generated code and `platform/httpserver` register routes | `make check` |
| A request that breaks the API document reaches no handler (TPL-0007) | The request validation of `platform/httpserver`, with kin-openapi | Run time |
| A request without a valid token reaches no handler, and an API without the keys of each caller that its document names does not start (TPL-0030) | `platform/httpserver` and `platform/apitoken`, with golang-jwt; their tests prove each refusal | Run time, `make check` |
| An API trusts the tokens of the callers that `x-callers` of its document names, web or a context other than its own, and of no other issuer; a context or the frontend that has a client of an API is named in its document, and each name has a client (TPL-0033) | `lint-contracts`, rules `callers/required`, `callers/unknown`, `callers/own`, and `callers/duplicate`; `lint-callers`, rules `callers/not-named` and `callers/no-client`; `gen-check-api` for the generated list; the API tests of each context, which refuse a token of an issuer that the document does not name | `make check` |
| A client holds the operations that its caller lists by the `operationId`s of the API document, and no other, and the frontend calls no operation that it does not list (TPL-0033) | The list of each client, `output-options.include-operation-ids` of its `oapi-codegen.yaml` or `frontend/src/lib/api/<context>.operations.yaml`; `lint-callers`, rules `callers/no-list`, `callers/unknown-operation`, and `callers/duplicate`; `gen-check-api` and `gen-check-api-ts` for the generated clients and types; the TypeScript compiler, for a call of an operation that the list of the frontend does not name (`lint-frontend-types`) | `make check` |
| A context that another context calls does not call a context itself (TPL-0033) | `lint-arch` rule `arch/one-step`, for each client `adapter/<other>/oapi-codegen.yaml` of a context whose API document names a context in `x-callers`; it reads both through `tools/internal/callers` | `make check` |
| The map of the edges between the contexts, `docs/generated/edges.md`, is what `make gen` writes from the lists of the operations of the clients and from the AsyncAPI documents (TPL-0033) | `gen-check-edges`, which names the first line of the map that differs | `make check` |
| Every operation of an API document needs the token, unless it says `security: []`, and answers 401 when it does (TPL-0030) | Redocly CLI, rules `rule/token-required`, `rule/token-requirement`, and `rule/token-answer` (`lint-contracts`) | `make check` |
| Each response matches the API document: its status, its headers, and its body, problems included (TPL-0007, layer 4) | `platform/apitest`, the client of the API tests, which validates every response with kin-openapi | `make check` |
| Every problem carries the id of the trace of its request in `trace_id` (TPL-0008, TPL-0035) | `problem.Write`, the one place that writes a problem; `platform/apitest`, which fails a problem without the id, in the API tests and in the smoke test; the schema `Problem` of each API document, which requires it | `make check`, `make check-all` |
| Each answer to a request generated from an API document has a status that the operation declares, with the media type, headers, and body that the document gives; no request gets a 5xx, and none that the document allows is refused as unreadable or invalid (TPL-0007, layer 5) | Schemathesis, against the APIs built from the checkout (`test-api-fuzz`) | `make check-all` |
| Each business error has a problem of its own, and each problem a page in `docs/problems/` (TPL-0008) | The linter exhaustive on the switches of `problems.go`, and the test in `problems_test.go` | `make check` |
| Error responses in the API documents are `application/problem+json` (TPL-0008) | Redocly CLI, rule `rule/problem-details-only` (`lint-contracts`) | `make check` |
| An API document breaks no client unless its version says so (TPL-0007, layer 6) | oasdiff (`lint-contracts-breaking`) | `make check` |
| A context subscribes to the events that its AsyncAPI document receives, and its handler has a case for each (TPL-0031) | `lint-events`, for an operation that leads to no event; `gen-check-events`, for the generated subscription and types; the linter exhaustive, on the switch of the handler (`lint-go`) | `make check` |
| A context that receives personal data in an event declares for how many days it keeps the data, and its queues and its worker follow that number (TPL-0031) | `lint-events`, for a missing number; `gen-check-events`, for the generated number; review, for the tables of the context and for a property without its mark | `make check` |
| The JSON Schema of each event is well formed, stays open, has examples that match it, and a message of the AsyncAPI document of its context refers to it (TPL-0013) | `lint-events`; Redocly CLI on the AsyncAPI documents (`lint-contracts`) | `make check` |
| A change to the JSON Schema of an event breaks no consumer of its version, and no schema file is deleted while an AsyncAPI document receives its event (TPL-0013, TPL-0031) | `lint-events-breaking` | `make check` |
| Each integration event that a publisher makes matches the JSON Schema of its type (TPL-0013) | `eventtest.AssertMatchesContract` in the tests of the mapping of the publisher (`adapter/event/events_test.go`) | `make check` |
| Each domain event has a case in the mapping, which publishes it or keeps it inside the context; none is dropped (TPL-0013, TPL-0031) | A test of the mapping that fails when the domain gains a type of event without a sample, and then without a case and a contract; at run time, the mapping fails the change | `make check`, run time |
| A consumer reads every example of the events that it consumes (TPL-0013) | The tests of the handler of the consumer, which hand it every example of the JSON Schemas (`internal/adapter/event/events_test.go`) | `make check` |
| A consumer answers an event of a type that it does not read with an error, so that the event ends in its dead-letter queue (TPL-0031) | The tests of the handler of the consumer | `make check` |
| `app` passes an envelope on and never reads the data of an event, which only `adapter/event/` knows (TPL-0031) | `lint-arch` rule `arch/event-data`, for every package of `app` that imports the envelope, tests aside | `make check` |
| Every use case takes the actor as the field `Actor` of its input, and no code of `domain` or `app` reads the actor, or any other value, from a context (TPL-0030) | `lint-arch` rules `arch/actor-input`, for each exported function and method of `app` whose first parameter is a `context.Context`, and `arch/actor-context`, for an import of `platform/apitoken` and a call of `Value` of a context in `domain` and `app`, tests aside | `make check` |
| An operation that needs a role refuses a person without it, and the process of a context, with 403 (TPL-0030) | The unit test of the rule by role, and the API tests of the operation | `make check` |
| An event is stored if and only if its change commits (TPL-0013) | The outbox is written in the transaction of the change; the integration tests of the stores of the publisher | `make check-all` |
| A use case runs its work on the database in one transaction, runs it again after a conflict, and never runs again a change whose client read an old version (TPL-0032) | `platform/postgres.Run`, with its unit tests and its integration tests that provoke each conflict; the tests of the use cases over the fakes of `app/apptest`; the integration tests of the stores, where two changes meet | `make check`, `make check-all` |
| The function of a transaction touches the database alone, through the stores that it receives, and starts no second transaction (TPL-0032) | `lint-arch` rules `arch/transaction-port` and `arch/transaction-nested`, which see a port that the function itself uses, not one behind a helper that it calls | `make check` |
| Only `platform/postgres` begins and ends a transaction (TPL-0032) | `lint-arch` rule `arch/transaction-begin`, for every package that imports pgx or `database/sql`, tests aside | `make check` |
| The command of a context and its unit name the same jobs, each with the same way (TPL-0036) | `lint-arch` rule `arch/job-list`, which compares the lists of jobs of `cmd/<context>` with `infra/live/_units/contexts/<context>.jobs.json`, and checks that the unit reads that file | `make check` |
| A use case that runs a job records the fact of its invocation and takes the lock of the job, so that a second delivery does nothing and two runs never overlap; a job of the way task runs under its lock for the whole run (TPL-0036) | `lint-arch` rule `arch/job-lock`, which sees the body of a use case whose input carries a `job.Invocation`, and requires a call of `job.RunTask` in the command of a context with a job of the way task; the integration tests of `platform/postgres.RunJob` and of `job.RunTask` over `postgres.JobLock` | `make check`, `make check-all` |
| A schedule of a job sends to the queue of its context alone, or starts the task definition of its job alone, with a retry policy of its own and a dead-letter queue that an alarm watches; a task of a job that fails reaches the topic of the alarms (TPL-0036) | The tests of `infra/modules/job-schedules`, `context-service`, and `monitoring`; a test of `platform/job` that tries the pattern of the rule of the failed jobs on AWS Emulator; the rehearsal (`rehearse/alarms`) | `make check-all` |
| Two relays never publish the same event at once (TPL-0013) | `FOR UPDATE SKIP LOCKED` in the query of the outbox; the integration tests of the outbox, with overlapping drains | `make check-all` |
| The relay publishes the events of one subject in the order of their sequence, and an event that waits holds up its own subject alone (TPL-0031) | `NOT EXISTS` over the columns `subject` and `sequence` in the query of the outbox; the integration tests of the outbox, with a refused event, a row that cannot be read, and an event that another relay holds | `make check-all` |
| A consumer handles each fact once, however often and in whichever version its event is delivered (TPL-0013, TPL-0031) | The inbox of `platform/postgres`, over a table of the consumer in which each fact id that it handled is unique; the tests of the inbox, and the integration tests of the consumer, with a repeated delivery, a concurrent one, and two envelopes of one fact | Run time, `make check-all` |
| A message is deleted from the queue only after its handler took it, and one that keeps failing moves to the dead-letter queue (TPL-0013) | `platform/awsevents.Consumer`; its integration tests against AWS Emulator | `make check-all` |
| An event travels from the outbox through the bus and the queue to its consumer (TPL-0013, TPL-0017) | `make smoke`, when its tests in `backend/test/smoke/` wait for what a consumer does | `make check-all` |
| A context queries only its own tables (TPL-0005, TPL-0009) | sqlc, which reads only the `schema.sql` of the context; the privileges of the runtime role, which the integration tests of each context try | `make check`, run time, `make check-all` |
| No SQL names the schema of another context, as a foreign key would, or its own (TPL-0005, TPL-0009) | `lint-arch` rule `arch/schema-reference` | `make check` |
| Each query prepares against its schema, and no `UPDATE` or `DELETE` lacks `WHERE` (TPL-0011) | `sqlc vet` (`lint-sqlc`) | `make check-all` |
| A schema change is safe on a database in use (TPL-0010) | squawk on the plan of pgschema from the base commit (`lint-sql-plan`); a dangerous statement passes only with a reviewed line in `schema-changes.allow` | `make check-all` |
| Each table and column has a comment, and the schema documents are current (TPL-0023) | tbls (`lint-db-docs`) | `make check-all` |
| The glossary of a context lists each exported type of its `domain` package, or of `app` in a context without one, in both languages (TPL-0003) | `lint-arch` rule `arch/glossary` | `make check` |
| The tests of the domain and the use cases of a core context notice each change to their code: no mutant lives, and every line runs in a test, unless a reviewed line of `equivalent-mutants.allow` proves a mutant equivalent (TPL-0003, TPL-0023) | gomutants, on the packages of `MUTATION_PACKAGES` in `make/go.mk` (`test-mutation`) | `make check-all` |
| The unit tests of the pure logic of the frontend notice each change to it: no mutant lives, and every line runs in a test, unless a reviewed line of `equivalent-mutants.allow` proves a mutant equivalent (TPL-0023) | StrykerJS, on each module of `frontend/src/` with a `*.test.ts` next to it (`test-mutation-frontend`) | `make check-all` |
| A feature of the frontend imports no other feature, and `lib` imports no feature (TPL-0003) | ESLint, rule `boundaries/dependencies` of eslint-plugin-boundaries (`lint-frontend`) | `make check` |
| Only the server of Next.js calls the APIs: a module under `server/` imports `server-only`, and no client component imports such a module (TPL-0014) | ESLint, rule `no-restricted-syntax` (`lint-frontend`); `next build`, when a client component imports `server-only` | `make check`, build of the image |
| A link of the frontend leads to a route that exists | The typed routes of Next.js, through the TypeScript compiler (`lint-frontend-types`) | `make check` |
| No page renders data of the contexts at build time | `outcome`, which waits for the request; `next build`, when a page reads uncached data outside `<Suspense>` | Build of the image |
| The pure logic of the frontend does what its tests say: forms, problems, and times in a time zone | Unit tests on the test runner of Node (`test-frontend`) | `make check` |
| Only `frontend/src/lib/telemetry/` and `frontend/src/instrumentation.ts` import a package of OpenTelemetry or a kit of a vendor of monitoring, and only `lib/telemetry/log.ts` writes to the console or to standard output (TPL-0035) | ESLint, rules `no-restricted-imports`, `no-restricted-syntax` for an `import()`, `no-console`, and `no-restricted-properties` (`lint-frontend`) | `make check` |
| A request of the web server and the calls of the APIs that it makes share one trace, every problem that a screen shows carries the id of a trace, and no line of the log of the web server holds a token, a key, a cookie, a query, or the body of a request (TPL-0035) | The unit tests of `frontend/src/lib/telemetry/`, with an exporter in memory and a stand-in of an API, and of `lib/problem.ts` (`test-frontend`); the scenario of `frontend/e2e/` in which an API does not answer (`e2e`) | `make check`, `make check-all` |
| The web server does not start with a setting that each request of a person who signed in needs missing or wrong (TPL-0035) | The unit tests of `frontend/src/lib/settings.ts` (`test-frontend`) | `make check` |
| What a person does in a browser works, from a screen to what the change causes, and a refused change shows in the words of the screen (TPL-0008, TPL-0017) | `make e2e`: the scenarios of `frontend/e2e/`, with Playwright in Chromium, against the local system | `make check-all` |
| No API of a context can be reached from outside the VPC (TPL-0014) | The tests of `infra/modules/context-service` (`validate-terraform`); Trivy, which accepts a public load balancer in `infra/modules/web/main.tf` alone (`scan-config`, `.trivyignore.yaml`) | `make check`, `make check-all` |
| No task of a context sends to an address range outside the VPC, and the web tasks send HTTPS alone there, to the provider of OpenID Connect (TPL-0014, TPL-0030) | Trivy, check AWS-0104, which accepts an address outside the VPC in `infra/modules/web/main.tf` alone (`scan-config`, `.trivyignore.yaml`); the tests of `infra/modules/web`, `context-service`, `database`, and `platform` (`validate-terraform`); `rehearse-infra`, which compares every rule of the groups of the tasks that names an address range, as the units of stg applied them, with the one way out (`rehearse/egress`) | `make check`, `make check-all` |
| The client of the web server has no secret, and the server sends a secret with the code where it has one and none where it has none (TPL-0030) | The tests of `infra/modules/identity` (`validate-terraform`); the unit tests of `frontend/src/lib/session/` (`test-frontend`) | `make check`, `make check-all` |
| The callback and the address after the sign-out that the client allows are those that the web server builds: the origin of the site, which the module `web` holds to its domain, and `callbackPath` (TPL-0030) | The tests of `infra/modules/identity` and `web` (`validate-terraform`); the unit `identity`, which reads `callbackPath` from the code and fails where it cannot (`validate-live`, `rehearse-infra`) | `make check-all` |
| The API of a context accepts port 8080 from the security groups of the callers that its document names, and from no other, and no rule of the group that every task joins names that port (TPL-0033) | The lists in `infra/callers/`, which `gen-check-api` holds to `x-callers`; the tests of `infra/modules/context-service`, `web`, and `platform` (`validate-terraform`); `rehearse-infra`, which compares every rule on 8080 of the groups of the tasks, as the units of stg applied them, with those lists | `make check`, `make check-all` |
| Each VPC endpoint lets through a principal of the account calling on a resource of the account, and the gateway endpoint of Amazon S3 beyond that the reading of the bucket of the layers of Amazon ECR alone (TPL-0033) | The tests of `infra/modules/network` (`validate-terraform`) | `make check-all` |
| No task gets the private key of another caller, an API gets the public keys of the callers that its document names alone, and a process that neither signs nor verifies gets no key (TPL-0030) | The tests of `infra/modules/keys`, `web`, and `context-service` (`validate-terraform`) | `make check-all` |
| The entries of `key_generations.api_token` are the callers that `infra/callers/` lists with an API, and each list of generations holds one or two, never one twice (TPL-0030) | The validation of `generations` in `infra/modules/keys`, at the plan of the unit `keys` (`rehearse-infra`, `make infra-plan`), and its tests (`validate-terraform`) | `make check-all` |
| No key is in the plan or the state of Terraform (TPL-0030) | Ephemeral resources and write-only arguments in `infra/modules/keys`, and its tests (`validate-terraform`) | `make check-all` |
| A deployment restarts only the contexts that changed (TPL-0014) | The tag of each image, a hash of its sources (`tools/scripts/images.sh`); `lint-arch` rule `arch/context-import`, which keeps the sources of a context complete | `make check` |
| stg and prd have the same units, every `terragrunt.hcl` is the same file, every `env.hcl` sets the same keys, and every context has a unit (TPL-0015) | `lint-infra-live` | `make check` |
| Every unit builds and validates, with the outputs of the other units mocked (TPL-0015) | `validate-live` | `make check-all` |
| The units of stg apply to AWS Emulator in the order of a deployment, and those of prd plan against them (TPL-0015, TPL-0017) | `rehearse-infra` | `make check-all` |
| Every task runs the collector of OpenTelemetry, essential, and every process waits for it and sends to it on the loopback address; the task role may send spans and metrics and nothing more of X-Ray and CloudWatch (TPL-0035) | The tests of `infra/modules/context-service` and `web` (`validate-terraform`); `rehearse-infra`, which reads the task definition of every service of stg as the units registered it (`rehearse/collector`) | `make check-all` |
| The collector accepts its configuration, takes OTLP from a process, and sends the spans to X-Ray and the metrics to CloudWatch, signed for each service, in the form that each endpoint takes (TPL-0035) | `images.sh`, which runs `otelcol-contrib validate` on each image of the collector that it builds; `test-collector-image`, which sends a span and a metric through the image to a stand-in of the endpoints (`tools/tests/otlp-standin`) that checks the path, the headers, and the signature of each request | `make check-all`, every deployment |
| Every service, dead-letter queue, and rule of the events has an alarm, and every alarm and the rule of a failed deployment notify the encrypted topic of the alarms, whose policies let CloudWatch and EventBridge publish (TPL-0035) | The tests of `infra/modules/monitoring` (`validate-terraform`); `rehearse-infra`, which reads the alarms, the topic, and the policies of stg as the unit applied them (`rehearse/alarms`) | `make check-all` |
| Every service of an environment with working hours stops at their end and starts at their start, and no service of an environment without them stops (TPL-0034) | The tests of `infra/modules/context-service` and `web` (`validate-terraform`); `rehearse-infra`, which reads the scheduled actions of stg as the units applied them (`rehearse/hours`); `test-infra-hours`, which tries the rule, `make infra-start`, and `make infra-stop` on answers in the form of the API Reference | `make check`, `make check-all` |
| Every unit installs the providers that `infra/live/providers.lock.hcl` names (TPL-0024) | `-lockfile=readonly` in `infra/live/root.hcl` | Every Terragrunt run |
| The image that prepares the database works as a master user that is not a superuser, changes nothing when it runs again, and lets each runtime role read its own schema and no other (TPL-0009, TPL-0016) | `test-db-image`, against the local PostgreSQL | `make check-all` |
| prd changes only through the workflow, after a reviewer approved the job (TPL-0018) | `tools/scripts/infra.sh`, which refuses prd outside GitHub Actions; the GitHub environment `prd` | Run time |
| prd is deployed only after the smoke test of stg passed: a scenario did through the site of stg what a person does, and the log of each context names the sending of each mail that it expects (TPL-0035) | `make smoke-deployed ENV=stg` in the job of stg of the workflow `Deploy`, which the job of prd needs; `test-smoke-deployed`, which tries the script with stand-ins of AWS: the refusal of prd, the user deleted after a failed scenario, and the count of the mails about one aggregate | Every deployment of stg, `make check` |
| Each task of the evaluation of the harness fails on the repository as it is, and passes every criterion with its solution, `make check` included (TPL-0020) | The graders, run without an agent (`test-evals`) | `make check-all` |

<!-- init:remove:begin -->
In the samples, Reservation is the publisher whose mapping, store, and tests the rules of the events name, and Notification the consumer: it sends the mail of each fact once, under the unique index `notifications_fact_id_key` of its inbox. Facility publishes `RoomRetired` in the same way, and Reservation consumes it, and cancels the reservations of a retired room once, under the primary key `inbox_pkey` of its inbox.
`make smoke` books, reschedules, and cancels a reservation, and waits in Mailpit for three different mails, one for each change; the scenarios of `make e2e` have a person register a room, book it, reschedule, and cancel, get the same three mails, and retire the room, and have staff retire a room that another person booked, whose reservation is then cancelled with a mail. After each deployment of stg, the first of those scenarios does the same through the site of stg, and the smoke test waits for the line of each of the three mails in the log of Notification.
These rules belong to the samples alone:

| Rule | What enforces it | Fails in |
|---|---|---|
| Two confirmed reservations of one room never overlap (TPL-0009) | The exclusion constraint `reservations_no_overlap`, tried with concurrent bookings by the integration tests of Reservation | Run time, `make check-all` |
| Reservation asks Facility once for each request that needs a room, before the function of its transaction, so that a new run after a conflict does not ask again (TPL-0032, TPL-0033) | The tests of the use cases, which count the questions to the fake of the port `RoomDirectory` | `make check` |
| A Facility that does not answer leaves Reservation time to answer 503 with facility-unavailable: the timeout of the call is at most half of the time that the server gives a request, `httpserver.WriteTimeout` (TPL-0033) | `facility.NewDirectory`, which refuses a longer timeout, with its tests and the test of `module.go`; the API tests of booking and rescheduling, for the 503 | `make check` |

<!-- init:remove:end -->
No check enforces these rules yet, so review does:

- the kind of subdomain of a context and its README (TPL-0003);
- the type `uuid` of each primary key (TPL-0012);
- an AsyncAPI document of each consumer that declares what it consumes (TPL-0013);
- the tests that the rules of the events above name, in each context that publishes or consumes: a context without them fails no check (TPL-0013);
- a feature of the frontend that calls the API of its own context only (TPL-0003);
- a screen that never parses the title or the detail of a problem (TPL-0008);
- a public entry in no module but `infra/modules/web` (TPL-0014);
- an entry of `.trivyignore.yaml` that a person approved (TPL-0024);
- a line of `equivalent-mutants.allow` whose proof a person accepted (TPL-0023).
