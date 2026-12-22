package domain

import (
	"errors"
	"fmt"
	"time"
)

// Status says whether a reservation holds its room.
type Status int

// The statuses of a reservation.
const (
	// StatusConfirmed: the reservation holds its room for its period.
	StatusConfirmed Status = iota + 1
	// StatusCancelled: the reservation was cancelled, and holds nothing.
	StatusCancelled
)

// String writes the status in one lowercase word.
func (s Status) String() string {
	switch s {
	case StatusConfirmed:
		return "confirmed"
	case StatusCancelled:
		return "cancelled"
	}
	return fmt.Sprintf("Status(%d)", int(s))
}

// Reservation is the booking of a room for a period, for a number of
// attendees, made by an organizer. It is the aggregate of this context: every
// change goes through its methods, which apply the rules and return the
// changed reservation, without changing the one they are called on.
//
// The store adds one rule that a single reservation cannot check: two
// confirmed reservations of one room never overlap.
type Reservation struct {
	id        ReservationID
	room      RoomID
	period    Period
	attendees int32
	organizer Organizer
	status    Status
	// remindedFor is the start of which the organizer was last reminded
	// (Remind), or the zero time.
	remindedFor time.Time
}

// ID returns the id of the reservation.
func (r Reservation) ID() ReservationID { return r.id }

// Room returns the id of the reserved room.
func (r Reservation) Room() RoomID { return r.room }

// Period returns when the reservation holds the room.
func (r Reservation) Period() Period { return r.period }

// Attendees returns how many people attend, the organizer included.
func (r Reservation) Attendees() int32 { return r.attendees }

// Organizer returns the person who booked the room.
func (r Reservation) Organizer() Organizer { return r.organizer }

// Status returns whether the reservation holds its room.
func (r Reservation) Status() Status { return r.status }

// RemindedFor returns the start of which the organizer was last reminded, or
// the zero time when the organizer was never reminded. A reservation that
// was rescheduled since has another start, and is due again.
func (r Reservation) RemindedFor() time.Time { return r.remindedFor }

// Book books room for period, for attendees people, on behalf of organizer,
// the person who books. id is the id of the new reservation, and now is the
// current time.
//
// A retired room takes no booking, whatever the terms. Otherwise the period
// starts and ends on a quarter hour, lasts at most LongestPeriod, and does
// not start before now; the attendees fit the capacity of the room, and the
// room is open for the whole period. Book does not know the other
// reservations of the room; the use case checks that none overlaps.
func Book(id ReservationID, room Room, period Period, attendees int32, organizer Organizer, now time.Time) (Reservation, []Event, error) {
	if room.Retired() {
		return Reservation{}, nil, newError(KindRoomRetired, fmt.Sprintf(
			"The room was retired at %s, so it can no longer be booked.", room.RetiredAt.UTC().Format(time.RFC3339)))
	}
	if err := checkTerms(room, period, attendees, now); err != nil {
		return Reservation{}, nil, err
	}
	r := Reservation{
		id:        id,
		room:      room.ID,
		period:    period,
		attendees: attendees,
		organizer: organizer,
		status:    StatusConfirmed,
	}
	return r, []Event{ReservationConfirmed{
		Reservation: r.id,
		Room:        r.room,
		Period:      r.period,
		Attendees:   r.attendees,
		Organizer:   r.organizer.email,
		OccurredAt:  now,
	}}, nil
}

// Reschedule moves the reservation to period and changes the number of its
// attendees, under the same rules as Book. room is the room of the
// reservation. A cancelled reservation cannot be rescheduled, and neither
// can a reservation of a retired room.
func (r Reservation) Reschedule(room Room, period Period, attendees int32, now time.Time) (Reservation, []Event, error) {
	if r.status == StatusCancelled {
		return Reservation{}, nil, newError(KindReservationCancelled, "The reservation is cancelled, so it cannot be rescheduled.")
	}
	if room.ID != r.room {
		return Reservation{}, nil, errors.New("domain: reschedule: the room is not the room of the reservation")
	}
	if room.Retired() {
		return Reservation{}, nil, newError(KindRoomRetired, fmt.Sprintf(
			"The room was retired at %s, so its reservations can no longer be rescheduled.", room.RetiredAt.UTC().Format(time.RFC3339)))
	}
	if err := checkTerms(room, period, attendees, now); err != nil {
		return Reservation{}, nil, err
	}
	changed := r
	changed.period = period
	changed.attendees = attendees
	return changed, []Event{ReservationRescheduled{
		Reservation: changed.id,
		Room:        changed.room,
		Period:      changed.period,
		Attendees:   changed.attendees,
		Organizer:   changed.organizer.email,
		OccurredAt:  now,
	}}, nil
}

// Cancel cancels the reservation at now, which is at the latest
// CancellationNotice before the reservation starts. The room is free for the
// period from then on. A cancelled reservation cannot be cancelled again.
func (r Reservation) Cancel(now time.Time) (Reservation, []Event, error) {
	if r.status == StatusCancelled {
		return Reservation{}, nil, newError(KindReservationCancelled, "The reservation is cancelled already.")
	}
	if deadline := r.period.Start.Add(-CancellationNotice); now.After(deadline) {
		return Reservation{}, nil, newError(KindCancellationTooLate, fmt.Sprintf(
			"A reservation can be cancelled until %s before it starts, and that was at %s.",
			describe(CancellationNotice), deadline.UTC().Format(time.RFC3339)))
	}
	return r.cancel(ReasonRequested, now)
}

