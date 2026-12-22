package app_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// process is the actor of the consumer of Reservation, which retires rooms.
var process = domain.ProcessActor("reservation")

// retiredAt is when Facility retired room A in these tests: 12:00 in Tokyo
// on 20 November 2026, while now is two days earlier. Facility retires a
// room at its own time, and the event says when.
var retiredAt = at(20, 12, 0)

// retirement returns the input of the retirement of the room, as the event
// of a new fact reports it.
func retirement(room domain.RoomID) app.RetireRoomInput {
	return app.RetireRoomInput{
		Actor: process, Fact: event.Fact{ID: uuid.New(), EventID: uuid.New(), EventType: "facility.RoomRetired.v1"},
		Room: room, RetiredAt: retiredAt,
	}
}

// stored adds the reservations to the store as they are, as if they had
// been stored before.
func stored(t *testing.T, store *apptest.Store, reservations ...domain.Reservation) {
	t.Helper()
	err := store.Run(t.Context(), func(st app.Stores) error {
		for _, r := range reservations {
			if _, err := st.Reservations.Add(t.Context(), r, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// reservationOf returns a reservation of the room by ann for the period, in
// the status.
func reservationOf(n uint64, room domain.RoomID, period domain.Period, status domain.Status) domain.Reservation {
	return domain.Restore(apptest.ID(n), room, period, 4, domain.RestoreOrganizer("ann", "ann@example.com"), status)
}

// retiredEvent returns the event ReservationCancelled of a cancellation of a
// reservation of room A by ann, for the retirement of the room, at now.
func retiredEvent(id domain.ReservationID, period domain.Period) domain.Event {
	return domain.ReservationCancelled{
		Reservation: id, Room: roomA.ID, Period: period,
		Organizer: "ann@example.com", Reason: domain.ReasonRoomRetired, OccurredAt: now,
	}
}

// The reservations of the room that end after its retirement are cancelled,
// each with one event that names the retirement as the reason, and the
// retirement is recorded: one that starts before the retirement and ends
// after it, and one of a later day. A reservation that ended by the
// retirement stays, as do a cancelled one and one of another room. The
// result names the cancelled reservations in the order of their start.
func TestRetireRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	across := domain.Period{Start: at(20, 11, 0), End: at(20, 13, 0)}
	later := domain.Period{Start: at(25, 10, 0), End: at(25, 11, 0)}
	stored(t, f.store,
		reservationOf(1, roomA.ID, later, domain.StatusConfirmed),
		reservationOf(2, roomA.ID, across, domain.StatusConfirmed),
		reservationOf(3, roomA.ID, domain.Period{Start: at(20, 9, 0), End: at(20, 11, 0)}, domain.StatusConfirmed),
		reservationOf(4, roomA.ID, domain.Period{Start: at(20, 13, 0), End: at(20, 14, 0)}, domain.StatusCancelled),
		reservationOf(5, roomB.ID, later, domain.StatusConfirmed),
	)
	retirements := app.NewRetirements(f.store, f.store.Mapping(), f.clock)

	done, err := retirements.RetireRoom(t.Context(), retirement(roomA.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !done.Handled || !slices.Equal(done.Cancelled, []domain.ReservationID{apptest.ID(2), apptest.ID(1)}) {
		t.Errorf("got %+v, want the fact handled, and reservations 2 and 1 cancelled", done)
	}
	wantEvents(t, f.store, retiredEvent(apptest.ID(2), across), retiredEvent(apptest.ID(1), later))
	if got := f.store.Retired(roomA.ID); !got.Equal(retiredAt) {
		t.Errorf("the store holds the retirement of room A at %v, want %v", got, retiredAt)
	}
	if got := f.store.Retired(roomB.ID); !got.IsZero() {
		t.Errorf("the store holds a retirement of room B at %v", got)
	}
	want := map[domain.ReservationID]struct {
		status  domain.Status
		version app.Version
	}{
		apptest.ID(1): {domain.StatusCancelled, 2},
		apptest.ID(2): {domain.StatusCancelled, 2},
		apptest.ID(3): {domain.StatusConfirmed, 1},
		apptest.ID(4): {domain.StatusCancelled, 1},
		apptest.ID(5): {domain.StatusConfirmed, 1},
	}
	for id, w := range want {
		got, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: id})
		if err != nil || got.Reservation.Status() != w.status || got.Version != w.version {
			t.Errorf("reservation %v is %+v (%v), want the status %v at version %d", id, got, err, w.status, w.version)
		}
	}
}

// The selection rests on when the event says that the room was retired, not
// on the clock: a reservation that ended after the retirement, though before
// the consumer learned of it, is cancelled too, and a second retirement of
// the room keeps the first record.
func TestRetireRoomGoesByTheTimeOfTheEvent(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	period := domain.Period{Start: at(20, 11, 0), End: at(20, 13, 0)}
	stored(t, f.store, reservationOf(1, roomA.ID, period, domain.StatusConfirmed))
	f.clock.Set(at(21, 9, 0))
	retirements := app.NewRetirements(f.store, f.store.Mapping(), f.clock)
	done, err := retirements.RetireRoom(t.Context(), retirement(roomA.ID))
	if err != nil || !slices.Equal(done.Cancelled, []domain.ReservationID{apptest.ID(1)}) {
		t.Errorf("got %+v and %v, want reservation 1 cancelled", done, err)
	}
	again := retirement(roomA.ID)
	again.RetiredAt = retiredAt.Add(time.Hour)
	if _, err := retirements.RetireRoom(t.Context(), again); err != nil {
		t.Fatal(err)
	}
	if got := f.store.Retired(roomA.ID); !got.Equal(retiredAt) {
		t.Errorf("the store holds the retirement at %v, want the first one at %v", got, retiredAt)
	}
}

// A second delivery of the fact changes nothing and stores no event, though
// a reservation of the room was stored meanwhile, as no booking does after
// the retirement: the inbox holds the fact.
func TestRetireRoomOnceForEachFact(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	later := domain.Period{Start: at(25, 10, 0), End: at(25, 11, 0)}
	stored(t, f.store, reservationOf(1, roomA.ID, later, domain.StatusConfirmed))
	retirements := app.NewRetirements(f.store, f.store.Mapping(), f.clock)
	in := retirement(roomA.ID)
	if _, err := retirements.RetireRoom(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	stored(t, f.store, reservationOf(2, roomA.ID, domain.Period{Start: at(26, 10, 0), End: at(26, 11, 0)}, domain.StatusConfirmed))
	done, err := retirements.RetireRoom(t.Context(), in)
	if err != nil || done.Handled || done.Cancelled != nil {
		t.Errorf("got %+v and %v, want the fact handled before, and nothing cancelled", done, err)
	}
	wantEvents(t, f.store, retiredEvent(apptest.ID(1), later))
	if f.store.Facts() != 1 {
		t.Errorf("the inbox holds %d facts, want 1", f.store.Facts())
	}
	got, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: apptest.ID(2)})
	if err != nil || got.Reservation.Status() != domain.StatusConfirmed {
		t.Errorf("reservation 2 is %+v (%v), want it confirmed", got, err)
	}
}

// failingAt is a mapping that fails at its nth call, as a mapping of a
// domain event without a case does.
type failingAt struct {
	app.EventMapping
	n   int
	err error
}

func (m *failingAt) Envelopes(events []domain.Event, version app.Version) ([]event.Envelope, error) {
	m.n--
	if m.n == 0 {
		return nil, m.err
	}
	return m.EventMapping.Envelopes(events, version)
}

// When the second cancellation fails, the transaction stores nothing: no
// record of the retirement, no cancellation, no event, and no fact, so that
// the event comes again. The failure is no business error.
func TestARetirementThatFailsStoresNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store,
		reservationOf(1, roomA.ID, domain.Period{Start: at(25, 10, 0), End: at(25, 11, 0)}, domain.StatusConfirmed),
		reservationOf(2, roomA.ID, domain.Period{Start: at(26, 10, 0), End: at(26, 11, 0)}, domain.StatusConfirmed),
	)
	noCase := errors.New("the domain event has no case")
	retirements := app.NewRetirements(f.store, &failingAt{EventMapping: f.store.Mapping(), n: 2, err: noCase}, f.clock)
	done, err := retirements.RetireRoom(t.Context(), retirement(roomA.ID))
	var business *app.Error
	if !errors.Is(err, noCase) || errors.As(err, &business) || done.Handled || done.Cancelled != nil {
		t.Errorf("got %+v and %v, want the failure of the mapping alone", done, err)
	}
	wantEvents(t, f.store)
	if f.store.Facts() != 0 || !f.store.Retired(roomA.ID).IsZero() {
		t.Errorf("the store holds %d facts and the retirement %v, want neither", f.store.Facts(), f.store.Retired(roomA.ID))
	}
	for _, id := range []domain.ReservationID{apptest.ID(1), apptest.ID(2)} {
		got, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: id})
		if err != nil || got.Reservation.Status() != domain.StatusConfirmed || got.Version != 1 {
			t.Errorf("reservation %v is %+v (%v), want it confirmed at version 1", id, got, err)
		}
	}
}

