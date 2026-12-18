# AGENTS.md (backend)

Instructions for coding agents in `backend/`, in addition to the root [AGENTS.md](../AGENTS.md). [ARCHITECTURE.md](../ARCHITECTURE.md) is the map.

## Commands

| Command | Use |
|---|---|
| `make gen` | Regenerate the servers and clients from `contracts/http/` (oapi-codegen), the typed queries from `schema.sql` and `queries/` (sqlc), the subscription of each consumer from its AsyncAPI document (`tools/cmd/events`), and the map of the edges between the contexts, `docs/generated/edges.md`, from the lists of the clients and the AsyncAPI documents (`tools/cmd/edges`). |
| `make db-up` | Start the local PostgreSQL in Docker, and apply every `schema.sql`. |
| `make db-server` | Start the local PostgreSQL only if it does not run, and change nothing. Use it in a Git worktree: `make db-up` recreates a container that another checkout started. |
| `make db-plan`, `make db-apply` | Print, then run, the DDL that brings the local database to each `schema.sql`. |
| `make test-integration` | Run the tests behind the build tag `integration` against the local PostgreSQL, on the database `app_test` with every schema applied, and against AWS Emulator. |
| `make aws-server` | Start AWS Emulator only if it does not run, and copy its CA to `.cache/aws-emulator/ca.pem`. |
| `make aws-apply` | Create the event bus and the queues in the running emulator from `infra/local/`. After the emulator restarts, run it, then restart the relay and the workers. |
| `make gen-db-docs` | Rewrite `docs/generated/db/<context>/` after a change to a `schema.sql`. |

- `make db-down` deletes the local data of every checkout, because they share one database.
- Procedures: [add an endpoint](../docs/guides/add-an-endpoint.md), [change a schema](../docs/guides/change-a-schema.md), [change an event](../docs/guides/event-changes.md), [add a context](../docs/guides/add-a-context.md), [depend on another context](../docs/guides/depend-on-a-context.md), [run locally](../docs/guides/run-locally.md); skills `add-endpoint`, `change-schema`, `change-event`, and `add-context`.

## Where code goes in a context

| Code | Place, under `internal/<context>/` |
|---|---|
| The wiring of adapters, use cases, and handler | `module.go`; only `cmd/<context>` imports it |
| Rules, events, and business errors of a core context, and its type `Actor`: who runs a use case, a person with an id and roles, and the email address where the context needs it, or the process of a context (TPL-0030). A rule by object, such as who may change a reservation, is a method of the domain object that takes the actor as a value, and its refusal is a business error of a kind of its own | `internal/domain/` |
| One use case per file, the ports, and the errors of the use cases. Each use case takes one input after its `context.Context`, a struct whose field `Actor` holds who runs it; a rule by role is a function that the use case calls first, and its refusal is a business error that answers 403 with the problem forbidden. A use case asks a rule by object as soon as it has read the object, before any other rule about it. A context without `domain` declares its type `Actor` here | `internal/app/` |
| The operations of the strict server, and the table from error to problem. Only the operations read the caller of a request (`apitoken.CallerFrom`), and build the actor of the use case from it; a request without a caller is a bug, and answers 500 | `internal/adapter/http/` |
| `schema.sql`, `queries/`, the generated queries, and the stores with the transactions that hand them to a function of a use case (TPL-0032) | `internal/adapter/postgres/` |
| The store that writes the envelopes of a change to the outbox, and the outbox | `internal/adapter/postgres/`: `events.go`, `outbox.go` |
| The mapping from domain events to integration events, behind a port of `app`, with a case for each domain event, one that publishes nothing included; the only code of a publisher that knows the data of its events (TPL-0031) | `internal/adapter/event/`; `module.go` hands it to the use cases |
| The handler of the events that a worker consumes, which reads their data and calls a use case in the words of the context, as the process of the context (TPL-0030, TPL-0031) | `internal/adapter/event/`; `NewHandler` returns it as an `event.Handler` |
| The generated client of another context, of the operations that its `oapi-codegen.yaml` lists in `output-options.include-operation-ids`, which signs a token of the process of this context for each call (`apitoken.Signer.Authorize`), and the translation into this context's words | `internal/adapter/<other>/` |
| The adapter of a port to a service outside, such as a mail server | `internal/adapter/<name>/`, such as `adapter/smtp/` |

Code that every context uses and no context owns goes in `internal/platform/`, such as the tokens with which a caller says who it is to an API (`apitoken`), the connection pools, the transactions that run a function again after a conflict, and the inbox of a consumer of events (`postgres`), the envelope of events (`event`), the relay (`outbox`), the job that deletes what is older than a context may keep it (`retention`), and the adapters for AWS (`awsconfig`, `awsevents`).

## Rules that the checks enforce

