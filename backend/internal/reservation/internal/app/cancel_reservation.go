package app

import (
	"context"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// CancelReservationInput is what CancelReservation needs.
type CancelReservationInput struct {
	// Actor is who cancels the reservation.
	Actor       domain.Actor
	Reservation domain.ReservationID
	// Read is the version of the reservation that the client read.
	Read Version
}

// CancelReservation cancels a confirmed reservation, at the latest
// domain.CancellationNotice before it starts, provided that the actor may
// cancel it (Reservation.MayCancel) and that it did not change since the
// client read it at version Read. The room is free for the period from then
// on. The change is stored with the event ReservationCancelled.
func (s *Reservations) CancelReservation(ctx context.Context, in CancelReservationInput) (Versioned, error) {
	now := s.clock.Now()
	may := func(r domain.Reservation) error { return r.MayCancel(in.Actor) }
	return inTransaction(ctx, s.tx, func(st Stores) (Versioned, error) {
		current, err := load(ctx, st.Reservations, in.Reservation, in.Read, may)
		if err != nil {
			return Versioned{}, err
		}
		cancelled, events, err := current.Reservation.Cancel(now)
		if err != nil {
			return Versioned{}, err
		}
		return s.update(ctx, st, cancelled, events, current.Version, now)
	})
}
