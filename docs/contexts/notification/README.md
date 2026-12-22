# Notification

Notification is responsible for telling the organizer of a reservation, the person who made the booking, about it: it sends a mail when a reservation is confirmed, when it is rescheduled, when it is cancelled, and when it starts soon.
It is not responsible for the reservations themselves: Reservation is, and Notification knows of them only what the events of Reservation carry.
The words below are those of the [glossary](glossary.md).

## Kind of subdomain

Supporting. Sending a mail when something happened is needed, but it does not set the product apart, and Notification has one rule of its own: each fact sends its mail once.
So Notification is a transaction script (TPL-0003): it has no `domain` package. Its handler in `internal/adapter/event/` reads each event and calls a use case in `internal/app/` as the process of Notification (TPL-0030), which calls the queries that sqlc generates and hands the mail to a mailer (TPL-0031).
It is not a generic subdomain, because the texts and the choice of the events to tell are its own; only the delivery of the mail is generic, and the mail server does that.

## Public API

None. Notification is a worker: it receives the events of Reservation from a queue of its own, and answers no request, so it has no API document and no problems.
Other contexts reach it only by publishing events (TPL-0005, TPL-0013).

## Events

Notification publishes no event. It consumes these events of Reservation, as [`contracts/events/notification.asyncapi.yaml`](../../../contracts/events/notification.asyncapi.yaml) declares:

| Event | Contract of its data | What Notification does |
|---|---|---|
| `reservation.ReservationConfirmed.v1` | [`ReservationConfirmed.v1.json`](../../../contracts/events/reservation/ReservationConfirmed.v1.json) | Sends the organizer a mail that the reservation is confirmed, with its period and attendees. Reservation publishes this event when a room is booked. |
| `reservation.ReservationRescheduled.v1` | [`ReservationRescheduled.v1.json`](../../../contracts/events/reservation/ReservationRescheduled.v1.json) | Sends the organizer a mail that the reservation is rescheduled, with its new period and attendees, which replace the ones before. |
| `reservation.ReservationCancelled.v1` | [`ReservationCancelled.v1.json`](../../../contracts/events/reservation/ReservationCancelled.v1.json) | Sends the organizer a mail that the reservation is cancelled. When its `reason` is `room-retired`, the mail says that the room was retired and asks the organizer to book another room; with `requested`, with no `reason`, and with a value that Notification does not know, it says that the room is free again. |
| `reservation.ReservationReminderDue.v1` | [`ReservationReminderDue.v1.json`](../../../contracts/events/reservation/ReservationReminderDue.v1.json) | Sends the organizer a mail that the reservation starts soon, with its period, its room, and its attendees. Reservation publishes this event once for each start of a confirmed reservation, within 30 minutes before it, from its job `remind-organizers`; a reservation that was rescheduled since gets one more for its new start. |

The worker is the command `notification` (TPL-0014). It reads the events from the SQS queue that `EVENTS_QUEUE_URL` names, `notification-events`, into which a rule of Notification selects these four types from the event bus. The module `infra/modules/event-subscription` creates the queue, its dead-letter queue `notification-events-dlq`, the rule, and the dead-letter queue of the target of the rule, `notification-events-undelivered`, which holds an event that the bus could not deliver to the queue; locally, `infra/local/main.tf` calls it, and in AWS, the unit `infra/live/_units/contexts/notification.hcl`. Both read the sources and the types from `infra/subscriptions/notification.gen.json`, which `make gen` writes from the AsyncAPI document, with the constants that the handler in `internal/adapter/event/` switches on (TPL-0031).

An event of any other type fails, and so does an event of one of these types whose data breaks its contract, such as one without the address of the organizer. Such an event comes again, and after the last attempt the broker sets it aside in the dead-letter queue of Notification, where a person finds it (TPL-0031). An event of another type there means that the rule of Notification and its code disagree.

## How the mail goes out

The use case hands each mail to the port `Mailer`. The command `notification` chooses the adapter from its environment when it starts, and one line of its log names the choice.

| Variable | Use |
|---|---|
| `SMTP_ADDR` | The host and port of an SMTP server, such as `mailpit:1025`. When it is set, the adapter `smtp` speaks plain SMTP to that server, without authentication or TLS. The local system sets it, so its mail goes to Mailpit. When it is not set, the adapter `ses` sends the mail through Amazon SES, with `SendEmail` of the SES API v2. |
| `MAIL_FROM` | The address that the mail comes from, such as `Room booking <rooms@example.com>`. Both adapters need it. With SES, a verified identity of SES, such as the domain `example.com`, must cover it. |
| `AWS_REGION` | The region of the queue, and of SES. ECS sets it. |

