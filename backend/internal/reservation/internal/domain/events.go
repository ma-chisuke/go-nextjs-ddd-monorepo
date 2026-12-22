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

// ReservationCancelled says that a reservation was cancelled, and that it
// holds its room no more: the room is free for its period, unless the room
// was retired.
type ReservationCancelled struct {
	Reservation ReservationID
	Room        RoomID
	Period      Period
	// Organizer is the email address of the organizer at the time of the
	// booking, to which a notice goes; the events do not name the id.
	Organizer string
	// Reason says why the reservation was cancelled.
	Reason CancellationReason
	// OccurredAt is when the reservation was cancelled.
	OccurredAt time.Time
}

// ReservationReminderDue says that a confirmed reservation starts within
// ReminderNotice, and that its organizer is to be reminded of its start: the
// reminder of that start fell due. It carries the whole reservation, so that
// whoever reminds the organizer knows when and where it starts. A
// reservation has one for each start of which its organizer was reminded.
type ReservationReminderDue struct {
	Reservation ReservationID
	Room        RoomID
	Period      Period
	Attendees   int32
	// Organizer is the email address of the organizer at the time of the
	// booking, to which a notice goes; the events do not name the id.
	Organizer string
	// OccurredAt is when the reminder fell due: when Reservation found the
	// reservation due.
	OccurredAt time.Time
}

// CancellationReason says why a reservation was cancelled.
type CancellationReason int

// The reasons of a cancellation. The zero value is no reason, which no
// cancellation has.
const (
	_ CancellationReason = iota
	// ReasonRequested: a person asked for the cancellation, the organizer or
	// staff (Reservation.Cancel).
	ReasonRequested
	// ReasonRoomRetired: the room of the reservation was retired, and
	// Reservation cancelled the reservation itself
	// (Reservation.CancelForRetiredRoom).
	ReasonRoomRetired
)

func (ReservationConfirmed) event() {}

func (ReservationRescheduled) event() {}

func (ReservationCancelled) event() {}

func (ReservationReminderDue) event() {}
