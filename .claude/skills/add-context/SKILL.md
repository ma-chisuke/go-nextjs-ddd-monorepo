---
name: add-context
description: Add a bounded context to the backend, with its contracts, code, command, schema and roles, units in AWS, glossary, and README; an API, a worker that consumes events, or both. Use when the business needs a new bounded context, such as Notification.
---

# Add a context

Follow `docs/guides/add-a-context.md`. It has the steps and a table of the check that reports each missing piece; this skill adds only what to decide and to verify.
The models named here belong to the sample contexts of the template, Facility, Reservation, and Notification; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

## Steps

1. Before you write anything, state the name of the context (one lowercase word), its kind of subdomain, core or supporting, with the reason, and whether it answers requests, consumes events as a worker, or both. Confirm them with the person who asked. They decide whether you copy Reservation, Facility, or Notification, and no check can judge them (TPL-0003).
2. Follow the guide step by step. Run `make gen` after the contracts and the code are in place; never copy or edit `*.gen.go`. Commit the command of the context (step 3 of the guide) together with its units in AWS (step 6 of the guide): from the moment `backend/cmd/<context>/` exists, even empty, `lint-infra-live` fails until the units are there.
3. Integrate with other contexts only through their HTTP APIs, with a generated client in `internal/adapter/<other>/`, or through events (TPL-0005). Decide which for each context that the new one depends on by the rules of `docs/guides/depend-on-a-context.md`, and read the edges that exist in `docs/generated/edges.md`, which `make gen` writes, before you add one. The `oapi-codegen.yaml` of the client lists the operations that the context calls in `output-options.include-operation-ids`, and the client holds those alone (TPL-0033). Never import their packages or read their schemas.
   Who may call an API is the list `x-callers` of its document, and nothing else (TPL-0033). The API document of the new context names its callers: `web` when the frontend calls it, and each context that calls it. A context that calls another API is named in `x-callers` of that document, in the same commit as its client. No variable or setting lets an API trust another issuer: `make gen` writes the list into the code of the API. A context that another context calls calls no context itself (`arch/one-step` of `lint-arch`): when it needs what a third context holds, it keeps a copy that the events of that context feed.
4. For a worker, write its AsyncAPI document with a `receive` operation for each event, read the data of each event in its handler in `internal/adapter/event/`, with a case for each constant of the generated `subscription.gen.go`, and answer any other type with an error. Make its use cases idempotent through the inbox of `platform/postgres`: they record the `factid` of each event in a table of the context, in the transaction of their effect (TPL-0013, TPL-0031). Subscribe it as `docs/guides/event-changes.md` describes.
   For a context that publishes events, copy from Reservation everything that step 2 of the guide lists for a publisher: the mapping to integration events and its test, the outbox with its query and its table, their integration tests, and `NewRelay`; run the relay as the mode `relay` of the command. No check notices a part that is missing.
5. Give each process of the context its service in `compose.yaml`, as step 5 of the guide describes: the API `<context>`, with a port of its own below 20000 and a row in the table of ports in `docs/guides/run-locally.md`; the relay `<context>-relay` of a publisher; the worker `<context>` of a context without an API. No check notices a process without a service: `make up`, `make smoke`, and `make e2e` do not start it.
6. Give the context its units in AWS, for every environment at once (TPL-0014, TPL-0015):
   - add its name to `contexts` in `infra/live/system.hcl`;
   - write `infra/live/_units/contexts/<context>.hcl` from the unit of the model context: change `name`, and keep only what the context runs and calls (`api`, `workers`, `publishes_events`, `subscription`, `iam_statements`). A subscription reads `infra/subscriptions/<context>.gen.json`, as `infra/local/main.tf` does; never write its events by hand;
   - copy any `terragrunt.hcl` of the tree to `infra/live/<environment>/contexts/<context>/terragrunt.hcl` in every environment, unchanged;
   - when the context calls another API, add a `dependency` on that unit and its `api_url` in `environment_variables`, as Reservation does for Facility; when the frontend calls the new API, change `infra/live/_units/web.hcl` the same way.

   Never give a context a public entry: `context-service` has no input for one, and only `infra/modules/web` creates one. Never edit `infra/live/<environment>/env.hcl` for one context, and never add an entry to `.trivyignore.yaml`.
7. Verify, before you finish:
   - `db/bootstrap.sql` and `db/local.sql` have the roles, the schema, and the passwords of the context, with the membership of the caller in the owner role that the block of Facility grants, and `make db-up` applies its schema;
   - the glossary, the README, and their translations exist, and `ARCHITECTURE.md` and its translation name the context and its processes, with the ECS service of each process;
   - the integration tests of the context connect as its runtime role;
   - for an API whose operations refuse requests that the document allows, such as a reused `Idempotency-Key` (422) or an `If-Match` that is missing (428) or stale (412), `tools/schemathesis/schemathesis.toml` has a `[[project]]` block whose `title` is exactly the `info.title` of the document, as step 9 of the guide shows. Schemathesis ignores a block with another title, and no check notices;
   - for a publisher, the mapping in `internal/adapter/event/` implements the port `EventMapping` of `app`, has a case for each domain event, and its `events_test.go` passes each integration event through `eventtest.AssertMatchesContract`; `make test-integration` runs the integration tests of its outbox and its store;
   - for a worker, its AsyncAPI document exists, its tests turn every example of the schemas that it reads into what it does, and both `infra/local/main.tf` and its unit subscribe it. No check reports a missing subscription;
   - `make check` passes `lint-infra-live`, which fails until the context is in `contexts` and has a unit in every environment;
   - for an API, its document names its callers in `x-callers`, each of them has a client of it, and `make check` passes `lint-contracts` and `lint-callers`; the environment of its service in `compose.yaml` takes `<<: *api-token-keys`.
8. Run `make fmt`, then the slow checks in parts, because `make check-all` takes ten minutes or more and one command has a limit of time: `make lint-sqlc lint-db-docs test-integration test-api-fuzz`, then `make validate-live rehearse-infra test-db-image`, which cover the units and the database, then `make smoke`. They need Docker. Finish with `make check`.
