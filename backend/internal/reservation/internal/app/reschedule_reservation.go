package app

import (
	"context"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// RescheduleReservationInput is what RescheduleReservation needs. A change
// that is nil keeps the value of the reservation.
type RescheduleReservationInput struct {
	// Actor is who reschedules the reservation.
	Actor       domain.Actor
	Reservation domain.ReservationID
	// Read is the version of the reservation that the client read.
	Read      Version
	Start     *time.Time
	End       *time.Time
	Attendees *int32
}

// RescheduleReservation changes the period or the number of attendees of a
// confirmed reservation, under the same rules as a booking, provided that the
// actor may reschedule it (Reservation.MayReschedule) and that the
// reservation did not change since the client read it. No reservation of a
// retired room is rescheduled. The change is stored with the event
// ReservationRescheduled, which carries the new period and attendees.
func (s *Reservations) RescheduleReservation(ctx context.Context, in RescheduleReservationInput) (Versioned, error) {
	// Facility answers before the transaction, so the reservation is read
	// once to learn its room, and once more inside the function, to decide
	// on what it holds then. The room of a reservation never changes, so the
	// room that Facility describes is still the one of the reservation. An
	// actor who may not reschedule the reservation, and a client that read
	// an old version, learn it before Facility is asked.
	may := func(r domain.Reservation) error { return r.MayReschedule(in.Actor) }
	first, err := inTransaction(ctx, s.tx, func(st Stores) (Versioned, error) {
		return load(ctx, st.Reservations, in.Reservation, in.Read, may)
	})
	if err != nil {
		return Versioned{}, err
	}
	room, err := s.room(ctx, first.Reservation.Room())
	if err != nil {
		return Versioned{}, err
	}
	now := s.clock.Now()
	return inTransaction(ctx, s.tx, func(st Stores) (Versioned, error) {
		// The room is held first, as in a booking: a retirement that
		// Reservation recorded since Facility answered refuses the change,
		// and none can be recorded before it commits.
		heldRoom, err := held(ctx, st.Rooms, room)
		if err != nil {
			return Versioned{}, err
		}
		current, err := load(ctx, st.Reservations, in.Reservation, in.Read, may)
		if err != nil {
			return Versioned{}, err
		}
		r := current.Reservation
		period := r.Period()
		if in.Start != nil {
			period.Start = *in.Start
		}
		if in.End != nil {
			period.End = *in.End
		}
		attendees := r.Attendees()
		if in.Attendees != nil {
			attendees = *in.Attendees
		}
		changed, events, err := r.Reschedule(heldRoom, period, attendees, now)
		if err != nil {
			return Versioned{}, err
		}
		if err := checkFree(ctx, st.Reservations, changed); err != nil {
			return Versioned{}, err
		}
		return s.update(ctx, st, changed, events, current.Version, now)
	})
}
