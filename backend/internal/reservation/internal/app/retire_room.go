package app

import (
	"context"
	"fmt"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// Retirements holds the use case that the retirement of a room in Facility
// starts in Reservation. The consumer of the events of Facility runs it: it
// needs neither the directory of rooms nor new ids, which a booking needs.
type Retirements struct {
	changes

	tx    Transactions
	clock Clock
}

// NewRetirements returns the use case over the given ports.
func NewRetirements(tx Transactions, mapping EventMapping, clock Clock) *Retirements {
	return &Retirements{changes: changes{mapping: mapping}, tx: tx, clock: clock}
}

// RetireRoomInput is what RetireRoom needs.
type RetireRoomInput struct {
	// Actor is who retires the room in Reservation: the process of
	// Reservation, which handles the events of Facility (TPL-0030).
	Actor domain.Actor
	// Fact is the fact of the event that reports the retirement, which the
	// inbox of Reservation handles once (TPL-0031).
	Fact event.Fact
	Room domain.RoomID
	// RetiredAt is when Facility retired the room.
	RetiredAt time.Time
}

// RoomRetirement is what RetireRoom did.
type RoomRetirement struct {
	// Handled is false when the fact was handled before: nothing changed.
	Handled bool
	// Cancelled are the reservations that RetireRoom cancelled, in the order
	// of their start.
	Cancelled []domain.ReservationID
}

// RetireRoom records that Facility retired the room at RetiredAt, and
// cancels every confirmed reservation of the room that ends after that
// instant (Reservation.CancelForRetiredRoom), each with the event
// ReservationCancelled, whatever the clock says now: a delivery of the fact
// that comes later decides the same. A reservation that ended by then, and a
// cancelled one, stay as they are. From then on, the room takes no booking,
// and no reservation of it is rescheduled, also when Facility answered
// before its retirement.
//
// All of it is one transaction, which records the fact in the inbox of
// Reservation first (Transactions.HandleFact), and locks the room before it
// records the retirement and reads the reservations (RoomStore.Retire): a
// booking or a rescheduling of the room that holds it commits first, and the
// reservations that it stored are cancelled with the others; one that comes
// later waits, and finds the room retired. A fact that was handled before
// changes nothing, and stores no event. When one cancellation fails, nothing
// of the transaction is stored, the fact included, and the event comes again.
func (r *Retirements) RetireRoom(ctx context.Context, in RetireRoomInput) (RoomRetirement, error) {
	now := r.clock.Now()
	var done RoomRetirement
	handled, err := r.tx.HandleFact(ctx, in.Fact, func(st Stores) error {
		if err := st.Rooms.Retire(ctx, in.Room, in.RetiredAt, now); err != nil {
			return fmt.Errorf("record the retirement: %w", err)
		}
		holding, err := st.Reservations.Holding(ctx, in.Room, in.RetiredAt)
		if err != nil {
			return fmt.Errorf("the reservations of the room: %w", err)
		}
		var ids []domain.ReservationID
		for _, v := range holding {
			cancelled, events, err := v.Reservation.CancelForRetiredRoom(in.RetiredAt, now)
			if err != nil {
				return fmt.Errorf("cancel %s: %w", v.Reservation.ID(), err)
			}
			if _, err := r.update(ctx, st, cancelled, events, v.Version, now); err != nil {
				return err
			}
			ids = append(ids, cancelled.ID())
		}
		// Each run sets the result anew, so a run that met a conflict and
		// ran again leaves nothing of its own in it.
		done = RoomRetirement{Cancelled: ids}
		return nil
	})
	if err != nil {
		return RoomRetirement{}, fmt.Errorf("retire room %s: %w", in.Room, err)
	}
	if !handled {
		// The fact was there: the runs of fn that set done, if any, rolled
		// back.
		return RoomRetirement{}, nil
	}
	done.Handled = true
	return done, nil
}
