---
name: change-event
description: Change or add an integration event, its JSON Schema in contracts/events/<context>/, its AsyncAPI message, the mapping in the publisher, and what each consumer reads; or subscribe a context to events. Use when a change touches a domain event that other contexts see, or when lint-events or lint-events-breaking reports a finding.
---

# Change an event

Follow `docs/guides/event-changes.md`. It has the rules of `lint-events` and `lint-events-breaking`, when a change needs a new version, and the steps to add an event or to subscribe a consumer; this skill adds only what to decide and to verify.

## Steps

1. Decide first whether every consumer of the current version can still read the change. If not, the change is a new version in a new file, `<Name>.v<N+1>.json`, and the old file stays as it is at the base. Never edit or delete a schema file to make `lint-events-breaking` pass. A consumer moves to the new version, and the old one goes, in the steps and the releases that the guide describes under "Move a consumer to a new version" and "Delete a version"; never put two of those steps into one change.
2. Change the JSON Schema before any Go code, then the AsyncAPI document of the publisher. Keep the object open, and give every property a `description` and the schema an example of real data. Mark each property that holds personal data with `"x-personal-data": true`. For how many days a consumer keeps that data is a decision of a person: ask for the number, and do not choose it yourself.
3. In the publisher, give the domain event a case in the mapping in `internal/adapter/event/events.go`, behind the port `EventMapping` of `app`, and add a sample of it with the integration events that it expects to `events_test.go`, which passes each through `eventtest.AssertMatchesContract`. A domain event that stays inside the context gets a case that returns no event; never leave a domain event without a case. Keep the data of events out of `app` and `adapter/postgres`: the use case hands the envelopes from the mapping to the store of events.
4. In each consumer that handles the event, add a `receive` operation to its AsyncAPI document and run `make gen`, which writes its subscription, the constant of the type, and the row of the version and its receiver in the map of the edges, `docs/generated/edges.md`. A consumer that keeps a copy of what the publisher holds follows `docs/guides/depend-on-a-context.md`. Then give the constant a case in the handler in `internal/adapter/event/`, read the data there, keep the use case idempotent through the inbox, by `factid`, and check that the test that reads every example of the schema covers the new type.
5. For a new consumer, follow "Subscribe to events" in the guide: its AsyncAPI document with `receive` operations, its subscription in `infra/local/main.tf` and in its unit, its command, and its service in `compose.yaml`. No check reports a missing AsyncAPI document of a consumer, so verify it yourself.
6. Verify, before you finish:
   - the READMEs of the publisher and of each consumer in `docs/contexts/`, and their translations, list the event;
   - `infra/subscriptions/<consumer>.gen.json` names the `type` of the event, if a consumer handles it. After a change of it or of `infra/local/`, run `make aws-apply` before `make test-integration`, and `make validate-live` after a change of it or of the unit.
7. Run `make fmt`, then `make check`. Run `make test-integration` too: it needs Docker, takes about a minute, and runs the tests that compare whole events, such as those of the relay. `make smoke` runs the scenario of `backend/test/smoke/`, if there is one, through the running system. Do not wait for `make check-all`: it takes ten minutes or more, and CI runs it.
