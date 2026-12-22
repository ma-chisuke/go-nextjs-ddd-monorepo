# Reservation

Reservation is responsible for the bookings of rooms: it books a room for a period, reschedules a reservation, and cancels it, and it never lets two confirmed reservations of one room overlap.
It is not responsible for the rooms themselves: it asks Facility about a room each time it needs one, and keeps no copy, except the record that a room was retired, which it learns from an event of Facility and which cancels the reservations of the room. Telling the organizer about a booking belongs to Notification, which learns of it from the events of Reservation, and so does reminding the organizer of a reservation that starts soon.
The words below are those of the [glossary](glossary.md).

## Kind of subdomain

Core. The booking rules are what sets the product apart, and they depend on each other: the time zone of a room decides on which day a period falls, that day decides the opening hours, and an overlap can arise between two requests that arrive at the same moment.
So Reservation has a domain model with ports and adapters (TPL-0003, TPL-0004).
The aggregate `Reservation` in `internal/domain/` applies the rules without I/O, and takes the current time and new ids as arguments. The use cases in `internal/app/` load what it needs through ports. Each takes who runs it, the `Actor` of the domain, in its input (TPL-0030); the operations build it from the caller of the request. The rules of who books a room and who changes a reservation look at it (below). Each reads, decides, and stores inside a function that runs in one transaction, again after a conflict with another transaction (TPL-0032).

## Public API

[`contracts/http/reservation.openapi.yaml`](../../../contracts/http/reservation.openapi.yaml):

| Operation | What it does | Problems of its own |
|---|---|---|
| `POST /reservations` (`bookRoom`) | Books a room in the name of the person who calls, and answers 201 with the reservation, its URL in `Location`, and its version in `ETag`. It needs an `Idempotency-Key`: a request repeated with the same key and the same body gets the reservation that the first one made | The rules of a booking (below), [unknown-room](../../problems/unknown-room.md), [room-retired](../../problems/room-retired.md), [room-already-booked](../../problems/room-already-booked.md), [idempotency-key-reused](../../problems/idempotency-key-reused.md), [facility-unavailable](../../problems/facility-unavailable.md) |
| `GET /reservations` (`listReservations`) | Lists reservations, confirmed and cancelled, in the order of their start, a page at a time, for one room or for a window of time | [invalid-cursor](../../problems/invalid-cursor.md) |
| `GET /reservations/{reservationId}` (`getReservation`) | Returns one reservation, with its version in `ETag` | [reservation-not-found](../../problems/reservation-not-found.md) |
| `PATCH /reservations/{reservationId}` (`rescheduleReservation`) | Changes the period or the attendees of a confirmed reservation. Only its organizer may. It needs the version that the client read in `If-Match` | The rules of a booking, [not-the-organizer](../../problems/not-the-organizer.md), [reservation-cancelled](../../problems/reservation-cancelled.md), [reservation-not-found](../../problems/reservation-not-found.md), [unknown-room](../../problems/unknown-room.md), [room-retired](../../problems/room-retired.md), [room-already-booked](../../problems/room-already-booked.md), [facility-unavailable](../../problems/facility-unavailable.md), [precondition-required](../../problems/precondition-required.md), [precondition-failed](../../problems/precondition-failed.md) |
| `POST /reservations/{reservationId}/cancellation` (`cancelReservation`) | Cancels a confirmed reservation. Its organizer may, and so may staff. It needs `If-Match` | [not-the-organizer](../../problems/not-the-organizer.md), [cancellation-too-late](../../problems/cancellation-too-late.md), [reservation-cancelled](../../problems/reservation-cancelled.md), [reservation-not-found](../../problems/reservation-not-found.md), [precondition-required](../../problems/precondition-required.md), [precondition-failed](../../problems/precondition-failed.md) |

