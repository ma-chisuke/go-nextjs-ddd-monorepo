package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

var (
	tokyo  = time.FixedZone("Asia/Tokyo", 9*60*60)
	roomA  = domain.Room{ID: domain.RoomID{0xa}, Capacity: 8, Hours: hours(9, 18), TimeZone: tokyo}
	roomB  = domain.Room{ID: domain.RoomID{0xb}, Capacity: 4, Hours: hours(9, 18), TimeZone: tokyo}
	nobody = domain.RoomID{0xff}
	// ann is the person who calls the use cases, and organizes the
	// reservations that they book.
	ann = domain.PersonActor("ann", "ann@example.com", nil)
	// now is 10:00 in Tokyo on 18 November 2026.
	now = at(18, 10, 0)
)

func hours(opens, closes int) domain.OpeningHours {
	return domain.OpeningHours{Opens: domain.NewTimeOfDay(opens, 0), Closes: domain.NewTimeOfDay(closes, 0)}
}

// at returns hour:minute in Tokyo on the given day of November 2026.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, tokyo)
}

// on returns the period from h1:00 to h2:00 in Tokyo on 20 November 2026.
func on(h1, h2 int) domain.Period {
	return domain.Period{Start: at(20, h1, 0), End: at(20, h2, 0)}
}

type fixture struct {
	store *apptest.Store
	rooms *apptest.Rooms
	clock *apptest.Clock
	uc    *app.Reservations
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{store: &apptest.Store{}, rooms: apptest.NewRooms(roomA, roomB), clock: apptest.NewClock(now)}
	f.uc = app.New(f.store, f.store.Mapping(), f.rooms, f.clock, &apptest.IDs{})
	return f
}

// booking returns the input of a booking of room A for the period by ann,
// under a key of its own.
func booking(key string, period domain.Period) app.BookRoomInput {
	return app.BookRoomInput{Actor: ann, IdempotencyKey: key, Room: roomA.ID, Period: period, Attendees: 4}
}

func (f fixture) book(t *testing.T, key string, period domain.Period) app.Versioned {
	t.Helper()
	v, err := f.uc.BookRoom(t.Context(), booking(key, period))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// confirmedEvent returns the event ReservationConfirmed of a booking of room A
// for 4 attendees by ann, the organizer of booking, at now.
func confirmedEvent(id domain.ReservationID, period domain.Period) domain.Event {
	return domain.ReservationConfirmed{
		Reservation: id, Room: roomA.ID, Period: period, Attendees: 4,
		Organizer: "ann@example.com", OccurredAt: now,
	}
}

// rescheduledEvent returns the event ReservationRescheduled of a reservation
// of room A by ann, the organizer of booking, at now.
func rescheduledEvent(id domain.ReservationID, period domain.Period, attendees int32) domain.Event {
	return domain.ReservationRescheduled{
		Reservation: id, Room: roomA.ID, Period: period, Attendees: attendees,
		Organizer: "ann@example.com", OccurredAt: now,
	}
}

// wantEvents fails the test unless the store keeps exactly the events, in
// the order of their changes: those of the changes that it accepted, and none
// of those that it refused or that a use case never tried.
func wantEvents(t *testing.T, store *apptest.Store, want ...domain.Event) {
	t.Helper()
	if got := store.Events(); !slices.Equal(got, want) {
		t.Errorf("the store keeps the events\n%+v\nwant\n%+v", got, want)
	}
}

func wantAppKind(t *testing.T, err error, kind app.Kind) {
	t.Helper()
	var business *app.Error
	if !errors.As(err, &business) || business.Kind != kind {
		t.Errorf("got the error %v, want a business error of the use case of kind %d", err, kind)
	}
}

func wantDomainKind(t *testing.T, err error, kind domain.Kind) {
	t.Helper()
	var business *domain.Error
	if !errors.As(err, &business) || business.Kind != kind {
		t.Errorf("got the error %v, want a business error of the domain of kind %d", err, kind)
	}
}

func TestBookRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	if booked.Version != 1 || booked.Reservation.ID() != apptest.ID(1) || booked.Reservation.Room() != roomA.ID ||
		booked.Reservation.Period() != on(10, 11) || booked.Reservation.Status() != domain.StatusConfirmed ||
		booked.Reservation.Organizer() != domain.RestoreOrganizer("ann", "ann@example.com") {
		t.Errorf("the booking is not the requested one: %+v", booked)
	}
	got, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: booked.Reservation.ID()})
	if err != nil {
		t.Fatal(err)
	}
	if got != booked {
		t.Errorf("got %+v, want the booked reservation %+v", got, booked)
	}
	wantEvents(t, f.store, confirmedEvent(apptest.ID(1), on(10, 11)))
}

func TestBookRoomAppliesTheRulesOfTheDomain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := booking("k1", on(10, 11))
	in.Attendees = 9
	_, err := f.uc.BookRoom(t.Context(), in)
	wantDomainKind(t, err, domain.KindOverCapacity)
	wantEvents(t, f.store)
}

func TestBookRoomIdempotently(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.book(t, "k1", on(10, 11))

	// The same request with the same key gets the same reservation, and
	// books nothing new: the reservation does not stand in its own way.
	if again := f.book(t, "k1", on(10, 11)); again != first {
		t.Errorf("got %+v, want the reservation of the first request, %+v", again, first)
	}

	// The same holds after the reservation changed.
	cancelled, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: first.Reservation.ID(), Read: first.Version})
	if err != nil {
		t.Fatal(err)
	}
	again := f.book(t, "k1", on(10, 11))
	if again != cancelled {
		t.Errorf("got %+v, want the reservation of the first request as it is now, %+v", again, cancelled)
	}
	page, _, err := f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 {
		t.Errorf("the store holds %d reservations, want 1", len(page))
	}

	// The same instants written in another time zone are the same request.
	utc := on(10, 11)
	utc.Start, utc.End = utc.Start.UTC(), utc.End.UTC()
	if v := f.book(t, "k1", utc); v.Reservation.ID() != first.Reservation.ID() {
		t.Errorf("got the reservation %s, want %s", v.Reservation.ID(), first.Reservation.ID())
	}

	// Another request with the same key is refused.
	_, err = f.uc.BookRoom(t.Context(), booking("k1", on(12, 13)))
	wantAppKind(t, err, app.KindIdempotencyKeyReused)

	// So is the same request of another person: it would book in the name
	// of another organizer.
	of := booking("k1", on(10, 11))
	of.Actor = domain.PersonActor("bob", "ann@example.com", nil)
	_, err = f.uc.BookRoom(t.Context(), of)
	wantAppKind(t, err, app.KindIdempotencyKeyReused)

	// Only the booking and the cancellation are events: a repeat changes
	// nothing.
	wantEvents(t, f.store,
		confirmedEvent(first.Reservation.ID(), on(10, 11)),
		domain.ReservationCancelled{
			Reservation: first.Reservation.ID(), Room: roomA.ID, Period: on(10, 11),
			Organizer: "ann@example.com", Reason: domain.ReasonRequested, OccurredAt: now,
		})
}

