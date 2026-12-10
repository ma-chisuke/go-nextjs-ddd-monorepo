package app

import (
	"context"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// CancelReservation cancels a confirmed reservation, at the latest
// domain.CancellationNotice before it starts, provided that it did not change
// since the client read it at version read. The room is free for the period
// from then on. The change is stored with the event ReservationCancelled.
func (s *Reservations) CancelReservation(ctx context.Context, id domain.ReservationID, read Version) (Versioned, error) {
	now := s.clock.Now()
	return inTransaction(ctx, s.tx, func(st Stores) (Versioned, error) {
		current, err := load(ctx, st.Reservations, id, read)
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