The rules of a booking on the period answer with [period-out-of-order](../../problems/period-out-of-order.md), [period-misaligned](../../problems/period-misaligned.md), [period-too-long](../../problems/period-too-long.md), or [period-in-past](../../problems/period-in-past.md). Those on the attendees and the room answer with [no-attendees](../../problems/no-attendees.md), [over-capacity](../../problems/over-capacity.md), or [outside-opening-hours](../../problems/outside-opening-hours.md).
Every operation can also answer with the problems that every API shares: [unauthenticated](../../problems/unauthenticated.md), [malformed-request](../../problems/malformed-request.md), [validation-error](../../problems/validation-error.md), [unsupported-media-type](../../problems/unsupported-media-type.md), [not-found](../../problems/not-found.md), [method-not-allowed](../../problems/method-not-allowed.md), and [internal-error](../../problems/internal-error.md).
An operation that changes a reservation can answer with the shared problem [too-many-conflicts](../../problems/too-many-conflicts.md), when other changes of the same data came in between on each of its three tries.
`bookRoom` answers with the shared problem [forbidden](../../problems/forbidden.md) a person whose token names an id or an email address that a reservation cannot keep; it would refuse a process too, if the document named a context.
Only the private network reaches the API (TPL-0014), and every operation needs a token that says who calls (TPL-0030). The API trusts the callers that `x-callers` of its document names: web alone, which speaks for people (TPL-0033). It holds the public key of web in `API_TOKEN_PUBLIC_KEY_1_WEB`, and one more in `API_TOKEN_PUBLIC_KEY_2_WEB` while a key is replaced. The token of a person names the email address of the person, to which the mails about the reservations that the person books go. The API answers any other request, a token of a context and a token of a person without an address included, with 401.
Each operation hands its use case the actor that the token names: a person with an id, an email address, and roles. No answer names an email address: a reservation names its organizer by the id alone.

## Events

Reservation publishes four integration events. [`contracts/events/reservation.asyncapi.yaml`](../../../contracts/events/reservation.asyncapi.yaml) describes them, and the JSON Schemas in [`contracts/events/reservation/`](../../../contracts/events/reservation/) define their data.

| Event | When Reservation publishes it |
|---|---|
| `reservation.ReservationConfirmed.v1` | When a room is booked |
| `reservation.ReservationRescheduled.v1` | Each time a reservation is rescheduled, with the new period and attendees and the rest of the reservation |
| `reservation.ReservationCancelled.v1` | When a reservation is cancelled: because a person asked for it, or because its room was retired, which `reason` says |
| `reservation.ReservationReminderDue.v1` | When a confirmed reservation starts within 30 minutes, once for each start: the job `remind-organizers` (below) finds it |

- Each change of the domain returns its domain event: `ReservationConfirmed`, `ReservationRescheduled`, `ReservationReminderDue`, or `ReservationCancelled`. In the function of the change, the use case hands the domain events to the mapping, through the port `app.EventMapping`, with the version of the reservation after the change, which the statement of the change returned. The mapping, in `internal/adapter/event/`, is the only code that knows the published contract (TPL-0031). It returns the integration events of each domain event, none, one, or several: CloudEvents envelopes whose `subject` is the id of the reservation, whose `sequence` is that version, and whose `factid` is a new id of the fact, the same in every envelope of one domain event. The use case hands the envelopes to the store of events, which writes them to the table `outbox` in the transaction of the change (TPL-0013). So an event is stored if and only if its change commits. A refused change stores no event, and neither does a booking that comes again with its idempotency key.
- The relay of the platform (`internal/platform/outbox`) reads the outbox in the order of the event ids, which is close to the order of the changes, hands each event to the broker, and then marks it as published. It keeps the order of each reservation: an event waits while an earlier event of its reservation, one with a lower `sequence`, waits in the outbox, and the events of other reservations go on (TPL-0031). The outbox holds the `subject` and the `sequence` of each event in columns of their own for that. `NewRelay` in `module.go` builds it for a broker. Several relays can run at once, and each event goes to the one that takes it first.
- The relay runs as a process of its own, `reservation relay`: the command of Reservation with the argument `relay`, from the image of the API (TPL-0014). It publishes to the EventBridge bus that `EVENT_BUS_NAME` names, through `platform/awsevents`, and refuses to start when that bus does not exist.
- Delivery is at least once. When a relay stops after it handed an event to the broker and before it marked the event, the event is published again, with the same `id`. Events of one reservation can also arrive out of order, because the bus behind the relay keeps no order. A consumer records in its inbox the `factid` of each event that it handled, which every envelope of one fact carries. When the order matters, it compares the `sequence` of the events of a reservation. The `time` is for a person who reads the event.
- The relay deletes a published event from the outbox after a retention period, seven days by default.
- No event is dropped silently. A domain event for which the mapping has no case fails the change; a domain event that stays inside the context has a case that publishes nothing. An event of the outbox that cannot be read stays there and is logged as an error, and an event that the broker refuses stays there with a warning. Either holds up the later events of its reservation, and the relay goes on with the other events.
- The tests of the mapping check every integration event that it makes against the JSON Schema of its type, and fail for a type of domain event without a case.

