package domain

import "time"

// Event is something that happened to a reservation and that other parts of
// the business may act on, such as sending a notice to the organizer. Only
// this package makes events.
type Event interface {
	event()
}

// ReservationConfirmed says that a room was booked: the new reservation holds
// its room for its period, with its attendees. A reschedule is
// ReservationRescheduled.
type ReservationConfirmed struct {
	Reservation ReservationID
	Room        RoomID
	Period      Period
	Attendees   int32
	// Organizer is the email address of the organizer at the time of the
	// booking, to which a notice goes; the events do not name the id.
	Organizer string
	// OccurredAt is when the reservation was confirmed.
	OccurredAt time.Time
}

// ReservationRescheduled says that a confirmed reservation was rescheduled:
// it holds its room for its new period, with its new attendees. It carries
// the whole reservation after the change, so that who sees this event alone
// knows its terms.
type ReservationRescheduled struct {
	Reservation ReservationID
	Room        RoomID
	Period      Period
	Attendees   int32
	// Organizer is the email address of the organizer at the time of the
	// booking, to which a notice goes; the events do not name the id.
	Organizer string
	// OccurredAt is when the reservation was rescheduled.
	OccurredAt time.Time
}

// ReservationCancelled says that a reservation was cancelled, and that its
// room is free for its period.
type ReservationCancelled struct {
	Reservation ReservationID
	Room        RoomID
	Period      Period
	// Organizer is the email address of the organizer at the time of the
	// booking, to which a notice goes; the events do not name the id.
	Organizer string
	// OccurredAt is when the reservation was cancelled.
	OccurredAt time.Time
}

func (ReservationConfirmed) event() {}

func (ReservationRescheduled) event() {}

func (ReservationCancelled) event() {}