// The person who books is the organizer: a process books nothing, and a
// person whose token names no id or address that a reservation can keep may
// not book either. Both are refused before anything else: no transaction
// runs, and Facility, which does not answer here, is not asked.
func TestOnlyAPersonWhoCanOrganizeBooks(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		actor  domain.Actor
		refuse func(*testing.T, error)
	}{
		{"a process", domain.ProcessActor("notification"), func(t *testing.T, err error) {
			t.Helper()
			wantAppKind(t, err, app.KindForbidden)
			if want := "Booking a room needs a person, who organizes the reservation; a process books nothing."; err == nil || err.Error() != want {
				t.Errorf("got the error %v, want %q", err, want)
			}
		}},
		{"a person without an id", domain.PersonActor("", "ann@example.com", nil), func(t *testing.T, err error) {
			t.Helper()
			wantAppKind(t, err, app.KindForbidden)
			want := "The person who books organizes the reservation, and the token names no id or email address that a reservation can keep: " +
				"the id of a person has 1 to 255 characters and no U+0000."
			if err == nil || err.Error() != want {
				t.Errorf("got the error %v, want %q", err, want)
			}
		}},
		{"a person whose address is none", domain.PersonActor("ann", "ann", nil), func(t *testing.T, err error) {
			t.Helper()
			wantAppKind(t, err, app.KindForbidden)
			if err == nil || !strings.HasSuffix(err.Error(), "can keep: an email address has at most 254 characters, "+
				"and one @ between characters that are neither @, nor white space, nor U+0000.") {
				t.Errorf("got the error %v, want the rule of an address", err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.rooms.Fail(errors.New("Facility is not asked"))
			in := booking("k1", on(10, 11))
			in.Actor = tt.actor
			_, err := f.uc.BookRoom(t.Context(), in)
			tt.refuse(t, err)
			if runs := f.store.Runs(); runs != 0 {
				t.Errorf("the store ran %d functions, want none", runs)
			}
		})
	}
}

func TestBookRoomThatIsBooked(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.book(t, "k1", on(10, 12))

	_, err := f.uc.BookRoom(t.Context(), booking("k2", on(11, 13)))
	wantAppKind(t, err, app.KindRoomAlreadyBooked)
	wantEvents(t, f.store, confirmedEvent(first.Reservation.ID(), on(10, 12)))
	// One may end when the next starts.
	f.book(t, "k3", on(12, 13))
	f.book(t, "k4", on(9, 10))
	// Another room is free.
	other := booking("k5", on(10, 12))
	other.Room = roomB.ID
	if _, err := f.uc.BookRoom(t.Context(), other); err != nil {
		t.Errorf("got %v, want a booking of another room for the same period", err)
	}
}

// withStores runs the functions of the use cases on the fake, with the
// stores that wrap makes of the stores of each transaction.
type withStores struct {
	*apptest.Store
	wrap func(app.Stores) app.Stores
}

func (w withStores) Run(ctx context.Context, fn func(app.Stores) error) error {
	return w.Store.Run(ctx, func(st app.Stores) error { return fn(w.wrap(st)) })
}

func (w withStores) HandleFact(ctx context.Context, fact event.Fact, fn func(app.Stores) error) (bool, error) {
	return w.Store.HandleFact(ctx, fact, func(st app.Stores) error { return fn(w.wrap(st)) })
}

func (w withStores) RunJob(ctx context.Context, inv job.Invocation, fn func(app.Stores) error) (job.Outcome, error) {
	return w.Store.RunJob(ctx, inv, func(st app.Stores) error { return fn(w.wrap(st)) })
}

// racing stands for a database in which another request stored its
// reservation after the use case looked for the key, and before it wrote:
// the first look for the key and the check of overlaps see nothing, and the
// write is refused. With checked, the other request is stored earlier,
// between the first look for the key and the check of overlaps, which sees
// it.
type racing struct {
	finds   int
	checked bool
}

func (r *racing) wrap(st app.Stores) app.Stores {
	st.Reservations = racingReservations{ReservationStore: st.Reservations, race: r}
	st.Keys = racingKeys{KeyStore: st.Keys, race: r}
	return st
}

type racingReservations struct {
	app.ReservationStore
	race *racing
}

func (s racingReservations) Overlaps(ctx context.Context, room domain.RoomID, period domain.Period, except domain.ReservationID) (bool, error) {
	if s.race.checked {
		return s.ReservationStore.Overlaps(ctx, room, period, except)
	}
	return false, nil
}

type racingKeys struct {
	app.KeyStore
	race *racing
}

func (s racingKeys) Find(ctx context.Context, key string) (app.IdempotencyKey, error) {
	s.race.finds++
	if s.race.finds == 1 {
		return app.IdempotencyKey{}, app.ErrNotFound
	}
	return s.KeyStore.Find(ctx, key)
}

// racingUseCases returns the use cases over store, in a race that checked
// describes.
func racingUseCases(store *apptest.Store, ids app.IDGenerator, checked bool) *app.Reservations {
	race := &racing{checked: checked}
	return app.New(withStores{Store: store, wrap: race.wrap}, store.Mapping(), apptest.NewRooms(roomA), apptest.NewClock(now), ids)
}

func TestBookRoomInARace(t *testing.T) {
	t.Parallel()
	store := &apptest.Store{}
	ids := &apptest.IDs{}
	winner, err := app.New(store, store.Mapping(), apptest.NewRooms(roomA), apptest.NewClock(now), ids).BookRoom(t.Context(), booking("k1", on(10, 11)))
	if err != nil {
		t.Fatal(err)
	}

	// The store refuses an overlapping reservation that the check missed.
	racing := racingUseCases(store, ids, false)
	_, err = racing.BookRoom(t.Context(), booking("k2", on(10, 11)))
	wantAppKind(t, err, app.KindRoomAlreadyBooked)
	wantEvents(t, store, confirmedEvent(winner.Reservation.ID(), on(10, 11)))

	// A repeat of the winner that lost the race gets the reservation of the
	// winner.
	racing = racingUseCases(store, ids, false)
	got, err := racing.BookRoom(t.Context(), booking("k1", on(10, 11)))
	if err != nil {
		t.Fatal(err)
	}
	if got != winner {
		t.Errorf("got %+v, want the reservation of the request that won, %+v", got, winner)
	}

	// Another request with the key of the winner that lost the race is
	// refused, as it would be without the race.
	// The reservation was written before the key was refused, and is gone
	// with the transaction.
	racing = racingUseCases(store, ids, false)
	_, err = racing.BookRoom(t.Context(), booking("k1", on(12, 13)))
	wantAppKind(t, err, app.KindIdempotencyKeyReused)
	wantEvents(t, store, confirmedEvent(winner.Reservation.ID(), on(10, 11)))
}

// A client gives up on a booking and sends it again with the same key. The
// first try is stored after the second looked for the key, and before it
// checked for overlaps: the reservation in the way is the client's own, and
// the second try gets it, as any repeat does, instead of a refusal.
func TestBookRoomRepeatedWhileTheFirstTryIsStored(t *testing.T) {
	t.Parallel()
	store := &apptest.Store{}
	ids := &apptest.IDs{}
	first, err := app.New(store, store.Mapping(), apptest.NewRooms(roomA), apptest.NewClock(now), ids).BookRoom(t.Context(), booking("k1", on(10, 11)))
	if err != nil {
		t.Fatal(err)
	}

	again, err := racingUseCases(store, ids, true).BookRoom(t.Context(), booking("k1", on(10, 11)))
	if err != nil {
		t.Fatalf("got %v, want the reservation of the first try", err)
	}
	if again != first {
		t.Errorf("got %+v, want the reservation of the first try, %+v", again, first)
	}

	// Another request with that key is refused as a reuse of the key, as it
	// would be without the race.
	_, err = racingUseCases(store, ids, true).BookRoom(t.Context(), booking("k1", on(10, 12)))
	wantAppKind(t, err, app.KindIdempotencyKeyReused)

	// A request with another key finds the room booked.
	_, err = racingUseCases(store, ids, true).BookRoom(t.Context(), booking("k2", on(10, 11)))
	wantAppKind(t, err, app.KindRoomAlreadyBooked)
	wantEvents(t, store, confirmedEvent(first.Reservation.ID(), on(10, 11)))
}

// Facility says that the room is retired: the booking is refused, and so is
// a rescheduling of a reservation of the room, and nothing is stored.
func TestARoomThatFacilitySaysIsRetired(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	f.rooms.Retire(roomA.ID, now)
	_, err := f.uc.BookRoom(t.Context(), booking("k2", on(12, 13)))
	wantDomainKind(t, err, domain.KindRoomRetired)
	attendees := int32(2)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{
		Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees,
	})
	wantDomainKind(t, err, domain.KindRoomRetired)
	wantEvents(t, f.store, confirmedEvent(booked.Reservation.ID(), on(10, 11)))
}