Reservation receives one event of another context, which a receive operation of the same AsyncAPI document names. A rule of the unit of Reservation in AWS selects it from the bus into the SQS queue of Reservation, and `make gen` writes what the queue receives into `infra/subscriptions/reservation.gen.json` (TPL-0031).

| Event | What Reservation does |
|---|---|
| `facility.RoomRetired.v1` | Records that the room was retired, and cancels each confirmed reservation of the room that ends after the retirement (`RetireRoom`) |

- The consumer runs as a process of its own, `reservation consumer`: the command of Reservation with the argument `consumer`, from the image of the API. It reads the queue that `EVENTS_QUEUE_URL` names, through `platform/awsevents`, and continues the trace of the request that retired the room (TPL-0035).
- The handler in `internal/adapter/event/` is the anticorruption layer: it reads the data of the event, ignores the properties that it does not read, and hands `RetireRoom` the room and the instant of its retirement, as the process of Reservation (TPL-0030). An event of another type, and one whose data breaks its contract, is an error, and ends in the dead-letter queue.
- `RetireRoom` does its work in one transaction, through `Transactions.HandleFact`, over `HandleFact` of `platform/postgres`. The transaction records the `factid` in the table `inbox`, and the retirement in the table `retired_rooms`. It then cancels each reservation with `Reservation.CancelForRetiredRoom`, which stores the event `ReservationCancelled` with the reason `room-retired` in the outbox. A fact that the inbox holds changes nothing and stores no event; two deliveries of one fact at the same moment have one effect. When one cancellation fails, nothing of the transaction is stored, the fact included, and the event comes again.
- It selects the reservations by the instant of the event, not by the clock: a reservation that ended after the retirement, but before the consumer handled the event, is cancelled too.
- The line of the use case names the room in `aggregate_id`, with the envelope of the event: one line for the event, whatever it cancelled. The handler logs a line for each reservation that it cancelled, with `reservation_id`, and a line when the fact was handled before.
- The events of Facility hold no personal data, so the document declares no retention: the queues keep a message for 14 days, and nothing deletes the rows of `inbox` and `retired_rooms`.

## Jobs

Reservation has one job: scheduled work that a schedule of EventBridge Scheduler starts (TPL-0036).
The command of Reservation names it, with its handler, in its list `jobs`, and [`infra/live/_units/contexts/reservation.jobs.json`](../../../infra/live/_units/contexts/reservation.jobs.json) gives it its schedule and its way. lint-arch fails when the two do not name the same jobs (`arch/job-list`).

| Job | Schedule | What it does |
|---|---|---|
| `remind-organizers` | Every 5 minutes, through the queue of Reservation | Reminds the organizer of each confirmed reservation that starts within 30 minutes, once for each start (`RemindOrganizers`) |

