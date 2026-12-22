# Depend on another context

A context that needs what another context holds either calls the API of the other, or keeps a copy that the events of the other feed (TPL-0005).
Choose before you write either, because the rules of TPL-0033 allow each in different cases, and a call that breaks the rule of one step fails `make check`.
This guide gives those rules, and links to the guides that hold the steps of each way.
The models named here belong to the sample contexts of the template, Facility, Reservation, and Notification; in a repository where `make init` removed them, the `README.md` at the root says where to read them.

## Read the map of the edges first

`make gen` writes the edges between the contexts into [docs/generated/edges.md](../generated/edges.md): who calls which operations of which API, and who receives which versions of which events from whom.
Its sources are the list of the operations of each client of an API and the AsyncAPI documents, so it changes only with them; `gen-check-edges` fails while it differs from what `make gen` writes.
Read it for the two contexts of the new edge: whether a context calls the context that is to call, and whether the context that is to be called calls a context itself.

## Call or copy

- Call the other context when the decision of the context needs the value of this moment, and the context accepts that it cannot decide while the other is down. Reservation calls Facility for the capacity, the opening hours, and the time zone of a room at each booking, and for whether the room is retired.
- Keep a copy that the events of the other feed when the context must work while the other is down, or when the value changes seldom and a value that is a moment old does no harm.
- A context that another context calls calls no context itself, so a request waits for one other context at most. The web server is no context in this rule. A call is therefore allowed only when no context calls the context that is to call, and when the context that is to be called calls no context. Otherwise keep a copy, or record in a decision record of the project why the second step is needed. `lint-arch` fails on the second step (`arch/one-step`).

## Call the API of another context