func TestBookRoomWhenFacilitySaysNo(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := booking("k1", on(10, 11))
	in.Room = nobody
	_, err := f.uc.BookRoom(t.Context(), in)
	wantAppKind(t, err, app.KindUnknownRoom)
	if want := "No room has the id ff000000-0000-0000-0000-000000000000."; err == nil || err.Error() != want {
		t.Errorf("got the error %v, want %q", err, want)
	}

	cause := fmt.Errorf("%w: connection refused", app.ErrRoomsUnavailable)
	f.rooms.Fail(cause)
	_, err = f.uc.BookRoom(t.Context(), booking("k2", on(10, 11)))
	wantAppKind(t, err, app.KindFacilityUnavailable)
	if !errors.Is(err, cause) {
		t.Errorf("the error %v does not keep its cause, which the log needs", err)
	}
	want := "The rooms cannot be checked now. Try again later. (cause: the directory of rooms does not answer: connection refused)"
	if err == nil || err.Error() != want {
		t.Errorf("got the error %v, want %q: the log reads the cause after the detail", err, want)
	}

	// Any other failure of the directory is not a business error, and the
	// log keeps it.
	broke := errors.New("the directory broke")
	f.rooms.Fail(broke)
	_, err = f.uc.BookRoom(t.Context(), booking("k3", on(10, 11)))
	var business *app.Error
	if !errors.Is(err, broke) || errors.As(err, &business) {
		t.Errorf("got %v, want the failure of the directory, not a business error", err)
	}
	wantEvents(t, f.store)
}

func TestGetReservationThatDoesNotExist(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: apptest.ID(42)})
	wantAppKind(t, err, app.KindReservationNotFound)
}

func TestRescheduleReservation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	other := f.book(t, "k2", on(14, 15))
	id := booked.Reservation.ID()
	start, end, attendees := at(20, 12, 0), at(20, 14, 0), int32(6)

	// A longer period that overlaps the old one: a reservation never stands
	// in its own way.
	moved, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{
		Actor:       ann,
		Reservation: id, Read: 1, End: &start,
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Version != 2 || moved.Reservation.Period() != on(10, 12) || moved.Reservation.Attendees() != 4 {
		t.Errorf("got %+v, want version 2, from 10:00 to 12:00, with 4 attendees", moved)
	}

	moved, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{
		Actor:       ann,
		Reservation: id, Read: 2, Start: &start, End: &end, Attendees: &attendees,
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Version != 3 || moved.Reservation.Period() != on(12, 14) || moved.Reservation.Attendees() != 6 {
		t.Errorf("got %+v, want version 3, from 12:00 to 14:00, with 6 attendees", moved)
	}

	// The version that the client read is the current one. A change that
	// names an older one is refused before the rules apply: the client reads
	// the reservation again first.
	tooMany := int32(9)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 2, Attendees: &attendees})
	wantAppKind(t, err, app.KindVersionMismatch)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 2, Attendees: &tooMany})
	wantAppKind(t, err, app.KindVersionMismatch)
	// Another reservation holds 14:00 to 15:00.
	later := at(20, 15, 0)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 3, End: &later})
	wantAppKind(t, err, app.KindRoomAlreadyBooked)
	// The rules of a booking apply.
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 3, Attendees: &tooMany})
	wantDomainKind(t, err, domain.KindOverCapacity)
	// A reservation that does not exist.
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: apptest.ID(42), Read: 1})
	wantAppKind(t, err, app.KindReservationNotFound)
	// Facility does not answer. A client that read an old version learns it
	// all the same: the reservation is read before Facility is asked.
	f.rooms.Fail(app.ErrRoomsUnavailable)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 3, Attendees: &attendees})
	wantAppKind(t, err, app.KindFacilityUnavailable)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 2, Attendees: &attendees})
	wantAppKind(t, err, app.KindVersionMismatch)

	// Each rescheduling is an event of its own, with the new period and
	// attendees; a refused one is no event.
	wantEvents(t, f.store,
		confirmedEvent(id, on(10, 11)),
		confirmedEvent(other.Reservation.ID(), on(14, 15)),
		rescheduledEvent(id, on(10, 12), 4),
		rescheduledEvent(id, on(12, 14), 6))
}

