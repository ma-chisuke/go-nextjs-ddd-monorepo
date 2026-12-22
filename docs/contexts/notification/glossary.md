# Glossary of Notification

The words of the Notification context, and the identifiers that stand for them in the code.
Notification has no domain layer (TPL-0003), so the identifiers belong to its `app` package, `backend/internal/notification/internal/app`.
`make check` fails when an exported type of that package has no row, or when a row names something that the package does not export (`lint-arch`).

| Identifier | Term | Meaning |
|---|---|---|
| `Notifier` | notifier | The use cases of Notification. They turn each fact about a reservation that Notification learns from Reservation into one mail to the organizer, however often and in whichever version the event of the fact is delivered. |
| `Notifier.NotifyConfirmation` | notify of a confirmation | Send the organizer the mail that the reservation is confirmed, and record it in the inbox, unless the mail of that fact was sent before. |
| `Notifier.NotifyRescheduling` | notify of a rescheduling | Send the organizer the mail that the reservation is rescheduled, with its new period and attendees, and record it in the inbox, unless the mail of that fact was sent before. |
| `Notifier.NotifyCancellation` | notify of a cancellation | Send the organizer the mail that the reservation is cancelled, and record it in the inbox, unless the mail of that fact was sent before. |
| `Notifier.NotifyReminder` | notify of a reminder | Send the organizer the mail that the reservation starts soon, when and in which room, and record it in the inbox, unless the mail of that fact was sent before. |
| `NotifyConfirmationInput` | notice of a confirmation | What notifying of a confirmation needs: the actor who notifies, the fact that the event reports, and the confirmation. |
| `NotifyReschedulingInput` | notice of a rescheduling | What notifying of a rescheduling needs: the actor who notifies, the fact that the event reports, and the rescheduling. |
| `NotifyCancellationInput` | notice of a cancellation | What notifying of a cancellation needs: the actor who notifies, the fact that the event reports, and the cancellation. |
| `NotifyReminderInput` | notice of a reminder | What notifying of a reminder needs: the actor who notifies, the fact that the event reports, and the reminder. |
| `Retention` | retention | The use case that deletes what Notification may no longer keep: the records of the mails that it sent, with the addresses that they went to, 14 days after each mail was sent. |
| `Retention.DeleteMails` | delete old mails | Delete the records of the mails that were sent before an instant. |
| `DeleteMailsInput` | deletion of old mails | What deleting old mails needs: the actor who deletes them, and the instant before which the mails were sent. |
| `Actor` | actor | Who runs a use case: a person, with an id and roles, or the process of a context. Notification has no API, so its own process runs every use case of it. |
| `Booking` | booking | What Notification knows of a reservation: its id, the id of its room, its period, and its organizer, as the events of Reservation tell them. |
| `Booking.Organizer` | organizer | The email address of the person who made the booking, to whom the mail goes. |
| `Confirmation` | confirmation | A room was booked: the new reservation holds it for its period, with this many attendees. |
| `Rescheduling` | rescheduling | A reservation was rescheduled: it holds its room for its new period, with this many attendees, which replace the ones before. |
| `Cancellation` | cancellation | A reservation is cancelled. Its room is free for its period, unless the room was retired, which cancelled the reservation. |
| `Reminder` | reminder | A reservation starts soon: Reservation found its organizer due a reminder of its start, once for each start. It holds the reservation with its attendees. |
| `Message` | mail | A message in plain text to one person. |
| `Message.To` | recipient | The email address that a mail goes to: the organizer of the reservation. |
| `Message.Subject` | subject | The one line that names what a mail is about, such as the confirmation of a reservation and when it starts. |
| `Message.Body` | body | The text of a mail: what happened to the reservation, its id, the id of its room, and its period in UTC. |
| `Mailer` | mailer | What hands mail to a mail server. Locally it speaks SMTP to Mailpit, and in AWS it calls Amazon SES. |
| `Mailer.Send` | send a mail | Hand a mail to the mail server. A mail counts as sent only when the server took it. |