- `arch/context-import`, `arch/one-step`: no import of a package of another context; call its API through a generated client, or use events (TPL-0005). A context whose API document names a context in `x-callers` has no client of a context, `adapter/<other>/oapi-codegen.yaml`: it keeps a copy that events feed, or a decision record of the project allows the second step. (TPL-0033)
- `arch/module-import`: only `cmd/<context>` imports the package of `module.go`. (TPL-0005)
- `arch/platform-import`: `platform/` imports no context. (TPL-0004)
- `arch/layer`: `adapter` imports `app` and `domain`, `app` imports `domain`, and adapters do not import each other. Only in a context without `domain` may `app` import its `adapter/postgres`. (TPL-0003, TPL-0004)
- `arch/domain-purity`, `arch/domain-clock`: the domain imports only an allow-list of the standard library, and reads no clock; it takes the time and new ids as arguments. (TPL-0004)
- `arch/route-registration`: no `Handle` or `HandleFunc` outside generated code and `platform/httpserver`; add the operation to the API document instead. (TPL-0007)
- `arch/schema-reference`: SQL names no schema, neither its own nor that of another context. (TPL-0005, TPL-0009)
- `arch/glossary`: each type that `domain` exports, or `app` in a context without `domain`, has a row in both glossaries of the context. (TPL-0003)
- `arch/transaction-port`, `arch/transaction-nested`: a function that a use case hands to `Run` or `ReadStale` uses no port but the stores that it receives, and no `Run` or `ReadStale`; call another port before the transaction. The rules see what the function itself uses, not what a helper that it calls uses. (TPL-0032)
- `arch/transaction-begin`: no code outside `platform/postgres` opens a transaction, with `Begin`, `BeginTx`, `BeginFunc`, `BeginTxFunc`, or the statement `BEGIN`; tests may, to play another transaction. A form of transaction that the platform lacks belongs in `platform/postgres`, as `ActOnFact` does. (TPL-0032)
- `arch/event-data`: no package of `app` reads the `Data` of an envelope; read it in the handler in `internal/adapter/event/`, which hands the use case an input in the words of the context. (TPL-0031)
- `arch/actor-input`, `arch/actor-context`: a use case, an exported function of the package `app` of a context, or an exported method of an exported type of it, whose first parameter is a `context.Context`, takes one input after it: a struct with a field `Actor` of a type named `Actor`; a function that takes no context, or is not exported, is no use case. No package of `domain` or `app` imports `platform/apitoken`, or reads a value of a `context.Context` with its method `Value`: they pass a context on for its deadline and its cancellation alone. The rules see the code of the package itself, not a helper of another package or a port whose adapter reads the context. (TPL-0030)
- `gen-check-api`, `gen-check-sqlc`, `gen-check-events`, `gen-check-edges`: generated code, and the map of the edges, is what `make gen` writes. (TPL-0007, TPL-0031, TPL-0033)
- exhaustive: the handler of a consumer has a case for each event that its AsyncAPI document receives (TPL-0031). With `problems_test.go`: each kind of business error has a problem, and each problem a page in `docs/problems/` (TPL-0008).
- `platform/apitest`: API tests go through its client, which validates every response against the API document, and sends a token of a person without roles on every request, or of another person with roles through `As`; the token of a person names the address `apitest.Email(person)`; `apitest.PublicKeys` and `apitest.Signer` give the handler and the test the keys. (TPL-0007, TPL-0030)
- `platform/httpserver` and `lint-contracts` (rules `rule/token-*`): every operation needs a valid token unless its API document says `security: []`, declares the answer 401, and gets 401 with the problem unauthenticated before a handler runs. The rules `callers/*` of `lint-contracts` and `lint-callers`, and `gen-check-api`: each API document names its callers in `x-callers`, web or a context other than its own, each once; a context with a client of an API, `adapter/<other>/oapi-codegen.yaml`, and the frontend when a module imports the types of an API, are named in its document, and each name has such a client. `make gen` writes the list into `adapter/http/callers.gen.go`, and the `NewHandler` of the adapter builds its verifier from it with `apitoken.Trust`, with the keys that `cmd/<context>` reads with `apitoken.ReadPublicKeys`; it refuses to start without the keys of a caller. The API tests pass `apitest.PublicKeys` to the same `NewHandler`, so that a test trusts no other issuer than the API does. The `oapi-codegen.yaml` of a client of another context lists the operations that the context calls, by the `operationId`s of the document, in `output-options.include-operation-ids`, and the client holds those alone: add an operation to the list before you call it, and run `make gen`; `lint-callers` fails on a client without a list (`callers/no-list`), and on an entry that the document does not have (`callers/unknown-operation`) or that comes twice (`callers/duplicate`). (TPL-0030, TPL-0033)
- `lint-events`, `lint-events-breaking`: the JSON Schema of each event is well formed, has its message in the AsyncAPI document of its context, and changes only in ways that the consumers of its version can read; any other change is a new version. The envelope of a publisher's AsyncAPI document requires `sequence` and `factid`, and defines `traceparent`. A context that receives a property with the mark `x-personal-data` declares for how many days it keeps the data; review holds that its worker deletes what it stored after `PersonalDataRetention`. (TPL-0013, TPL-0031)
- `eventtest.AssertMatchesContract`: the tests of the mapping of a publisher pass each integration event through it. A domain event without a case in the mapping fails the change, and the test of the mapping. (TPL-0013, TPL-0031)
- `lint-sql-plan`, `lint-sqlc`, `lint-db-docs`, in `make check-all`: safe DDL for each schema change, queries that prepare, and comments on every table and column. (TPL-0010, TPL-0011, TPL-0023)
