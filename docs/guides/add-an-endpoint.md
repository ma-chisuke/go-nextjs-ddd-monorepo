# Add an endpoint

An endpoint starts as an operation in the API document of its context, and it is finished when `make check` passes.
The steps name the files of a context `<context>`; [ARCHITECTURE.md](../../ARCHITECTURE.md) shows what each layer holds.
In a supporting context such as Facility, which has no domain layer, skip step 3.
The models named here belong to the sample contexts of the template, Facility, Reservation, and Notification; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

## Steps

1. Describe the operation in `contracts/http/<context>.openapi.yaml`: its path, `operationId`, `summary`, parameters, body, and every response that it can give. Each 4xx and 5xx response refers to `#/components/responses/Problem`. The descriptions are in English.

   The operation needs the token of a caller, which the document requires at its root (TPL-0030), so it answers `"401": $ref: "#/components/responses/Unauthenticated"` as the other operations do. An operation that anyone may call without a token says `security: []`, and needs a reason in its description.

   An operation that only people with a role may call, as only staff registers a room in Facility, answers `"403": $ref: "#/components/responses/Problem"` with the problem [forbidden](../problems/forbidden.md), and its description names the role. Give the role to the tokens with which `tools/scripts/api-fuzz.sh` calls the API (its variable `roles`), so that the operation runs in `test-api-fuzz` (step 10).
   An operation that changes one object, when only some people may change it, as only the organizer reschedules a reservation in Reservation, answers `"403"` with a problem of the context, and its description says who may. The tokens of `api-fuzz.sh` name one person, who creates the objects of a run and changes them as their owner.

   Check: `make check` runs `lint-contracts`, which fails on an operation without `operationId`, on an error response that is not `application/problem+json`, and on an operation that needs the token and does not answer 401, and `lint-contracts-breaking`. A new operation breaks no client; to change an existing one, read [Change an API](api-changes.md).

2. Generate the code:

   ```sh
   make gen
   ```

   oapi-codegen rewrites the server of the context, `internal/adapter/http/api.gen.go`.
   A client of this API in another context, such as `internal/adapter/facility/client.gen.go` in Reservation, and the TypeScript types of the API for the frontend, `frontend/src/lib/api/<context>.gen.ts`, hold the operations that their caller lists, and no other (TPL-0033). So `make gen` rewrites them only when the change touches an operation that they list, or a type that such an operation uses.
   A new operation is in no list. A caller that is to call it adds its `operationId` to its list first, and runs `make gen` again: a context to `output-options.include-operation-ids` in the `oapi-codegen.yaml` of its client, the frontend to `frontend/src/lib/api/<context>.operations.yaml`.

   Check: the build fails with `missing method <Operation>`, because `handler.go` asserts that its operations implement the generated `StrictServerInterface`. `make check` reports it in `lint-go` and `test-go`. A change to an operation that the frontend calls also fails `lint-frontend-types` at each call that no longer fits the document; fix those calls in the same pull request. `lint-callers` fails on a list that names an `operationId` that the document does not have (`callers/unknown-operation`), such as one that the change renamed.

3. In a core context, write the rules in `internal/domain/`. A new rule is a function or a method that takes values, the current time included, and returns values, events, and a `*domain.Error` of a new `Kind`, which you add to `Kinds()`. Test it with plain function calls.

   A rule by object, which lets only some people change one object, needs the state of that object, so it is a method of the domain object that takes the actor as a value, as `MayReschedule` and `MayCancel` of `Reservation` do (TPL-0030). Its refusal is a `*domain.Error` of a kind of its own. Test it with the actor as a value: the person whom it lets through, another person, a person with each role that it names, a person with another role, and the process of a context.

   Check: `make check` fails when the domain imports a package outside its allow-list (`arch/domain-purity`) or reads the clock (`arch/domain-clock`).

