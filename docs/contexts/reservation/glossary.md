# Glossary of Reservation

The words of the business that the domain model of the Reservation context uses.
Each row names an exported type of the package `backend/internal/reservation/internal/domain`, the business term that it stands for, and what the term means.

| Identifier | Term | Meaning |
|---|---|---|
| `Reservation` | reservation | The booking of a room for a period, for a number of attendees, made by an organizer. It is confirmed or cancelled. |
| `ReservationID` | reservation id | What identifies a reservation: a UUID version 7, made when the room is booked. |
| `RoomID` | room id | What identifies a room. The Facility context gives rooms their ids. |
| `Room` | room | A room as far as a reservation needs to know it: its capacity, its opening hours, its time zone, and when it was retired, if it was. A retired room takes no booking, and no reservation of it is rescheduled. |
| `OpeningHours` | opening hours | The times of day between which a room can be used, every day, read in the time zone of the room. |
| `TimeOfDay` | time of day | A time on a 24-hour clock, such as 09:00. |
| `Period` | period | The time during which a reservation holds a room. It includes its start and excludes its end, so one reservation may end when the next starts. |
| `Status` | status | Whether a reservation holds its room: confirmed or cancelled. |
| `Event` | domain event | Something that happened to a reservation, which other parts of the business may act on. |
| `ReservationConfirmed` | reservation confirmed | A room was booked: the new reservation holds its room for its period, with its attendees. |
| `ReservationRescheduled` | reservation rescheduled | A confirmed reservation was rescheduled: it holds its room for its new period, with its new attendees. |
| `ReservationCancelled` | reservation cancelled | A reservation was cancelled, for a reason, and holds its room no more: the room is free for its period, unless it was retired. |
| `ReservationReminderDue` | reminder due | A confirmed reservation starts within 30 minutes, and its organizer was not reminded of that start: the organizer is due a reminder, once for each start. Reservation sends nothing itself. A reservation that was rescheduled after its reminder is due again for its new start. |
| `RoomUsage` | usage of a room | How many confirmed reservations of a room start on a day, and how many minutes they hold the room in all: a reservation counts whole in the day in which it starts, also when it ends on the next day. A day is a day of UTC. Reservation does not keep the time zone of a room, which Facility owns, and the job that keeps the usage runs as a task of its own, which calls no API to ask Facility. So a reservation that starts before 09:00 in Tokyo counts in the day before. |
| `CancellationReason` | reason of a cancellation | Why a reservation was cancelled: a person asked for it, the organizer or staff, or the room was retired, and Reservation cancelled the reservation itself. |
| `Kind` | kind of business error | Which rule of reservations a request breaks. |
| `Error` | business error | A rule of reservations rejects the request. |
| `Actor` | actor | Who runs a use case: a person who signed in, with an id, an email address, and roles, or the process of a context. |
| `Organizer` | organizer | The person who booked a reservation: the id that the provider with which people sign in gives the person, and the email address at the time of the booking, to which the mails about the reservation go. A reservation from before people signed in to book has the address alone. Only the organizer reschedules a reservation; the organizer or staff cancels it. |
| `RoleStaff` | staff | The role of the people who run the rooms. A person of the staff may cancel a reservation that another person booked, but reschedules only the reservations that the person organizes. |