The steps are in [Add a context](add-a-context.md#steps):

1. Name the calling context in `x-callers` of the API document of the other context (step 1), in the same commit as its client. Without the name, the other API refuses the tokens of the context with 401, and `lint-callers` fails.
2. Generate the client in `internal/adapter/<other>/`, with the operations that the context calls in `output-options.include-operation-ids` of its `oapi-codegen.yaml`, and the adapter that signs a token of the process of the context for each call and translates the answer into the words of the context (step 2). An operation that the list does not name is not in the client. The adapter hands the client an HTTP client that `telemetry.Client` wraps, so that each call is a span of the trace of the request and carries it to the other API in `traceparent` (TPL-0035), as `NewDirectory` of Reservation does; no check notices a client without it, and the trace then stops at the call.
3. Bound the call. Give it a timeout shorter than the time that the server gives the request that it serves, call once in that request, before the transaction of the use case, and answer 503 with a problem of the context and `Retry-After` when the other does not answer in time. No check of the template holds these three for a new client: the tests of the context and review do. Reservation is the model: `NewDirectory` of `adapter/facility/` refuses a timeout longer than half of `httpserver.WriteTimeout`, and a Facility that does not answer becomes the problem facility-unavailable.
4. Give the calling process the base URL of the other API, its own signing key, and a dependency on the other service in `compose.yaml` and in its unit (steps 3, 5, and 6). Write the page of the new problem in `docs/problems/` (step 9). In AWS, the dependency of the unit also gives the security group of the other API, which accepts the context once its list names the API.
5. Run `make gen`. The map gains a row for each operation of the list, and `infra/callers/<context>.gen.json` gains the other API: from it, the unit of the context lets its tasks reach the other API on port 8080, and the other API accept them (TPL-0033). Without the name in `x-callers`, the security groups refuse the call in AWS before the API reads the token.
6. If the context called no API before, give it a key in AWS: add its entry, such as `<context> = ["1"]`, to `key_generations.api_token` in the `env.hcl` of every environment, and give its private key to the process that calls, from the unit `keys`, as in [Add a context](add-a-context.md#steps) (step 6). The other API then gets the public key of the context. Without the entry, the plan of the unit `keys` fails and names the context.

## Keep a copy that events feed

1. Let the other context publish the event that the copy needs: [Add an event](event-changes.md#add-an-event). A context does not know its consumers, so the publisher changes only when it has no such event yet.
2. Subscribe the context to the event: a `receive` operation in its AsyncAPI document, its subscription, and its handler, as [Subscribe to events](event-changes.md#subscribe-to-events) describes.
3. Keep the copy in a table of the context, which its handler writes: add the table as [Change a schema](change-a-schema.md) describes. Store the `sequence` of the event with each row, and drop an event whose `sequence` is lower than the stored one, because events can arrive out of order ([The envelope](event-changes.md#the-envelope)). A copy of a fact that happens once, such as the retirement of a room, needs no `sequence`: the first record stays, and a later event changes nothing (TPL-0031). Record each fact in the inbox of the context, because an event can arrive twice. A copy of personal data is deleted in time ([Keep personal data for a limited time](event-changes.md#keep-personal-data-for-a-limited-time)).
4. Run `make gen`. The map gains a row for each version of an event that the context receives.

## Both ways for one fact

The samples use both ways for the retirement of a room, because each covers what the other cannot:

- Reservation asks Facility for the room at each booking and each rescheduling, and refuses a room that the answer shows retired. The event of the retirement arrives moments later, so the answer is what refuses a booking in between.
- Reservation keeps a copy of the retirements, the table `retired_rooms`, which its consumer writes from `RoomRetired` in the transaction that cancels the reservations of the room that have not ended. Facility knows nothing of reservations, so only the event lets Reservation act on the retirement. The copy also catches a booking that Facility answered just before the retirement: the booking is refused, or its reservation is cancelled with the others.

A decision on a copy races the writer of the copy. A booking reads that the room is not retired, the consumer records the retirement and cancels the reservations that it finds, and the booking stores its reservation after both. Reservation closes the race with an advisory lock of the transaction on the room (`adapter/postgres/queries/rooms.sql`). A booking and a rescheduling take it shared before they read the copy and decide, so they do not wait for each other; the consumer takes it exclusive before it records the retirement. A booking that holds the room commits first, and the consumer then cancels its reservation with the others; one that comes later waits, and reads the retirement. The lock needs no row, so it works for a room that has no row in Reservation yet. Serializable transactions would close the race too, but bookings of one room at the same moment would then fail each other without a cause (TPL-0032).

## Owners by context

The template has no `CODEOWNERS`: one team owns every context of a project (TPL-0033).
A project with more than one team adds `.github/CODEOWNERS`, with a block for each context that names the team that owns it at the paths of the context:

| What | Paths of the context `<context>` |
|---|---|
| Code | `backend/internal/<context>/`, `backend/cmd/<context>/`, `frontend/src/features/<context>/` |
| Contracts | `contracts/http/<context>.openapi.yaml`, `contracts/events/<context>.asyncapi.yaml`, `contracts/events/<context>/` |
| Documents | `docs/contexts/<context>/`, `docs/generated/db/<context>/`, and the pages in `docs/problems/` of the problems that the context answers with, each by its name |
| Units | `infra/live/_units/contexts/<context>.hcl`, `infra/live/*/contexts/<context>/`, `infra/subscriptions/<context>.gen.json`, `infra/callers/<context>.gen.json` |

- The owners of a context review each new caller of its API, because the name of the caller goes into `x-callers` of its API document.
- What no context owns stays with the team that owns the platform: `backend/internal/platform/`, `frontend/src/lib/`, `infra/modules/`, `make/`, `tools/`, and `docs/`. Put the line of that team first: the last pattern that matches a path decides its owners.
- `CODEOWNERS` asks the owners for a review, and stops a merge only when the ruleset of the default branch requires an approving review from code owners. The ruleset of the template requires no approving review ([Configure the repository on GitHub](github-settings.md#ruleset-of-the-default-branch)), so a project with owners changes it.