// An organizer cancels a reservation of the room while the retirement runs:
// its first write meets a conflict, and the next run finds the reservation
// cancelled, and cancels the others alone. The result is that of the run
// that committed.
func TestARetirementRunsAgainAfterAConflict(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := domain.Period{Start: at(25, 10, 0), End: at(25, 11, 0)}
	second := domain.Period{Start: at(26, 10, 0), End: at(26, 11, 0)}
	stored(t, f.store,
		reservationOf(1, roomA.ID, first, domain.StatusConfirmed),
		reservationOf(2, roomA.ID, second, domain.StatusConfirmed),
	)
	f.store.Meanwhile(func(st app.Stores) error {
		_, err := st.Reservations.Update(t.Context(), reservationOf(1, roomA.ID, first, domain.StatusCancelled), 1, now)
		return err
	})
	retirements := app.NewRetirements(f.store, f.store.Mapping(), f.clock)
	var done app.RoomRetirement
	var err error
	if n := runs(f.store, func() { done, err = retirements.RetireRoom(t.Context(), retirement(roomA.ID)) }); n != 2 {
		t.Errorf("the retirement ran %d functions, want 2", n)
	}
	if err != nil || !done.Handled || !slices.Equal(done.Cancelled, []domain.ReservationID{apptest.ID(2)}) {
		t.Errorf("got %+v and %v, want reservation 2 alone cancelled", done, err)
	}
	wantEvents(t, f.store, retiredEvent(apptest.ID(2), second))
	if f.store.Facts() != 1 {
		t.Errorf("the inbox holds %d facts, want 1", f.store.Facts())
	}
}

