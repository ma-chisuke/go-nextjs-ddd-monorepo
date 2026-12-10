package app

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Booking is what Notification knows of a reservation: what the events of
// Reservation tell about it, in the words of Notification.
type Booking struct {
	// Reservation is the id of the reservation.
	Reservation uuid.UUID
	// Room is the id of the room: all that an event says about the room,
	// which carries no name.
	Room uuid.UUID
	// Start and End bound the period of the reservation.
	Start time.Time
	End   time.Time
	// Organizer is the email address of the person who organizes the
	// meeting, to whom the mail goes.
	Organizer string
}

// Confirmation tells that a room was booked: the new reservation holds its
// room for its period.
type Confirmation struct {
	Booking

	// Attendees is how many people attend, the organizer included.
	Attendees int
}

// Rescheduling tells that a reservation was rescheduled: it holds its room
// for its new period, with its new attendees. Booking holds the reservation
// after the change.
type Rescheduling struct {
	Booking

	// Attendees is how many people attend after the change, the organizer
	// included.
	Attendees int
}

// Cancellation tells that a reservation is cancelled, and that its room is
// free for its period.
type Cancellation struct {
	Booking
}

// The texts of the mails. An event names the room only by its id and carries
// no time zone, so the mail shows the id and the period in UTC.

// instantLayout writes an instant for people, such as
// "Fri, 20 Nov 2026 01:00 UTC".
const instantLayout = "Mon, 2 Jan 2006 15:04 MST"

func instant(t time.Time) string {
	return t.UTC().Format(instantLayout)
}

func confirmedMail(c Confirmation) Message {
	return Message{
		To:      c.Organizer,
		Subject: "Reservation confirmed: " + instant(c.Start),
		Body: "Your reservation of a meeting room is confirmed.\n\n" +
			details(c.Booking) +
			fmt.Sprintf("Attendees:   %d\n", c.Attendees),
	}
}

func rescheduledMail(r Rescheduling) Message {
	return Message{
		To:      r.Organizer,
		Subject: "Reservation rescheduled: " + instant(r.Start),
		Body: "Your reservation of a meeting room is rescheduled.\n" +
			"This period and these attendees replace the ones before.\n\n" +
			details(r.Booking) +
			fmt.Sprintf("Attendees:   %d\n", r.Attendees),
	}
}

func cancelledMail(c Cancellation) Message {
	return Message{
		To:      c.Organizer,
		Subject: "Reservation cancelled: " + instant(c.Start),
		Body: "Your reservation of a meeting room is cancelled.\n" +
			"The room is free again for this period.\n\n" +
			details(c.Booking),
	}
}

func details(b Booking) string {
	return fmt.Sprintf("Reservation: %s\nRoom:        %s\nFrom:        %s\nUntil:       %s\n",
		b.Reservation, b.Room, instant(b.Start), instant(b.End))
}
