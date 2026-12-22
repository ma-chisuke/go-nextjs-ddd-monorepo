---
status: accepted
date: 2026-12-10
---

# TPL-0031: An event carries the sequence of its aggregate and the id of its fact, and a consumer declares what it reads in one place

## Context and Problem Statement

TPL-0013 decided how an event travels: an outbox, a relay, EventBridge, and a queue for each consumer.
It left the rules of the event itself thin, and a review of the architecture on 2026-12-06 found eight places where a project would have to invent them.

1. A consumer cannot tell the order of two events. The envelope carries a `time`, which a task reads from its own clock before the commit: the clocks of two tasks differ, and the task that reads the time first does not always commit first. The relay leaves a row that failed in the outbox and publishes the rows after it, so events of one reservation overtake each other.
2. A change of version loses a message or doubles it. Each integration event gets a new id, and Notification deduplicates by that id, so a fact that is published as two versions sends two mails. A consumer deletes an event of a type that it does not know.
3. One domain event maps to exactly one integration event. A context cannot keep a domain event to itself, and cannot publish two versions side by side. A context without a domain layer (TPL-0003) has no described way to publish at all.
4. A reschedule publishes `ReservationConfirmed`, so a consumer cannot tell it from a booking.
5. TPL-0004 names `adapter/event/` for the code of events. The code is in `adapter/postgres/events.go` and in `app/events.go`.
6. What a consumer subscribes to is written by hand in four places: its AsyncAPI document, `infra/local/`, its unit, and constants in its code. No check sees that they agree, and nobody can tell by machine who reads which version.
7. `platform` has no part for deduplication. Notification leans on a unique constraint of its own table.
8. The address of the organizer travels in events into every queue, dead-letter queue, and table of a consumer, and nothing says how long each keeps it.

The envelope and these rules are a contract of every project that copies the template, so they are decided before 1.0.0.

What does an event carry, and what must a publisher and a consumer do, so that order, a change of version, and personal data are handled the same way in every context?

## Decision Drivers

- The bus promises no order and delivers at least once (TPL-0013). The rules must hold with that, and not hope for more.
- A consumer must be able to move to a new version of an event without losing a message and without acting twice.
- The publisher does not know its consumers (TPL-0013), and the domain does not know the published contract (TPL-0004, TPL-0005).
- What a machine can check is checked by a machine (TPL-0020), and what must agree in several places is written in one.
- A failing consumer or a failing context does not stop another (TPL-0014).
- Personal data is not spread further, or kept longer, than someone decided.

## Considered Options

For the order:

- A sequence of the aggregate in the envelope, which a consumer compares, and a relay that keeps the order of one aggregate
- FIFO queues with the aggregate as the message group
- The `time` of the envelope, as today

For one fact in two versions:

- An id of the fact in the envelope, which every version of the fact shares
- The id of the event alone, and a rule that a consumer never subscribes to two versions at once

For subscriptions:

- The AsyncAPI document of the consumer as the one source, from which the rest is generated
- Four places written by hand, and a check that compares them

For personal data:

- A mark in the JSON Schema, and a retention that each consumer declares
- Events without personal data, and a consumer that asks the API of the publisher for it

## Decision Outcome

Chosen options: "A sequence of the aggregate in the envelope", "An id of the fact in the envelope", "The AsyncAPI document of the consumer as the one source", and "A mark in the JSON Schema, and a retention that each consumer declares", because they work on a bus without order, they let a machine see who reads what, and they keep a consumer independent of the publisher at run time.

This record adds to TPL-0013, and settles the point that it left open.
The rules are as follows.

**The envelope.**

- An envelope gains three attributes, each an extension attribute of CloudEvents.
- `sequence` is the version of the aggregate after the change that the event reports. It is named after the sequence extension of CloudEvents, and the implementation takes the form of its value from there.
- `factid` identifies the fact. Every envelope that reports the same fact carries the same value: the versions of one event, and an event that is delivered twice. The `id` stays the id of one envelope.
- `traceparent` carries the trace of the request that caused the change. TPL-0035 decides how it is filled and read: the adapter that records the event writes the trace of its request, and the relay and each consumer continue that trace.
- The envelope does not carry the actor (TPL-0030), so that a value that names a person is not copied into every event. Where the person is part of the fact, such as the organizer of a reservation, the data of the event holds it. A consumer runs its use case as the process of its context.