// rescheduled returns the change of another transaction that sets the
// attendees of the reservation, as another client's rescheduling does.
func rescheduled(ctx context.Context, store *apptest.Store, id domain.ReservationID, attendees int32) func(app.Stores) error {
	return func(st app.Stores) error {
		v, err := st.Reservations.Get(ctx, id)
		if err != nil {
			return err
		}
		changed, events, err := v.Reservation.Reschedule(roomA, v.Reservation.Period(), attendees, now)
		if err != nil {
			return err
		}
		version, err := st.Reservations.Update(ctx, changed, v.Version, now)
		if err != nil {
			return err
		}
		envelopes, err := store.Mapping().Envelopes(events, version)
		if err != nil {
			return err
		}
		return st.Events.Add(ctx, envelopes, now)
	}
}

// nothing is the change of another transaction that commits and changes
// nothing that a use case reads.
func nothing(app.Stores) error { return nil }

// runs returns how often the fake ran a function during call.
func runs(store *apptest.Store, call func()) int {
	before := store.Runs()
	call()
	return store.Runs() - before
}

// Another transaction commits while the function of a use case runs, and
// the first write of the function meets a conflict. The function runs again,
// reads anew, and succeeds: the result and the events are those of the
// second run alone.
func TestAFunctionRunsAgainAfterAConflict(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.store.Meanwhile(nothing)
	var booked app.Versioned
	if n := runs(f.store, func() { booked = f.book(t, "k1", on(10, 11)) }); n != 3 {
		t.Errorf("the booking ran %d functions, want 3: the look for the key, and two runs of the booking", n)
	}
	if booked.Version != 1 || booked.Reservation.ID() != apptest.ID(1) {
		t.Errorf("got %+v, want the reservation of the booking at version 1", booked)
	}
	id := booked.Reservation.ID()

	attendees := int32(6)
	f.store.Meanwhile(nothing)
	var moved app.Versioned
	var err error
	n := runs(f.store, func() {
		moved, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 1, Attendees: &attendees})
	})
	if err != nil || moved.Version != 2 || moved.Reservation.Attendees() != 6 || n != 3 {
		t.Errorf("got %+v and %v after %d runs, want version 2 with 6 attendees after 3 runs", moved, err, n)
	}

	f.store.Meanwhile(nothing)
	var cancelled app.Versioned
	n = runs(f.store, func() {
		cancelled, err = f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 2})
	})
	if err != nil || cancelled.Version != 3 || cancelled.Reservation.Status() != domain.StatusCancelled || n != 2 {
		t.Errorf("got %+v and %v after %d runs, want version 3, cancelled, after 2 runs", cancelled, err, n)
	}
	wantEvents(t, f.store,
		confirmedEvent(id, on(10, 11)),
		rescheduledEvent(id, on(10, 11), 6),
		domain.ReservationCancelled{
			Reservation: id, Room: roomA.ID, Period: on(10, 11),
			Organizer: "ann@example.com", Reason: domain.ReasonRequested, OccurredAt: now,
		})
}

// A booking whose first write meets another booking of the same slot runs
// again, and the second run finds the slot booked: the decision rests on what
// the run reads.
func TestABookingThatMeetsAnotherRunsAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other := domain.Restore(apptest.ID(99), roomA.ID, on(10, 11), 2, domain.RestoreOrganizer("bob", "bob@example.com"), domain.StatusConfirmed)
	f.store.Meanwhile(func(st app.Stores) error {
		_, err := st.Reservations.Add(t.Context(), other, now)
		return err
	})
	n := runs(f.store, func() {
		_, err := f.uc.BookRoom(t.Context(), booking("k1", on(10, 11)))
		wantAppKind(t, err, app.KindRoomAlreadyBooked)
	})
	if n != 3 {
		t.Errorf("the booking ran %d functions, want 3: the look for the key, and two runs of the booking", n)
	}
	page, _, err := f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 10})
	if err != nil || len(page) != 1 || page[0].ID() != other.ID() {
		t.Errorf("got %v and %v, want the other reservation alone", page, err)
	}
}

// Another client changes the reservation between the read of a use case and
// its write. The write meets a conflict, and the function runs again: it
// reads the reservation at the version of the other change, which is not the
// version that the client read. The change is refused as it would be without
// the race, and never tried a third time, so that it overwrites nothing that
// the client did not see.
func TestChangeInARace(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	id := booked.Reservation.ID()

	f.store.Meanwhile(rescheduled(t.Context(), f.store, id, 6))
	n := runs(f.store, func() {
		_, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 1})
		wantAppKind(t, err, app.KindVersionMismatch)
	})
	if n != 2 {
		t.Errorf("the cancellation ran %d functions, want 2", n)
	}

	attendees := int32(2)
	f.store.Meanwhile(rescheduled(t.Context(), f.store, id, 7))
	n = runs(f.store, func() {
		_, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 2, Attendees: &attendees})
		wantAppKind(t, err, app.KindVersionMismatch)
	})
	if n != 3 {
		t.Errorf("the rescheduling ran %d functions, want 3: the first read, and two runs of the change", n)
	}

	// The store refuses an overlapping period that the check of a
	// rescheduling missed.
	later := f.book(t, "k2", on(12, 13))
	start := at(20, 10, 0)
	_, err := racingUseCases(f.store, &apptest.IDs{}, false).RescheduleReservation(t.Context(),
		app.RescheduleReservationInput{Actor: ann, Reservation: later.Reservation.ID(), Read: 1, Start: &start})
	wantAppKind(t, err, app.KindRoomAlreadyBooked)

	// Only the changes of the other client are stored.
	wantEvents(t, f.store,
		confirmedEvent(id, on(10, 11)),
		rescheduledEvent(id, on(10, 11), 6),
		rescheduledEvent(id, on(10, 11), 7),
		confirmedEvent(later.Reservation.ID(), on(12, 13)))
}

// When every run of a function meets a conflict, the use case gives up with a
// business error of its own, and stores nothing.
func TestTooManyConflicts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.store.Meanwhile(nothing, nothing, nothing)
	n := runs(f.store, func() {
		_, err := f.uc.BookRoom(t.Context(), booking("k1", on(10, 11)))
		wantAppKind(t, err, app.KindTooManyConflicts)
		if !errors.Is(err, app.ErrTooManyConflicts) {
			t.Errorf("the error %v does not keep its cause, which the log needs", err)
		}
		want := "book room: Other changes of the same data came in between on every try. Send the request again."
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("got the error %v, want it to start with %q", err, want)
		}
	})
	if n != 1+apptest.Tries {
		t.Errorf("the booking ran %d functions, want the look for the key and %d runs of the booking", n, apptest.Tries)
	}
	wantEvents(t, f.store)
	_, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: apptest.ID(1)})
	wantAppKind(t, err, app.KindReservationNotFound)
}