Both adapters send the same mail: to one recipient, with the subject, and with the body in plain text in UTF-8.
In AWS, the SDK reaches SES at its default endpoint, and the role of the task must allow `ses:SendEmail` on the identity of the sender.
The team creates and verifies that identity in its account, outside this repository. While the account is in the sandbox of SES, SES also delivers only to verified addresses.

A mail that fails makes the handling of its event fail, whatever the cause: the record rolls back, and the event comes again.
For a throttling or an error of the service, the SDK makes up to three attempts within one handling before the handling fails.
A refusal makes every delivery fail: a permanent answer (5xx) of the SMTP server, or an answer of SES such as `MessageRejected`, which SES gives for a sender that no verified identity covers. After the last delivery, the event waits in the dead-letter queue, as an event whose data breaks its contract does.
Most refusals end when a person fixes the account or the identity. The events can then be moved back from the dead-letter queue to the queue, and send their mail ([Send events again](../../guides/redeliver-events.md)).

## Rules

- Each fact sends its mail once, although delivery is at least once (TPL-0013), and a publisher may report a fact in two versions of its event, as two envelopes with the same `factid` and different ids (TPL-0031). In one transaction, Notification records the mail in `notifications`, its inbox, whose unique index on the fact id refuses a second record, then sends the mail, and commits. When the record is there already, it sends nothing. The inbox of `platform/postgres` runs these steps (`ActOnFact`), once and never again: a new try could send the mail twice.
- Two deliveries of one fact at the same moment send one mail, as one envelope or as two: the second record waits for the transaction of the first, and finds the record after its commit.
- When the mail fails, the record rolls back, and the event comes again later.
- A mail is sent twice when the commit of its record fails after the mail went out. The event comes again and finds no record. Delivery at least once cannot avoid this without the help of the mail server, which would have to recognize the mail when it comes again. Notification keeps the window short: once the mail is sent, the commit no longer stops at the deadline of the delivery.
- Notification keeps the address of the organizer for 14 days in each place, as `x-personal-data-retention-days` of its AsyncAPI document declares (TPL-0031). Its queue and its dead-letter queue drop a message 14 days after it was sent, and the queue of the undelivered events 14 days after it arrived there, which can be a day after the event. The archive of the bus keeps every event for `event_archive_retention_days` of `env.hcl`, 7 days in prd, below these 14. The worker deletes a row of `notifications` 14 days after its mail was sent, with the use case `Retention.DeleteMails`, as the process of Notification; it looks at its start and then once an hour. An event that waited in a queue gets its row late, so an address can stay for 28 days in all, and a day more for an event that the bus tried to deliver for a day and a person sent again from the queue of the undelivered events.
- A fact whose row is gone sends its mail again if its event still comes. The row outlives the message that brought it. Another message of the same fact outlives the row only if it was sent later, such as one that a person moved back from a dead-letter queue, and then waited until the row was gone. A replay from the archive cannot outlive the row in prd, because the archive keeps an event for 7 days.
- Events can arrive out of order, for example the cancellation of a reservation before its confirmation. Notification sends each mail as it comes and does not compare the events of one reservation, so the organizer can get the mails in the order in which they arrived.

## Known limits of the sample

- A mail shows the room by its id and the period in UTC, because the events carry neither the name of the room nor its time zone. A product would add them to the events, in a new version of each, or ask Facility for each mail.
- The mail of a rescheduling shows the period and the attendees after the change, and not those before, which the event does not carry.
- The adapter `smtp` speaks plain SMTP, without authentication or TLS, which suits Mailpit in the local environment only. In AWS, the mail goes through Amazon SES.
- Notification does not learn which mail bounced, or which mail a recipient marked as spam. It would need a configuration set of SES that publishes these events, and a consumer of them.
- Nobody can look up a mail that was sent more than 14 days ago, because its row is gone.
- A log line about a refused mail can hold the address of the organizer, because the answer of the mail server can. The logs of the worker expire after `log_retention_days` of the module `context-service`, 30 days by default.

## What Notification needs from other contexts

- From Reservation, its events, as their JSON Schemas define them. The handler in `internal/adapter/event/` is the anticorruption layer: it reads the data of each event, checks the properties that the mail needs, and hands the use case a `Confirmation`, a `Rescheduling`, a `Cancellation`, or a `Reminder`, in the words of Notification. It ignores the properties that it does not read, so Reservation can add properties without breaking Notification. The unit tests hand every example in the four JSON Schemas to the handler, so an example that Notification cannot read fails them.
- Nothing from Facility.
- A mail server: an SMTP server in the local environment, and Amazon SES in AWS, as [How the mail goes out](#how-the-mail-goes-out) describes.
