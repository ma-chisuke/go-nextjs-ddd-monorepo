package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// errBroken is the failure of a store, as when the database goes away.
var errBroken = errors.New("the database went away")

// roomsThatFail is a store of rooms that cannot hold a room.
type roomsThatFail struct {
	app.RoomStore
}

func (roomsThatFail) Hold(context.Context, domain.RoomID) (time.Time, error) {
	return time.Time{}, errBroken
}

// holdingFails is a store of reservations that cannot find the
// reservations that hold a room.
type holdingFails struct {
	app.ReservationStore
}

func (holdingFails) Holding(context.Context, domain.RoomID, time.Time) ([]app.Versioned, error) {
	return nil, errBroken
}

// dueFails is a store of reservations that cannot find the reservations
// that are due for a reminder.
type dueFails struct {
	app.ReservationStore
}

func (dueFails) DueForReminder(context.Context, time.Time, time.Time, int) ([]app.Versioned, error) {
	return nil, errBroken
}

// dueAsked is a store of reservations that records how many reservations
// each call of DueForReminder asks for.
type dueAsked struct {
	app.ReservationStore
	limits *[]int
}

func (s dueAsked) DueForReminder(ctx context.Context, now, until time.Time, limit int) ([]app.Versioned, error) {
	*s.limits = append(*s.limits, limit)
	return s.ReservationStore.DueForReminder(ctx, now, until, limit)
}

// dueAlso is a store of reservations whose DueForReminder returns one
// reservation more, whatever its state, as a query that selects wrongly
// would.
type dueAlso struct {
	app.ReservationStore
	also domain.ReservationID
}

func (s dueAlso) DueForReminder(ctx context.Context, now, until time.Time, limit int) ([]app.Versioned, error) {
	due, err := s.ReservationStore.DueForReminder(ctx, now, until, limit)
	if err != nil {
		return nil, err
	}
	also, err := s.Get(ctx, s.also)
	if err != nil {
		return nil, err
	}
	return append(due, also), nil
}

// errNotKept rolls back the try of handledAfterATry.
var errNotKept = errors.New("the try was not kept")

// handledAfterATry is a port of transactions in which a try of a job runs
// the function to its end and is not kept, and the try that is kept finds
// the invocation handled by another delivery.
type handledAfterATry struct {
	*apptest.Store
}

func (h handledAfterATry) RunJob(ctx context.Context, _ job.Invocation, fn func(app.Stores) error) (job.Outcome, error) {
	err := h.Run(ctx, func(st app.Stores) error {
		if err := fn(st); err != nil {
			return err
		}
		return errNotKept
	})
	if !errors.Is(err, errNotKept) {
		return 0, err
	}
	return job.HandledBefore, nil
}

// holdingAlso is a store of reservations whose Holding returns one
// reservation more, whatever its state, as a query that selects wrongly
// would.
type holdingAlso struct {
	app.ReservationStore
	also domain.ReservationID
}

func (s holdingAlso) Holding(ctx context.Context, room domain.RoomID, after time.Time) ([]app.Versioned, error) {
	holding, err := s.ReservationStore.Holding(ctx, room, after)
	if err != nil {
		return nil, err
	}
	v, err := s.Get(ctx, s.also)
	if err != nil {
		return nil, err
	}
	return append(holding, v), nil
}

// A booking and a rescheduling fail when the room cannot be held, and
// store nothing: the use case decides on the room only once it holds it.
func TestARoomThatCannotBeHeld(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	broken := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
		st.Rooms = roomsThatFail{RoomStore: st.Rooms}
		return st
	}}
	uc := app.New(broken, f.store.Mapping(), f.rooms, f.clock, &apptest.IDs{})

	if _, err := uc.BookRoom(t.Context(), booking("k2", on(12, 13))); !errors.Is(err, errBroken) {
		t.Errorf("the booking: got %v, want the failure of the store", err)
	}
	start := at(20, 14, 0)
	_, err := uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{
		Actor: ann, Reservation: booked.Reservation.ID(), Read: booked.Version, Start: &start,
	})
	if !errors.Is(err, errBroken) {
		t.Errorf("the rescheduling: got %v, want the failure of the store", err)
	}
	wantEvents(t, f.store, confirmedEvent(booked.Reservation.ID(), on(10, 11)))
}

// A retirement fails when the reservations of the room cannot be read,
// and stores nothing, its fact included: the event comes again.
func TestARetirementWithoutTheReservationsOfTheRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	period := domain.Period{Start: at(25, 10, 0), End: at(25, 11, 0)}
	stored(t, f.store, reservationOf(1, roomA.ID, period, domain.StatusConfirmed))
	broken := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
		st.Reservations = holdingFails{ReservationStore: st.Reservations}
		return st
	}}
	retirements := app.NewRetirements(broken, f.store.Mapping(), f.clock)
	if _, err := retirements.RetireRoom(t.Context(), retirement(roomA.ID)); !errors.Is(err, errBroken) {
		t.Errorf("got %v, want the failure of the store", err)
	}
	wantNothingStored(t, f.store)
}

// A retirement that meets a reservation that the domain does not cancel
// fails with the refusal of the domain, and stores nothing: neither the
// cancellations before it, nor the retirement, nor its fact.
func TestARetirementThatTheDomainRefuses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := domain.Period{Start: at(25, 10, 0), End: at(25, 11, 0)}
	second := domain.Period{Start: at(26, 10, 0), End: at(26, 11, 0)}
	stored(t, f.store,
		reservationOf(1, roomA.ID, first, domain.StatusConfirmed),
		reservationOf(2, roomA.ID, second, domain.StatusCancelled),
	)
	broken := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
		st.Reservations = holdingAlso{ReservationStore: st.Reservations, also: apptest.ID(2)}
		return st
	}}
	retirements := app.NewRetirements(broken, f.store.Mapping(), f.clock)
	_, err := retirements.RetireRoom(t.Context(), retirement(roomA.ID))
	wantDomainKind(t, err, domain.KindReservationCancelled)
	wantNothingStored(t, f.store)
	if v := get(t, f.store, apptest.ID(1)); v.Reservation.Status() != domain.StatusConfirmed {
		t.Errorf("reservation 1 is %v, want it confirmed still", v.Reservation.Status())
	}
}

// wantNothingStored fails the test when the store holds a fact, a
// retirement of room A, or an event.
func wantNothingStored(t *testing.T, store *apptest.Store) {
	t.Helper()
	if store.Facts() != 0 || !store.Retired(roomA.ID).IsZero() {
		t.Errorf("the store holds %d facts and the retirement %v, want neither", store.Facts(), store.Retired(roomA.ID))
	}
	wantEvents(t, store)
}

// get returns the reservation with the id as the store holds it.
func get(t *testing.T, store *apptest.Store, id domain.ReservationID) app.Versioned {
	t.Helper()
	var v app.Versioned
	err := store.ReadStale(t.Context(), func(st app.ReadStores) error {
		var err error
		v, err = st.Reservations.Get(t.Context(), id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}