// A request that needs a room asks Facility once, before the function of its
// transaction: a function that runs again after a conflict does not ask
// again, and neither does a booking that looks for its key again after the
// store refused its write (TPL-0032, TPL-0033). A request that needs no room
// does not ask.
func TestFacilityIsAskedOnceForEachRequest(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	asked := func(rooms *apptest.Rooms, call func()) int {
		before := rooms.Asked()
		call()
		return rooms.Asked() - before
	}

	f.store.Meanwhile(nothing)
	var booked app.Versioned
	n := asked(f.rooms, func() {
		if functions := runs(f.store, func() { booked = f.book(t, "k1", on(10, 11)) }); functions != 3 {
			t.Errorf("the booking ran %d functions, want 3: the look for the key, and two runs of the booking", functions)
		}
	})
	if n != 1 {
		t.Errorf("a booking whose function ran twice asked Facility %d times, want once", n)
	}

	f.store.Meanwhile(nothing, nothing, nothing)
	n = asked(f.rooms, func() {
		_, err := f.uc.BookRoom(t.Context(), booking("k2", on(12, 13)))
		wantAppKind(t, err, app.KindTooManyConflicts)
	})
	if n != 1 {
		t.Errorf("a booking whose function ran %d times asked Facility %d times, want once", apptest.Tries, n)
	}

	attendees := int32(6)
	f.store.Meanwhile(nothing)
	n = asked(f.rooms, func() {
		in := app.RescheduleReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees}
		if functions := runs(f.store, func() {
			if _, err := f.uc.RescheduleReservation(t.Context(), in); err != nil {
				t.Error(err)
			}
		}); functions != 3 {
			t.Errorf("the rescheduling ran %d functions, want 3: the first read, and two runs of the change", functions)
		}
	})
	if n != 1 {
		t.Errorf("a rescheduling whose function ran twice asked Facility %d times, want once", n)
	}

	f.rooms.Fail(fmt.Errorf("%w: Facility does not answer", app.ErrRoomsUnavailable))
	n = asked(f.rooms, func() {
		_, err := f.uc.BookRoom(t.Context(), booking("k3", on(14, 15)))
		wantAppKind(t, err, app.KindFacilityUnavailable)
	})
	if n != 1 {
		t.Errorf("a booking that Facility did not answer asked it %d times, want once", n)
	}
	f.rooms.Fail(nil)

	n = asked(f.rooms, func() {
		f.book(t, "k1", on(10, 11))
		if _, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: booked.Reservation.ID()}); err != nil {
			t.Error(err)
		}
		if _, _, err := f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 10}); err != nil {
			t.Error(err)
		}
		cancel := app.CancelReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 2}
		if _, err := f.uc.CancelReservation(t.Context(), cancel); err != nil {
			t.Error(err)
		}
	})
	if n != 0 {
		t.Errorf("a repeated booking, a read, a list, and a cancellation asked Facility %d times, want never", n)
	}

	// The store refuses the write of a booking whose checks missed another
	// booking of the slot, and the use case looks for its key again.
	store := &apptest.Store{}
	ids := &apptest.IDs{}
	if _, err := app.New(store, store.Mapping(), apptest.NewRooms(roomA), apptest.NewClock(now), ids).BookRoom(t.Context(), booking("k1", on(10, 11))); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"k2", "k1"} {
		rooms := apptest.NewRooms(roomA)
		race := &racing{}
		uc := app.New(withStores{Store: store, wrap: race.wrap}, store.Mapping(), rooms, apptest.NewClock(now), ids)
		_, err := uc.BookRoom(t.Context(), booking(key, on(10, 11)))
		if key == "k1" && err != nil {
			t.Errorf("a repeat that lost the race got %v, want the reservation of the first booking", err)
		}
		if key == "k2" {
			wantAppKind(t, err, app.KindRoomAlreadyBooked)
		}
		if n := rooms.Asked(); n != 1 {
			t.Errorf("a booking with the key %s that the store refused asked Facility %d times, want once", key, n)
		}
	}
}

func TestCancelReservation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	id := booked.Reservation.ID()

	_, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 2})
	wantAppKind(t, err, app.KindVersionMismatch)

	cancelled, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 1})
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Version != 2 || cancelled.Reservation.Status() != domain.StatusCancelled {
		t.Errorf("got %+v, want a cancelled reservation at version 2", cancelled)
	}
	// The period is free again.
	f.book(t, "k2", on(10, 11))

	_, err = f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 2})
	wantDomainKind(t, err, domain.KindReservationCancelled)
	attendees := int32(2)
	_, err = f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 2, Attendees: &attendees})
	wantDomainKind(t, err, domain.KindReservationCancelled)
	_, err = f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: apptest.ID(42), Read: 1})
	wantAppKind(t, err, app.KindReservationNotFound)

	wantEvents(t, f.store,
		confirmedEvent(id, on(10, 11)),
		domain.ReservationCancelled{
			Reservation: id, Room: roomA.ID, Period: on(10, 11),
			Organizer: "ann@example.com", Reason: domain.ReasonRequested, OccurredAt: now,
		},
		confirmedEvent(apptest.ID(2), on(10, 11)))
}

// Only the organizer reschedules a reservation, and only the organizer or
// staff cancels it (TPL-0030). The rule comes as soon as the reservation is
// read, before every other rule about it: before the version that the client
// read, the state of the reservation, and Facility. A refused change changes
// nothing, and reading stays open to everyone.
func TestOnlyTheOrganizerChangesAReservation(t *testing.T) {
	t.Parallel()
	bob := domain.PersonActor("bob", "bob@example.com", nil)
	staff := domain.PersonActor("sue", "sue@example.com", []string{domain.RoleStaff})
	process := domain.ProcessActor("notification")
	attendees := int32(2)
	reschedule := func(f fixture, actor domain.Actor, id domain.ReservationID, read app.Version) error {
		_, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: actor, Reservation: id, Read: read, Attendees: &attendees})
		return err
	}
	cancel := func(f fixture, actor domain.Actor, id domain.ReservationID, read app.Version) error {
		_, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: actor, Reservation: id, Read: read})
		return err
	}

	f := newFixture(t)
	id := f.book(t, "k1", on(10, 11)).Reservation.ID()
	// Facility does not answer: a refused rescheduling never asks it.
	f.rooms.Fail(fmt.Errorf("%w: Facility is not asked", app.ErrRoomsUnavailable))
	for _, actor := range []domain.Actor{bob, staff, process} {
		for _, read := range []app.Version{1, 7} {
			wantDomainKind(t, reschedule(f, actor, id, read), domain.KindNotTheOrganizer)
		}
	}
	for _, actor := range []domain.Actor{bob, process} {
		for _, read := range []app.Version{1, 7} {
			wantDomainKind(t, cancel(f, actor, id, read), domain.KindNotTheOrganizer)
		}
	}
	// Everyone reads it.
	for _, actor := range []domain.Actor{bob, staff, process} {
		if _, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: actor, Reservation: id}); err != nil {
			t.Errorf("%+v cannot read the reservation: %v", actor, err)
		}
	}
	wantEvents(t, f.store, confirmedEvent(id, on(10, 11)))

	// The organizer reschedules it; staff cancels it, though another person
	// booked it.
	f.rooms.Fail(nil)
	if err := reschedule(f, ann, id, 1); err != nil {
		t.Fatalf("the organizer cannot reschedule the reservation: %v", err)
	}
	if err := cancel(f, staff, id, 2); err != nil {
		t.Fatalf("staff cannot cancel the reservation of another person: %v", err)
	}
	// Once cancelled, it refuses another person still for who they are, and
	// the organizer for its state.
	wantDomainKind(t, cancel(f, bob, id, 3), domain.KindNotTheOrganizer)
	wantDomainKind(t, reschedule(f, bob, id, 3), domain.KindNotTheOrganizer)
	wantDomainKind(t, cancel(f, ann, id, 3), domain.KindReservationCancelled)
	wantDomainKind(t, reschedule(f, ann, id, 3), domain.KindReservationCancelled)
	wantEvents(t, f.store,
		confirmedEvent(id, on(10, 11)),
		rescheduledEvent(id, on(10, 11), 2),
		domain.ReservationCancelled{
			Reservation: id, Room: roomA.ID, Period: on(10, 11),
			Organizer: "ann@example.com", Reason: domain.ReasonRequested, OccurredAt: now,
		})
}

