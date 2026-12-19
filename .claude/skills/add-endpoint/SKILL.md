---
name: add-endpoint
description: Add an HTTP endpoint to a bounded context, from the operation in contracts/http/<context>.openapi.yaml to the handler, the use case, the problems, and the API tests. Use when a change adds an operation to an API, or changes what an operation accepts or answers.
---

# Add an endpoint

Follow `docs/guides/add-an-endpoint.md`. It has the steps, the files, and the check that confirms each step; this skill adds only what to verify.

## Steps

1. Read the README of the context in `docs/contexts/<context>/`: whether it is core (domain model) or supporting (transaction script) decides which layers you touch.
2. Change the API document first, and run `make gen` before you write any Go. It regenerates the Go server, the clients of other contexts, and the TypeScript types of the frontend (`frontend/src/lib/api/<context>.gen.ts`); a client and the types hold only the operations that their caller lists (TPL-0033). Never edit `*.gen.go` or `*.gen.ts`.
3. If the change breaks an existing client, read `docs/guides/api-changes.md` before you go on. `make check` then fails in `lint-frontend-types` at each call of the frontend that the change breaks: fix those screens in the same change.
4. Follow the guide step by step.
5. Verify, before you finish:
   - every status that the operation can answer is declared in the API document, and the API tests send a request for each problem; the client of `platform/apitest` fails a problem without `trace_id`, so write every problem through `problem.Write`, which `httpserver.ResponseError` calls, never by hand (TPL-0035);
   - each new kind of business error has a case in `problems.go` and a page `docs/problems/<slug>.md` with its translation, and a new `app.Kind` says in `Refused` whether it is a refusal of the caller's making or a failure of the system;
   - `module.go` hands a use case that changes something to `usecase.Change` or `usecase.ChangeWithoutResult` under its name, with the id of what it changed, and one that changes nothing to `usecase.Read`; `lint-arch` (`arch/use-case-line`) checks that each use case goes through one of them, not that a use case behind `usecase.Read` changes nothing (TPL-0035);
   - each newly exported type of `domain` (or of `app` in a supporting context) has a row in both glossaries;
   - the table of operations in the README of the context, and its translation, name the operation;
   - a caller that is to call the new operation lists its `operationId` before it calls it: a context in `output-options.include-operation-ids` of the `oapi-codegen.yaml` of its client, the frontend in `frontend/src/lib/api/<context>.operations.yaml`; an operation that the change renamed is renamed in each list too (`lint-callers`, `callers/unknown-operation`);
   - a test of the refusal of a process sends the token of a context that `x-callers` of the document names; the API refuses any other context with 401 before the operation runs. A new caller of the API goes into `x-callers` with its client, never into a setting (TPL-0033).
6. Run `make fmt`, then `make check`. Run `make lint-sqlc test-integration test-api-fuzz` too: they need Docker, take about a minute, and try the queries, the integration tests, and requests generated from the API document. Do not wait for `make check-all`: it takes ten minutes or more, and CI runs it.
7. If a screen is to show the operation, continue with the skill `add-screen`.