// CancelForRetiredRoom cancels the reservation at now, because its room was
// retired at retiredAt: the room is gone, so the reservation cannot hold it.
// Unlike Cancel, it applies no CancellationNotice, also to a reservation
// that starts soon or has started, and it asks no actor: nobody asked for
// the cancellation, and the process of Reservation makes it. Its event says
// so, with ReasonRoomRetired, and its room is not free afterwards.
//
// A cancelled reservation cannot be cancelled again. A reservation that ended
// by retiredAt stays as it is: it held the room while the room was in use,
// and the caller that hands it over has the wrong reservation.
func (r Reservation) CancelForRetiredRoom(retiredAt, now time.Time) (Reservation, []Event, error) {
	if r.status == StatusCancelled {
		return Reservation{}, nil, newError(KindReservationCancelled, "The reservation is cancelled already.")
	}
	if !r.period.End.After(retiredAt) {
		return Reservation{}, nil, errors.New("domain: cancel for a retired room: the reservation ended before the room was retired")
	}
	return r.cancel(ReasonRoomRetired, now)
}

// ReminderNotice is how long before its start the organizer of a reservation
// is reminded of it.
const ReminderNotice = 30 * time.Minute

// Remind reminds the organizer, at now, that the confirmed reservation starts
// within ReminderNotice: the reservation records the start of which its
// organizer was reminded, with the event ReservationReminderDue. The
// organizer is reminded once for a start: a reservation that was rescheduled
// since its reminder has a start of which nobody reminded the organizer, and
// is due again.
//
// The process of Reservation reminds, and the store hands it only the
// reservations that are due. So Remind refuses, as a mistake of its caller,
// a cancelled reservation, one that has started, one that starts later than
// ReminderNotice after now, and one whose organizer was reminded of this
// start.
func (r Reservation) Remind(now time.Time) (Reservation, []Event, error) {
	switch {
	case r.status == StatusCancelled:
		return Reservation{}, nil, fmt.Errorf("domain: remind %s: the reservation is cancelled", r.id)
	case !now.Before(r.period.Start):
		return Reservation{}, nil, fmt.Errorf("domain: remind %s: the reservation has started", r.id)
	case now.Before(r.period.Start.Add(-ReminderNotice)):
		return Reservation{}, nil, fmt.Errorf("domain: remind %s: the reservation starts later than the notice of a reminder", r.id)
	case r.remindedFor.Equal(r.period.Start):
		return Reservation{}, nil, fmt.Errorf("domain: remind %s: the organizer was reminded of this start", r.id)
	}
	reminded := r
	reminded.remindedFor = r.period.Start
	return reminded, []Event{ReservationReminderDue{
		Reservation: r.id,
		Room:        r.room,
		Period:      r.period,
		Attendees:   r.attendees,
		Organizer:   r.organizer.email,
		OccurredAt:  now,
	}}, nil
}

// cancel returns the reservation cancelled at now, for the reason, with its
// event.
func (r Reservation) cancel(reason CancellationReason, now time.Time) (Reservation, []Event, error) {
	cancelled := r
	cancelled.status = StatusCancelled
	return cancelled, []Event{ReservationCancelled{
		Reservation: r.id,
		Room:        r.room,
		Period:      r.period,
		Organizer:   r.organizer.email,
		Reason:      reason,
		OccurredAt:  now,
	}}, nil
}

// Restore rebuilds a reservation that was booked before, from what the store
// holds. It checks no rule: the rules held when the reservation was booked or
// last changed, and a rule that changed since does not undo a booking.
func Restore(id ReservationID, room RoomID, period Period, attendees int32, organizer Organizer, status Status) Reservation {
	return Reservation{
		id:        id,
		room:      room,
		period:    period,
		attendees: attendees,
		organizer: organizer,
		status:    status,
	}
}

// RestoreReminder returns the reservation, which Restore rebuilt, with the
// start of which its organizer was last reminded, as the store holds it: the
// zero time when the organizer was never reminded. Like Restore, it checks no
// rule.
func (r Reservation) RestoreReminder(remindedFor time.Time) Reservation {
	r.remindedFor = remindedFor
	return r
}

// checkTerms applies the rules that a booking and a rescheduling share, and
// returns the first rule that the terms break.
func checkTerms(room Room, period Period, attendees int32, now time.Time) error {
	switch {
	case !period.Start.Before(period.End):
		return newError(KindPeriodOutOfOrder, "The period must end after it starts.")
	case !onStep(period.Start) || !onStep(period.End):
		return newError(KindPeriodMisaligned, fmt.Sprintf(
			"The period must start and end on a multiple of %s, such as 10:00, 10:15, or 10:30.", describe(PeriodStep)))
	case period.Length() > LongestPeriod:
		return newError(KindPeriodTooLong, fmt.Sprintf(
			"The period lasts %s, and a reservation lasts at most %s.", describe(period.Length()), describe(LongestPeriod)))
	case period.Start.Before(now):
		return newError(KindPeriodInPast, "The period starts in the past.")
	case attendees < 1:
		return newError(KindNoAttendees, "A reservation has at least 1 attendee.")
	case attendees > room.Capacity:
		return newError(KindOverCapacity, fmt.Sprintf(
			"The room holds %d people, and %d attend.", room.Capacity, attendees))
	case !room.isOpenDuring(period):
		return newError(KindOutsideOpeningHours, fmt.Sprintf(
			"The room is open from %s, and the period must lie inside these hours on one day.", room.describeHours()))
	}
	return nil
}