// A reservation from before people signed in to book has no organizer id:
// nobody reschedules it, not even the person whose address it holds, and
// only staff cancels it.
func TestAReservationWithoutAnOrganizerID(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	old := domain.Restore(apptest.ID(9), roomA.ID, on(10, 11), 4, domain.RestoreOrganizer("", "ann@example.com"), domain.StatusConfirmed)
	if err := f.store.Run(t.Context(), func(st app.Stores) error {
		_, err := st.Reservations.Add(t.Context(), old, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	attendees := int32(2)
	for _, actor := range []domain.Actor{ann, domain.PersonActor("sue", "sue@example.com", []string{domain.RoleStaff})} {
		_, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: actor, Reservation: old.ID(), Read: 1, Attendees: &attendees})
		wantDomainKind(t, err, domain.KindNotTheOrganizer)
	}
	_, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: old.ID(), Read: 1})
	wantDomainKind(t, err, domain.KindNotTheOrganizer)
	cancelled, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{
		Actor: domain.PersonActor("sue", "sue@example.com", []string{domain.RoleStaff}), Reservation: old.ID(), Read: 1,
	})
	if err != nil || cancelled.Reservation.Status() != domain.StatusCancelled {
		t.Fatalf("got %+v, %v, want staff to cancel the reservation", cancelled, err)
	}
	// The mail of the cancellation goes to the address that it holds.
	wantEvents(t, f.store, domain.ReservationCancelled{
		Reservation: old.ID(), Room: roomA.ID, Period: on(10, 11),
		Organizer: "ann@example.com", Reason: domain.ReasonRequested, OccurredAt: now,
	})
}

func TestCancelReservationTooLate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	f.clock.Set(at(20, 9, 31))
	_, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1})
	wantDomainKind(t, err, domain.KindCancellationTooLate)
	wantEvents(t, f.store, confirmedEvent(booked.Reservation.ID(), on(10, 11)))
}

func TestListReservations(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	// Booked out of order: the list is in the order of the start.
	for i, hour := range []int{15, 9, 12, 10} {
		f.book(t, fmt.Sprintf("k%d", i), on(hour, hour+1))
	}
	inB := booking("kb", on(9, 10))
	inB.Room = roomB.ID
	if _, err := f.uc.BookRoom(t.Context(), inB); err != nil {
		t.Fatal(err)
	}

	// list follows the cursors to the last page, and fails the test after
	// more pages than the reservations could fill.
	list := func(in app.ListReservationsInput) []string {
		t.Helper()
		var starts []string
		for pages := 1; ; pages++ {
			if pages > 10 {
				t.Fatalf("%+v: the cursors lead to more than 10 pages", in)
			}
			page, next, err := f.uc.ListReservations(t.Context(), in)
			if err != nil {
				t.Fatal(err)
			}
			if len(page) > in.Limit {
				t.Errorf("a page holds %d reservations, and the limit is %d", len(page), in.Limit)
			}
			for _, r := range page {
				starts = append(starts, fmt.Sprintf("%s@%02d", r.Room().String()[:2], r.Period().Start.In(tokyo).Hour()))
			}
			if next == "" {
				return starts
			}
			in.Cursor = next
		}
	}
	room := roomA.ID
	from, to := at(20, 10, 0), at(20, 15, 0)
	tests := []struct {
		name string
		in   app.ListReservationsInput
		want string
	}{
		{"all, two at a time", app.ListReservationsInput{Actor: ann, Limit: 2}, "[0a@09 0b@09 0a@10 0a@12 0a@15]"},
		{"one room", app.ListReservationsInput{Actor: ann, Room: &room, Limit: 3}, "[0a@09 0a@10 0a@12 0a@15]"},
		// The reservation from 9:00 to 10:00 ends when the window starts,
		// and the one from 15:00 starts when it ends.
		{"a window", app.ListReservationsInput{Actor: ann, From: &from, To: &to, Limit: 1}, "[0a@10 0a@12]"},
	}
	for _, tt := range tests {
		if got := fmt.Sprint(list(tt.in)); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}

	// The last page has no cursor, even when it is full.
	page, next, err := f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 5})
	if err != nil || len(page) != 5 || next != "" {
		t.Errorf("got %d reservations, the cursor %q, and the error %v; want all 5 and no cursor", len(page), next, err)
	}
	// A limit below 1 lists one reservation a page.
	page, next, err = f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 0})
	if err != nil || len(page) != 1 || next == "" {
		t.Errorf("got %d reservations, the cursor %q, and the error %v; want 1 and a cursor", len(page), next, err)
	}

	_, _, err = f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 2, Cursor: "not-a-cursor"})
	wantAppKind(t, err, app.KindInvalidCursor)
	// A cursor is base64url text. One with a character outside that alphabet
	// is refused, even when the text before the character decodes to a
	// cursor of this API. The decoded cursor is filled with spaces, which
	// JSON ignores, so that the decoder reads all of it before the character.
	raw, err := base64.RawURLEncoding.DecodeString(next)
	if err != nil {
		t.Fatal(err)
	}
	for len(raw)%3 != 0 {
		raw = append(raw, ' ')
	}
	_, _, err = f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 2, Cursor: base64.RawURLEncoding.EncodeToString(raw) + "*"})
	wantAppKind(t, err, app.KindInvalidCursor)
}

// listing records the queries that reach List.
type listing struct {
	app.ReservationStore
	queries *[]app.ListQuery
}

func (s listing) List(ctx context.Context, q app.ListQuery) ([]domain.Reservation, error) {
	*s.queries = append(*s.queries, q)
	return s.ReservationStore.List(ctx, q)
}