4. Write the use case in `internal/app/`.
   In a core context, it is a method of the type that holds the use cases, as `Reservations` does in Reservation, in a file of its own. It first asks the ports that do not reach the database, such as the directory of rooms, the clock, and the generator of ids. Then it runs its database work as a function in one transaction, through `Run` of the port `Transactions` in `ports.go` (TPL-0032). The function receives the stores of that transaction: it reads what the domain needs, calls the domain, and stores the result, and then the domain events that the domain returned, through the store of events. A new type of domain event needs an integration event and its contract first: follow [Change an event](event-changes.md#add-an-event). A new need from outside becomes a method of a port, which an adapter implements.

   - `Run` runs the function again from its start after a conflict with another transaction, three times at most. So the function touches the stores alone, never another port, and returns its result instead of setting anything outside itself; `inTransaction` in `app.go` hands the result of the last run back. When the runs are used up, the use case answers with the business error `KindTooManyConflicts`, which the API answers with [too-many-conflicts](../problems/too-many-conflicts.md).
   - A version that the client read is compared inside the function, and a different one is the business error of a stale version, which no new run changes.
   - A use case that needs another context asks it before the function, and reads again inside the function what its decision rests on.
   - The level is read committed: the version of a row and the constraints of the schema hold the rules. A decision that rests on rows that the function reads and does not write, and that no constraint holds, needs the level serializable or a lock of those rows. `platform/postgres` offers `Serializable()`; give `Run` of the port an option that the adapter passes on.
   - A read whose answer may lack the changes of the last moments can go through `ReadStale`, whose function receives stores that only read. A read that shows a person what they have just done stays in `Run`.

   The use case takes one input after its `context.Context`, a struct of its own such as `RegisterRoomInput`, whose field `Actor` holds who runs it: a person with an id and roles, or the process of a context (TPL-0030). The type `Actor` is in `internal/domain/`, or in `internal/app/` in a supporting context. The use case reads who runs it from that field alone, never from its context.
   A rule by role is a function of the context, such as `mayRegisterRoom` in Facility, that the use case calls before anything else, and that refuses an actor without the role, a person or the process of a context, with a business error of a kind that `problems.go` answers with forbidden (step 7). Test that function directly: with a person with the role, a person without roles, a person with another role, and the process of a context.
   The use case asks a rule by object (step 3) as soon as it has read the object, before any other rule about the object, such as the version that the client read or the state of the object. So an actor who may not change the object is refused whatever it sends, and learns nothing more than reading the object shows.

   Check: `make check` fails when a use case, an exported function or method of `app` whose first parameter is a `context.Context`, takes no single input with a field `Actor` (`arch/actor-input`), and when `domain` or `app` reads a value of a context (`arch/actor-context`).

   Test the use case in `internal/app/` with the fakes of `internal/app/apptest/`. Their `Run` runs the function on a copy that it keeps only when the function returns nil, and `Meanwhile` lets another transaction commit while a function runs, so that a test shows the second run.
   In a supporting context, it is a method that checks its input and calls the generated queries.
   An error of the use case that is not a rule of the domain is an `*app.Error` of a new `app.Kind`, which you add to `app.Kinds()` and to the switch of the method `Refused` of `app.Error`. `Refused` says whether the kind is a refusal of the caller's making, such as a name that is taken, or a failure of the system, such as another context that does not answer; the line of the use case writes `refused` or `failed` from it (step 6). A `*domain.Error` is always a refusal.

5. If no query reads or writes what the use case needs, add one to `internal/adapter/postgres/queries/<table>.sql` under a line `-- name: <Name> :one` (or `:many`, or `:exec`), and run `make gen` again.
   In a core context, implement the new method of the store in `adapter/postgres/store.go`, which maps rows to domain values over the queries of one transaction. A write that finds the row changed since the function read it, such as an `UPDATE` whose `WHERE` names the version that the function read and that changes no row, returns `ErrConflict` of `platform/postgres`, so that the function runs again.
   Add the method to the in-memory fakes that implement the same interface: `internal/app/apptest/` in Reservation, `internal/adapter/postgres/postgrestest/` in Facility.
   If a table must change, follow [Change a schema](change-a-schema.md) first.

   Check: `make check` runs `gen-check-sqlc`, and the compiler names each fake that lacks the method. `make lint-sqlc` also prepares the query against the schema, and `make test-integration` runs the integration tests (step 10).

6. Hand the use case to the adapter. Add a field of the type of the use case to `UseCases` in `internal/adapter/http/handler.go`, and set it in `module.go` (TPL-0035):

   - a use case that changes something goes through `usecase.Change(deps.Logger, "<Name>", <use case>, <changed>)`, or `usecase.ChangeWithoutResult` for one that returns only an error, under the name of its method or function. `<changed>` receives the input and the result, and returns `usecase.Changed` with the id of what the use case changed, `usecase.ID(<id>)`, empty when it changed nothing that has an id. Each call then writes one line of who did what, with its outcome, as [Observe the backend](observe.md#the-line-of-a-use-case) shows;
   - a use case that changes nothing goes through `usecase.Read(<use case>)`, and writes no line.

   Check: `make check` fails on a use case of `app` that `module.go` hands to none of the three, on a name that is not the name of the use case, and on an adapter that calls a use case around `module.go` (`arch/use-case-line`). `NewHandler` returns an error for a field of `UseCases` that `module.go` left unset.

   Implement the operation in `internal/adapter/http/handler.go`. The method that the compiler asks for first builds the actor from the caller of the request with `actor(ctx)` of the file, which reads `apitoken.CallerFrom`. It maps the actor and the generated request to the input of the use case, calls it through its field of `UseCases`, and maps the result to the generated response. It returns a business error the way the other operations of the file do, and `problems.go` turns that error into its problem.

7. Give each new kind of business error a problem. In `internal/adapter/http/problems.go`, add a `problem.Type` with a new slug, a title, and a status that the operation declares in the API document, and a case for the kind to the switch. Write its page `docs/problems/<slug>.md` in the form of the other pages, and the translation `docs/problems/<slug>.ja.md`, then run `make i18n-stamp`.

   A JSON Schema cannot express every rule, so an operation refuses some requests that its document allows: a request that breaks a rule across two properties, one whose `Idempotency-Key` an earlier request with another body used (422), or one whose `If-Match` is missing (428) or names an old version (412). Add the status of each such problem to `positive_data_acceptance` of the operation in `tools/schemathesis/schemathesis.toml`, with the rule as the reason; otherwise `test-api-fuzz` reports each such refusal (step 10).
   The operation goes in a `[[project.operations]]` block under the `[[project]]` block of its API, whose `title` is exactly the `info.title` of the API document. Schemathesis ignores a `[[project]]` block with another title without a warning, and the finding stays. Step 9 of [Add a context](add-a-context.md) shows the form of the block for a new API.

   The refusal of a rule by role needs no page of its own: its kind answers with `problem.Forbidden`, which every API shares. The refusal of a rule by object gets a problem of its own with 403, and its page, as [not-the-organizer](../problems/not-the-organizer.md) in Reservation.

   Check: `make check` fails while the switch lacks the kind (the linter exhaustive, in `lint-go`), and while the page is missing (the test in `problems_test.go`).

8. Test the operation in `internal/adapter/http/handler_test.go`, through the client of `platform/apitest`: the request that succeeds, and a request for each problem that the operation can answer. The client sends a token of a person without roles on every request, and `As(<id>, <roles>...)` returns a client that sends another person with roles. An operation that needs a role gets a test of its refusal, with 403, of a person without the role, and of the process of each context that `x-callers` of the document names (`apitest.Bearer` with a token of a process), as `TestOnlyStaffRegistersARoom` in Facility does; the API refuses the process of any other context with 401 before the operation runs (TPL-0033). An operation with a rule by object gets a test of each refusal, with 403, and of each person whom the rule lets through, as `TestOnlyTheOrganizerChangesAReservation` in Reservation does. Add the operation to `TestEveryOperationNeedsAToken`, which sends it without a token (`apitest.WithoutToken()`) and with a token for another API.

   Check: `make check` runs the tests. The client validates every response against the API document, so an undocumented status, a missing header, or a body of the wrong shape fails the test. It also fails a problem without the id of the trace of its request in `trace_id`, which `problem.Write` adds when the problem goes through `httpserver.ResponseError` (TPL-0035). Write a line of the log with the context of the request, with `InfoContext` and the like, so that it carries the ids of the trace; `lint-go` fails a call of slog without the context where one is in scope.

9. Update the documents of the context: the table of operations in `docs/contexts/<context>/README.md`, and a row in `glossary.md` for each type that the change exports from `domain`, or from `app` in a supporting context. Change the translations as well, then run `make i18n-stamp`.

   Check: `make check` fails while an exported type has no row in both glossaries (`arch/glossary`), and while a translation is out of date (`lint-i18n`).

   To show the operation on a screen, follow [Add a screen](add-a-screen.md).

10. Finish:

    ```sh
    make fmt
    make check
    make lint-sqlc test-integration test-api-fuzz   # the slow checks of an endpoint (Docker), about a minute
    ```

    CI runs every slow check on the pull request (`make check-all`). That takes ten minutes or more, so these three are the part to run while you work.

    Check: `test-api-fuzz` sends requests that Schemathesis generates from the document to the API, built from the checkout: the examples of the document, requests that test each constraint from both sides, generated requests, and sequences of them. A finding is an answer that the document does not allow, or a 5xx. [Change an API](api-changes.md#check-the-api-against-requests-generated-from-its-document) tells how to read a finding, send its request again, and decide which side to fix.