// Conflicts on every run fail the retirement with app.ErrTooManyConflicts,
// and nothing is stored: the event comes again.
func TestARetirementWithTooManyConflicts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.store.Meanwhile(nothing, nothing, nothing)
	retirements := app.NewRetirements(f.store, f.store.Mapping(), f.clock)
	_, err := retirements.RetireRoom(t.Context(), retirement(roomA.ID))
	if !errors.Is(err, app.ErrTooManyConflicts) {
		t.Errorf("got %v, want app.ErrTooManyConflicts", err)
	}
	if f.store.Facts() != 0 || !f.store.Retired(roomA.ID).IsZero() {
		t.Errorf("the store holds %d facts and the retirement %v, want neither", f.store.Facts(), f.store.Retired(roomA.ID))
	}
}

// Reservation records the retirement of the room while a booking of it
// runs, though Facility answered as for a room in use, as before its
// retirement: the booking runs again, and is refused, and so is a
// rescheduling, and nothing is stored. Another room takes a booking still.
func TestARoomThatReservationRecordedAsRetired(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	f.store.Meanwhile(func(st app.Stores) error {
		return st.Rooms.Retire(t.Context(), roomA.ID, retiredAt, now)
	})
	in := booking("k2", on(12, 13))
	var err error
	if n := runs(f.store, func() { _, err = f.uc.BookRoom(t.Context(), in) }); n != 3 {
		t.Errorf("the booking ran %d functions, want 3: the look for the key, a run that met the record, and one that read it", n)
	}
	wantDomainKind(t, err, domain.KindRoomRetired)
	var business *domain.Error
	if errors.As(err, &business) && business.Detail != "The room was retired at 2026-11-20T03:00:00Z, so it can no longer be booked." {
		t.Errorf("got the detail %q, want the time of the record", business.Detail)
	}
	attendees := int32(2)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{
		Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees,
	})
	wantDomainKind(t, err, domain.KindRoomRetired)
	other := booking("k3", on(12, 13))
	other.Room = roomB.ID
	if _, err := f.uc.BookRoom(t.Context(), other); err != nil {
		t.Errorf("got %v for a booking of another room, want it booked", err)
	}
	if len(f.store.Events()) != 2 {
		t.Errorf("the store holds the events %+v, want the two bookings alone", f.store.Events())
	}
}