**Order.**

- A publisher gives every change of an aggregate a higher version, and the store writes that version into the envelope with the change.
- A context without a domain layer that publishes keeps a version on the rows that it publishes about.
- The relay does not publish an event while an earlier event of the same `subject` waits in the outbox. Events of other subjects go on.
- The data of an event holds enough of the state for a consumer that sees this event alone. A consumer that keeps state stores the sequence with it, and drops an event whose sequence is lower than the one that it holds.
- A consumer that needs every event of an aggregate answers a gap in the sequence with an error, so that the event comes again after the missing one. The sample has no such consumer.
- The `time` of the envelope says when the change happened, for a person who reads it. No rule compares two of them.

**Versions.**

- While a publisher publishes two versions of an event, both envelopes of a fact carry the same `factid` and the same `sequence`.
- A consumer deduplicates by `factid`, not by `id`.
- A consumer moves to a new version in three steps: it releases code that reads both versions, then changes its subscription, then removes the code for the old version.
- A consumer answers an event of a type that it does not read with an error, so that the event ends in its dead-letter queue. Such an event means that the subscription and the code disagree.
- A version of an event that no AsyncAPI document of the repository receives may be deleted, with its mapping. `lint-events-breaking` allows that deletion and no other.

**From a domain event to integration events.**

- The mapping returns zero, one, or several envelopes for a domain event. A domain event that stays inside the context has a case that says so.
- The mapping is behind a port of `app`, and `adapter/event/` implements it. A use case hands the envelopes to the store, which writes them to the outbox in the transaction of the change.
- A context without a domain layer publishes through the same port and the same outbox: its use case names the fact, and the adapter builds the envelope.
- An event names what happened. A reschedule publishes `ReservationRescheduled`, a new event of the sample, and `ReservationConfirmed` reports a booking alone.

**The consumer.**

- The handler of a consumer is in `adapter/event/`. It reads the data of an event, translates it into the words of its context, and calls a use case. `app` no longer reads the data of another context.
- `platform` gets an inbox: a table in the schema of the consumer that holds each `factid` that the consumer has handled. The handler records the `factid` in the transaction of the use case, and skips an event whose `factid` is already there. The record on transactions decides how a use case opens that transaction.
- The inbox covers what the transaction covers. An effect outside the database, such as a mail, can still happen twice when a task stops between the effect and the commit.

**Subscriptions.**

- The AsyncAPI document of the consumer is the one source of what it subscribes to. `make gen` writes from it the pattern of the rule, which `infra/local/` and the unit of the context both read, and the list of types that the code of the consumer accepts.
- No subscription is written by hand in a second place.

**Personal data.**

- The JSON Schema of an event marks each property that holds personal data.
- A consumer that receives a message with such a property declares, in its AsyncAPI document, for how many days it keeps the data.
- The retention of the queue and of the dead-letter queue of the consumer is generated from that number.
- The outbox of the publisher keeps a published row for seven days (TPL-0013), and that row holds the same data.

### Consequences

- Good, because a consumer can drop a stale event and see a gap, on a bus that promises no order.
- Good, because a publisher can publish two versions of a fact, and a consumer that sees both acts once.
- Good, because an event of an unknown type is set aside where a person finds it, and no longer vanishes.
- Good, because a machine can tell who reads which version, so a version that nobody reads can go. This was open in TPL-0013.
- Good, because a context can keep a domain event to itself, and a context without a domain layer can publish.
- Good, because the place of the code and TPL-0004 agree again.
- Bad, because the events of the sample change, and `ReservationRescheduled` breaks its consumer. This happens before 1.0.0 for that reason.
- Bad, because an event that the bus keeps refusing now holds up the later events of its aggregate. TPL-0013 already named the gap behind it: the relay counts no attempts and sets nothing aside. What shows such a row to a person is the age of the oldest waiting row of the outbox, which the relay reports as a metric (TPL-0035).
- Bad, because the relay does more work for each batch, to see whether an earlier event of a subject waits.
- Bad, because a mail can still be sent twice.
- Bad, because more files are generated, and more checks run.
- Bad, because the check on retention sees the queues alone. How long a consumer keeps the data in its own tables is declared by the same number and held by review.
- Bad, because a consumer outside the repository is invisible to the rule on deleting a version.

