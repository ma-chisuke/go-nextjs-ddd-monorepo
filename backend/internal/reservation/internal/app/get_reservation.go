package app

import (
	"context"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// GetReservation returns the reservation with the id, with its version. It
// reads on the writer: a client reads a reservation to change it, or to see
// a change that it has just made.
func (s *Reservations) GetReservation(ctx context.Context, id domain.ReservationID) (Versioned, error) {
	return inTransaction(ctx, s.tx, func(st Stores) (Versioned, error) {
		return get(ctx, st.Reservations, id)
	})
}