- The schedule puts a message on the SQS queue of Reservation: the envelope of an event of the type `reservation.job.remind-organizers`, with the time for which the invocation was scheduled (the first way of TPL-0036). The consumer of Reservation, which reads the queue for its events, hands it to the handler of the job in `internal/adapter/jobs/`, through `platform/job`. A job that the list does not name is an error, and ends in the dead-letter queue.
- The handler hands `RemindOrganizers` the invocation, as the process of Reservation (TPL-0030). The use case does its work in one transaction, through `Transactions.RunJob`, over `RunJob` of `platform/postgres`. The transaction records the fact of the invocation, which `platform/job` makes from the job and the time for which it was scheduled, in the table `inbox`, and takes the lock of the job, an advisory lock of the transaction. An invocation that comes again changes nothing. A run while another run holds the lock does nothing and ends without an error; its invocation counts as handled, and the next invocation does the work.
- The use case selects the confirmed reservations that start after now and at most `ReminderNotice`, 30 minutes, from now, and whose organizer was not reminded of that start, the earliest first. It reminds 100 of them at most (`app.RemindersPerRun`); the others wait for the next run, and the handler says in a line that the run stopped at the limit. It decides by the clock, not by the time for which the invocation was scheduled.
- Each reminder is a change of the reservation, `Reservation.Remind`, which stores the start of which the organizer was reminded in the column `reminded_for`, and the event `ReservationReminderDue` in the outbox. A reservation that was rescheduled after its reminder starts at another time, so it is due again for its new start. When one reminder fails, nothing of the transaction is stored, the fact included, and the invocation comes again.
- The line of the use case names no aggregate, and names the invocation as it names the envelope of an event: one line for each invocation, whatever it reminded. The handler logs a line for each reservation whose organizer is due a reminder, with `reservation_id`. `platform/job` logs a line for each invocation, with `job`, `scheduled_time`, and how the run ended.
- Locally, AWS Emulator invokes the schedule too, every five minutes; `make job CONTEXT=reservation JOB=remind-organizers` runs the job at once, as [Run the services locally](../../guides/run-locally.md#run-a-job) says.

## Rules

- A reservation books one room for a period, for a number of attendees, made by its organizer, the person who signed in and booked it. It is confirmed or cancelled.
- The organizer is the id of the person, with at most 255 characters, and the email address of the person at the time of the booking, to which the mails about the reservation go. A process books nothing. A reservation booked before people signed in to book has the address alone, and no organizer id.
- Only the organizer reschedules a reservation. The organizer, or staff, a person with the role `staff`, cancels it, also when another person booked it. A process does neither. No one reschedules a reservation without an organizer id, and only staff cancels it. Every caller reads and lists the reservations.
- The rule of who may change a reservation comes before every other rule about it: the use case asks it as soon as it has read the reservation, before the version, the state, and the period. So a caller who may not change a reservation gets not-the-organizer whatever version it names and whatever state the reservation is in.
- A period ends after it starts, starts and ends on a quarter hour, lasts at most 4 hours, and does not start in the past. It includes its start and excludes its end, so one reservation may end when the next one starts.
- At least 1 person attends, and the attendees fit the capacity of the room.
- The period lies inside the opening hours of the room on one day, read in the time zone of the room.
- A retired room takes no booking, and no reservation of it is rescheduled, whatever the period and the attendees: the domain refuses with room-retired before it looks at them. Facility says when a room was retired, and so does the record of `retired_rooms` once Reservation handled the event, which refuses also when Facility answered before the retirement. A reservation that is cancelled already says so first.
- When Facility retires a room, Reservation cancels each confirmed reservation of the room that ends after the retirement, also one that has started or starts within 30 minutes: nobody asks for the cancellation, so no notice applies. Its event says why, and the room is not free afterwards. A reservation that ended by the retirement, and a cancelled one, stay as they are.
- A booking or a rescheduling and the retirement of its room never pass each other. The use case holds the room (`RoomStore.Hold`, an advisory lock of the transaction, shared, on a key of the room) before it reads the record of the room and decides. `RetireRoom` locks the room (`RoomStore.Retire`, the same lock, exclusive) before it records the retirement and selects the reservations. So once the retirement committed, no confirmed reservation of the room ends after it, and no booking or rescheduling stores one later. Bookings of one room hold it at the same time, and wait only for a retirement of the room.
- Two confirmed reservations of one room never overlap. The use case checks first, and the exclusion constraint `reservations_no_overlap` decides between two requests that store at the same moment.
- A rescheduled reservation follows the same rules as a new one. A cancelled reservation is neither rescheduled nor cancelled again.
- A reservation can be cancelled until 30 minutes before it starts. Once it is cancelled, its room is free for its period.
- The organizer of a confirmed reservation is reminded of its start once, within 30 minutes before it starts. A reservation that was rescheduled since is reminded again, of its new start. A cancelled reservation, and one that has started, is not reminded.
- Each change names the version of the reservation that it read, and fails when the reservation changed since (optimistic locking).
- Inside the use case, a write that finds the reservation changed since the use case read it runs the use case again from its read, up to three runs. The version that the client read is compared on each run, so a change that the client made on an old version is refused, never run again.
- A booking that comes again with the same idempotency key and the same content books nothing new and gets the first reservation; with other content, it fails.

The numbers are constants of the domain: `PeriodStep`, `LongestPeriod`, and `CancellationNotice` in `internal/domain/period.go`, `ReminderNotice` in `internal/domain/reservation.go`, and `LongestPersonID` and `LongestEmail` in `internal/domain/organizer.go`. The rules of who changes a reservation are the methods `MayReschedule` and `MayCancel` of `Reservation`, and the role is `RoleStaff` in `internal/domain/actor.go`.

## What Reservation needs from other contexts

For each booking and each rescheduling, Reservation needs the capacity, the opening hours, and the time zone of the room, and whether it was retired, which Facility owns.

- The port `RoomDirectory` in `internal/app/` says what Reservation needs, in its own words.
- The adapter `internal/adapter/facility/` implements it with `GET /rooms/{roomId}`, through the client that oapi-codegen generates from `contracts/http/facility.openapi.yaml`. It translates the room of Facility into `domain.Room`, with the instant of `retiredAt` when Facility retired the room, so no type of Facility leaves the adapter (TPL-0005).
- Facility's problem room-not-found becomes [unknown-room](../../problems/unknown-room.md). A failure of Facility, an answer that cannot be used, or no answer within 3 seconds becomes [facility-unavailable](../../problems/facility-unavailable.md), with `Retry-After`.
- A use case asks once for each request, before the function of its transaction, which runs again after a conflict (TPL-0032); a booking that comes again with its key does not ask. The timeout of the call is at most half of the time that the server gives a request to answer (`httpserver.WriteTimeout`, 30 seconds): `NewDirectory` refuses a longer one, so a Facility that does not answer leaves the request time for the 503 (TPL-0033).
- Reservation may call Facility because its own API document names web alone: a context that another context calls does not call a context itself (TPL-0033, `arch/one-step`).
- The command reads the base URL of Facility from `FACILITY_API_URL`, and the private key with which the adapter signs a token of the process of Reservation for each call from `API_TOKEN_SIGNING_KEY`. Facility trusts it as the issuer `reservation` (TPL-0030). A refusal of the token, 401, becomes facility-unavailable as well.
- The tests of the adapter run against a fake of Facility that validates each request of the adapter, and each answer that the fake gives, against Facility's API document. A change to that document that the adapter does not follow fails them.

## Screens

The frontend books rooms with the feature `frontend/src/features/reservation/`, which calls this API from the server of Next.js only (TPL-0014). It knows a room in its own words (`room.ts`): the page gets the room from Facility, and `frontend/src/app/_compose/` turns it into those words, as `adapter/facility` does here.

| Page | What it shows | Operations |
|---|---|---|
| `/rooms/{roomId}` | The reservations of the room on one date in its time zone, with links to the dates around it, and the form that books the room on that date, unless the room is retired. The reservations of the person who signed in are marked | `listReservations`, `bookRoom` |
| `/reservations/{reservationId}` | The reservation with its room, which it marks as retired where it is, and, while it is confirmed, the forms that reschedule and cancel it, each for the person who may use it. A reservation of a retired room is not rescheduled | `getReservation`, `rescheduleReservation`, `cancelReservation` |

- A person reads and enters the period in the time zone of the room; `period.ts` turns it into the instants of the API, and says when the clocks of the zone skip a time.
- The form that books has no field for the organizer: it says under which email address the person who signed in books.
- The pages say whether the person who signed in organizes a reservation, and show the email address of no one. The page of a reservation offers each form only to the person who may use it (`organizer.ts`); the API decides all the same, and its refusal shows the words of not-the-organizer.
- The form that books sends an `Idempotency-Key` that the server of Next.js makes when it renders the form, and keeps it with a fingerprint of the booking that went out with it. The same booking, sent again, books once; another booking from the same form gets a new key (`booking.ts`).
- The forms that reschedule and cancel send the version that the page showed in `If-Match`. On precondition-failed or reservation-cancelled, the page shows a notice and the reservation as it is now (`changes.ts`).
- The screens learn that a room is retired from Facility, through the page and `app/_compose/` (`retired` of `room.ts`), not from the copy of this context. A booking or a rescheduling from a page that was read before the room was retired gets room-retired: the form shows it in words of its own, and the page shows the room as it is now.
- Each kind of problem that a person can act on has words of its own, at the field that it is about where there is one (`problems.ts`). Any other problem shows its title and detail as they are.