### Confirmation

- The tests of `platform/event` refuse an envelope without `sequence` or without `factid`.
- `lint-events` fails for a publisher's AsyncAPI document whose envelope lacks the three attributes.
- The test of the mapping fails for a type of domain event without a case, as today, and accepts a case that publishes nothing.
- The integration tests of the outbox prove that an event waits while an earlier event of its subject is not published, and that events of other subjects go on.
- The tests of the inbox, in `platform`, deliver one fact twice, at the same moment and as two versions, and expect one effect.
- The tests of a consumer expect an error for an event of a type that its AsyncAPI document does not name.
- A check of `make check` fails when the generated pattern or the generated list of types differs from what `make gen` writes.
- `lint-events` fails for a consumer that receives a message with a marked property and declares no retention.
- A rule of `lint-arch` fails for a package of `app` that decodes the data of an envelope.
- `make smoke` books, reschedules, and cancels a reservation, and waits for three different mails.

## Pros and Cons of the Options

### A sequence of the aggregate in the envelope

- Good, because the number follows the order of the commits, which no clock does.
- Good, because a consumer sees a gap, which a time cannot show.
- Bad, because every publisher needs a version on what it publishes about.

### FIFO queues with the aggregate as the message group

- Good, because the queue hands the events of one aggregate to the consumer in order.
- Bad, because the bus before the queue promises no order (TPL-0013), so the queue orders only what reaches it.
- Bad, because a consumer must still be idempotent, and still needs the id of the fact across versions.

### The `time` of the envelope

- Good, because nothing changes.
- Bad, because the clocks of two tasks differ, and the time is read before the commit.

### An id of the fact in the envelope

- Good, because two versions of one fact are one fact to a consumer.
- Bad, because the envelope has two ids, and a reader must learn which is which.

### The id of the event alone

- Good, because the envelope stays as it is.
- Bad, because a consumer cannot subscribe to two versions while it moves, so it must switch its code and its rule at the same moment, and tasks of the old code lose the new version.

### The AsyncAPI document of the consumer as the one source

- Good, because the places cannot disagree.
- Good, because the documents say who reads what.
- Bad, because `make gen` grows by one generator.

### Four places written by hand, and a check that compares them

- Good, because nothing is generated.
- Bad, because a person still writes the same thing four times, and the check must read four formats.

### A mark in the JSON Schema, and a retention that each consumer declares

- Good, because a consumer works while the publisher is down.
- Good, because the queues follow the declared number.
- Bad, because the data is still copied to each consumer.

### Events without personal data

- Good, because personal data stays in one context.
- Bad, because the consumer calls the publisher for every event, so it stops when the publisher stops (TPL-0014).
- Bad, because the answer is the state of the moment of the call, not of the fact.

## More Information

- [CloudEvents extensions](https://github.com/cloudevents/spec/tree/main/cloudevents/extensions): the sequence extension and the distributed tracing extension, from which `sequence` and `traceparent` take their names.
- TPL-0013 (the path of an event), TPL-0004 (`adapter/event/`), TPL-0005 (the anticorruption layer), TPL-0030 (the actor).
- The implementation changes the passages of TPL-0004, TPL-0005, and TPL-0013 that describe the code, the guide [Change an event](../../guides/event-changes.md), and `backend/AGENTS.md`.
- Two sentences pointed to "the record on observability" until 2026-12-19. That record is TPL-0035, and they now say what it decided.
- Since 2026-12-22 Reservation keeps state from an event: the retirement of a room, from `RoomRetired`. It does not store the sequence with it, because a room is retired once: the first record stays, and a second event of the room changes nothing. A consumer that keeps state which later events change stores the sequence, as this record says.
- Since 2026-12-23 the inbox of a context also holds the facts of the invocations of its jobs (TPL-0036). The consumer makes the id of such a fact from the type of the job and the time for which the invocation was scheduled, and its `sequence` is that time in seconds. A timer of the consumer deletes such a row after 29 days (`job.InvocationRetention`), when no delivery of its invocation can come any more. The facts of events stay.