// A page asks the store for one reservation more than it holds, to learn
// whether another page follows, and for no more.
func TestListReservationsAsksForOneMore(t *testing.T) {
	t.Parallel()
	var queries []app.ListQuery
	store := withStores{Store: &apptest.Store{}, wrap: func(st app.Stores) app.Stores {
		st.Reservations = listing{ReservationStore: st.Reservations, queries: &queries}
		return st
	}}
	uc := app.New(store, store.Mapping(), apptest.NewRooms(roomA), apptest.NewClock(now), &apptest.IDs{})
	if _, _, err := uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 2}); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 || queries[0].Limit != 3 {
		t.Errorf("got the queries %+v, want one with the limit 3", queries)
	}
}

// broken makes the stores fail in the method that it names, as stores
// whose database goes down in the middle of a use case.
type broken string

var errDown = errors.New("the database is down")

func (b broken) wrap(st app.Stores) app.Stores {
	st.Reservations = brokenReservations{ReservationStore: st.Reservations, broken: b}
	st.Keys = brokenKeys{KeyStore: st.Keys, broken: b}
	st.Events = brokenEvents{EventStore: st.Events, broken: b}
	return st
}

// useCases returns the use cases of the fixture, over stores that fail in
// the method that b names.
func (b broken) useCases(f fixture) *app.Reservations {
	return app.New(withStores{Store: f.store, wrap: b.wrap}, f.store.Mapping(), f.rooms, f.clock, &apptest.IDs{})
}

type brokenReservations struct {
	app.ReservationStore
	broken broken
}

func (s brokenReservations) Get(ctx context.Context, id domain.ReservationID) (app.Versioned, error) {
	if s.broken == "Get" {
		return app.Versioned{}, errDown
	}
	return s.ReservationStore.Get(ctx, id)
}

func (s brokenReservations) Overlaps(ctx context.Context, room domain.RoomID, period domain.Period, except domain.ReservationID) (bool, error) {
	if s.broken == "Overlaps" {
		return false, errDown
	}
	return s.ReservationStore.Overlaps(ctx, room, period, except)
}

func (s brokenReservations) List(ctx context.Context, q app.ListQuery) ([]domain.Reservation, error) {
	if s.broken == "List" {
		return nil, errDown
	}
	return s.ReservationStore.List(ctx, q)
}

func (s brokenReservations) Add(ctx context.Context, r domain.Reservation, at time.Time) (app.Version, error) {
	if s.broken == "Add" {
		return 0, errDown
	}
	return s.ReservationStore.Add(ctx, r, at)
}

func (s brokenReservations) Update(ctx context.Context, r domain.Reservation, read app.Version, at time.Time) (app.Version, error) {
	if s.broken == "Update" {
		return 0, errDown
	}
	return s.ReservationStore.Update(ctx, r, read, at)
}

type brokenKeys struct {
	app.KeyStore
	broken broken
}

func (s brokenKeys) Find(ctx context.Context, key string) (app.IdempotencyKey, error) {
	if s.broken == "Find" {
		return app.IdempotencyKey{}, errDown
	}
	return s.KeyStore.Find(ctx, key)
}

func (s brokenKeys) Add(ctx context.Context, key app.IdempotencyKey, at time.Time) error {
	if s.broken == "AddKey" {
		return errDown
	}
	return s.KeyStore.Add(ctx, key, at)
}

type brokenEvents struct {
	app.EventStore
	broken broken
}

func (s brokenEvents) Add(ctx context.Context, envelopes []event.Envelope, at time.Time) error {
	if s.broken == "AddEvents" {
		return errDown
	}
	return s.EventStore.Add(ctx, envelopes, at)
}

// A failure of the store is not a business error: it reaches the client as
// an internal error, and the log keeps it. Each use case passes on the
// failure of each method that it calls.
func TestFailuresOfTheStore(t *testing.T) {
	t.Parallel()
	attendees := int32(2)
	tests := []struct {
		name   string
		broken broken
		call   func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error
	}{
		{"get", "Get", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.GetReservation(ctx, app.GetReservationInput{Actor: ann, Reservation: booked.Reservation.ID()})
			return err
		}},
		{"look for the key of a booking", "Find", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, err := uc.BookRoom(ctx, booking("k2", on(12, 13)))
			return err
		}},
		{"get the reservation of a repeated booking", "Get", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, err := uc.BookRoom(ctx, booking("k1", on(10, 11)))
			return err
		}},
		{"check a booking for overlaps", "Overlaps", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, err := uc.BookRoom(ctx, booking("k2", on(12, 13)))
			return err
		}},
		{"add a booking", "Add", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, err := uc.BookRoom(ctx, booking("k2", on(12, 13)))
			return err
		}},
		{"add the key of a booking", "AddKey", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, err := uc.BookRoom(ctx, booking("k2", on(12, 13)))
			return err
		}},
		{"add the events of a booking", "AddEvents", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, err := uc.BookRoom(ctx, booking("k2", on(12, 13)))
			return err
		}},
		{"load a rescheduling", "Get", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.RescheduleReservation(ctx, app.RescheduleReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees})
			return err
		}},
		{"check a rescheduling for overlaps", "Overlaps", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.RescheduleReservation(ctx, app.RescheduleReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees})
			return err
		}},
		{"update a rescheduling", "Update", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.RescheduleReservation(ctx, app.RescheduleReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees})
			return err
		}},
		{"add the events of a rescheduling", "AddEvents", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.RescheduleReservation(ctx, app.RescheduleReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1, Attendees: &attendees})
			return err
		}},
		{"load a cancellation", "Get", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.CancelReservation(ctx, app.CancelReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1})
			return err
		}},
		{"update a cancellation", "Update", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.CancelReservation(ctx, app.CancelReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1})
			return err
		}},
		{"add the events of a cancellation", "AddEvents", func(ctx context.Context, uc *app.Reservations, booked app.Versioned) error {
			_, err := uc.CancelReservation(ctx, app.CancelReservationInput{Actor: ann, Reservation: booked.Reservation.ID(), Read: 1})
			return err
		}},
		{"list", "List", func(ctx context.Context, uc *app.Reservations, _ app.Versioned) error {
			_, _, err := uc.ListReservations(ctx, app.ListReservationsInput{Actor: ann, Limit: 1})
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			booked := f.book(t, "k1", on(10, 11))
			err := tt.call(t.Context(), tt.broken.useCases(f), booked)
			var business *app.Error
			if !errors.Is(err, errDown) || errors.As(err, &business) {
				t.Errorf("got %v, want the failure of the store, not a business error", err)
			}
			// The transaction rolled back what the use case wrote before the
			// failure: the store holds the first booking alone, unchanged.
			wantEvents(t, f.store, confirmedEvent(booked.Reservation.ID(), on(10, 11)))
			page, _, err := f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 10})
			if err != nil || len(page) != 1 || page[0] != booked.Reservation {
				t.Errorf("the store holds %+v (%v), want the first booking alone, as it was", page, err)
			}
		})
	}
}

// A use case refuses a period that another reservation holds before it asks
// the store to write anything: the check of overlaps gives the common case its
// answer early, even when the write would fail.
func TestOverlapsAreRefusedBeforeAWrite(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.book(t, "k1", on(10, 12))
	later := f.book(t, "k2", on(12, 13))

	_, err := broken("Add").useCases(f).BookRoom(t.Context(), booking("k3", on(11, 13)))
	wantAppKind(t, err, app.KindRoomAlreadyBooked)

	start := at(20, 11, 0)
	_, err = broken("Update").useCases(f).RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: later.Reservation.ID(), Read: 1, Start: &start})
	wantAppKind(t, err, app.KindRoomAlreadyBooked)
}

// Each change hands the mapping the version that the store gave the
// reservation, which the envelopes of the change carry as their sequence,
// also when the function of the change ran again after a conflict.
func TestEachEventCarriesTheVersionOfItsChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.store.Meanwhile(nothing)
	booked := f.book(t, "k1", on(10, 11))
	id := booked.Reservation.ID()
	attendees := int32(6)
	f.store.Meanwhile(nothing)
	if _, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 1, Attendees: &attendees}); err != nil {
		t.Fatal(err)
	}
	f.store.Meanwhile(nothing)
	if _, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 2}); err != nil {
		t.Fatal(err)
	}
	var sequences []string
	for _, e := range f.store.Envelopes() {
		sequences = append(sequences, e.Sequence)
	}
	want := []string{event.Sequence(1), event.Sequence(2), event.Sequence(3)}
	if !slices.Equal(sequences, want) {
		t.Errorf("the events have the sequences %q, want %q: the versions of their changes", sequences, want)
	}
}

// A mapping that fails, as for a domain event without a case, fails the
// change, whose transaction stores nothing: neither the reservation, nor its
// key, nor any event.
func TestAFailingMappingStoresNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", on(10, 11))
	id := booked.Reservation.ID()
	noCase := errors.New("the domain event has no case")
	f.store.Mapping().Fail(noCase)
	attendees := int32(6)
	for name, call := range map[string]func() error{
		"book": func() error {
			_, err := f.uc.BookRoom(t.Context(), booking("k2", on(12, 13)))
			return err
		},
		"reschedule": func() error {
			_, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{Actor: ann, Reservation: id, Read: 1, Attendees: &attendees})
			return err
		},
		"cancel": func() error {
			_, err := f.uc.CancelReservation(t.Context(), app.CancelReservationInput{Actor: ann, Reservation: id, Read: 1})
			return err
		},
	} {
		err := call()
		var business *app.Error
		if !errors.Is(err, noCase) || errors.As(err, &business) {
			t.Errorf("%s: got %v, want the failure of the mapping, not a business error", name, err)
		}
	}
	wantEvents(t, f.store, confirmedEvent(id, on(10, 11)))
	page, _, err := f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 10})
	if err != nil || len(page) != 1 || page[0] != booked.Reservation {
		t.Errorf("the store holds %+v (%v), want the first booking alone, as it was", page, err)
	}
	err = f.store.Run(t.Context(), func(st app.Stores) error {
		_, err := st.Keys.Find(t.Context(), "k2")
		return err
	})
	if !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v for the key of the failed booking, want app.ErrNotFound", err)
	}
}

// The clock and the generator of ids can be plain functions, and a booking
// for which no id can be made books nothing.
func TestPortsAsFunctions(t *testing.T) {
	t.Parallel()
	store := &apptest.Store{}
	clock := app.ClockFunc(func() time.Time { return now })
	ids := app.IDGeneratorFunc(func() (domain.ReservationID, error) { return apptest.ID(7), nil })
	booked, err := app.New(store, store.Mapping(), apptest.NewRooms(roomA), clock, ids).BookRoom(t.Context(), booking("k1", on(10, 11)))
	if err != nil {
		t.Fatal(err)
	}
	if booked.Reservation.ID() != apptest.ID(7) {
		t.Errorf("got the id %s, want the one of the function, %s", booked.Reservation.ID(), apptest.ID(7))
	}

	errNoID := errors.New("no randomness")
	ids = app.IDGeneratorFunc(func() (domain.ReservationID, error) { return domain.ReservationID{}, errNoID })
	_, err = app.New(store, store.Mapping(), apptest.NewRooms(roomA), clock, ids).BookRoom(t.Context(), booking("k2", on(12, 13)))
	var business *app.Error
	if !errors.Is(err, errNoID) || errors.As(err, &business) {
		t.Errorf("got %v, want the failure of the generator of ids, not a business error", err)
	}
	wantEvents(t, store, confirmedEvent(apptest.ID(7), on(10, 11)))
}

// JSON writes no time after the year 9999, so neither the fingerprint of a
// booking nor the cursor of a list can hold one. Such a time is a failure,
// not a business error, and the log keeps what JSON said; the API never
// sends one.
func TestTimesAfterTheYear9999(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	far := func(day int) domain.Period {
		return domain.Period{Start: time.Date(10000, time.January, day, 10, 0, 0, 0, tokyo), End: time.Date(10000, time.January, day, 11, 0, 0, 0, tokyo)}
	}
	wantJSONFailure := func(err error) {
		t.Helper()
		var business *app.Error
		var marshal *json.MarshalerError
		if !errors.As(err, &marshal) || errors.As(err, &business) {
			t.Errorf("got %v, want the failure of JSON, not a business error", err)
		}
	}
	_, err := f.uc.BookRoom(t.Context(), booking("k1", far(3)))
	wantJSONFailure(err)

	err = f.store.Run(t.Context(), func(st app.Stores) error {
		for i := range 2 {
			r := domain.Restore(apptest.ID(uint64(i+1)), roomA.ID, far(3+i), 4, domain.RestoreOrganizer("ann", "ann@example.com"), domain.StatusConfirmed)
			if _, err := st.Reservations.Add(t.Context(), r, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.uc.ListReservations(t.Context(), app.ListReservationsInput{Actor: ann, Limit: 1})
	wantJSONFailure(err)
	wantEvents(t, f.store)
}

// Every kind is listed once, so that the tests that walk Kinds see each.
func TestKinds(t *testing.T) {
	t.Parallel()
	kinds := app.Kinds()
	seen := map[app.Kind]bool{}
	for i, kind := range kinds {
		if kind != app.Kind(i+1) || seen[kind] {
			t.Errorf("Kinds()[%d] is %d: list every kind once, in the order of their values", i, kind)
		}
		seen[kind] = true
	}
	// The list ends with the last kind. A new kind goes after it, and takes
	// its place here.
	if last := app.KindForbidden; len(kinds) != int(last) {
		t.Errorf("Kinds() lists %d kinds, want every kind up to %d", len(kinds), last)
	}
}
