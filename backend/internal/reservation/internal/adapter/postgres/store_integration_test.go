//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// at is a moment far enough ahead that every rule about the past holds.
var at = time.Date(2030, time.June, 3, 9, 0, 0, 0, time.UTC)

// organizer is the person who calls the use cases, and owner the organizer
// of the reservations that the tests store.
var (
	organizer = domain.PersonActor("it-organizer", "organizer@example.com", nil)
	owner     = domain.RestoreOrganizer("it-organizer", "organizer@example.com")
)

// newStore returns the transactions over the real database, connected as the
// runtime role of Reservation, through which a test reaches the stores, and
// a room of its own for the test. Other tests run at the same time and leave
// their rows, so a test looks only at its own room; the rows of the room, and
// their events, are deleted when the test ends.
func newStore(t *testing.T) (store *postgres.Transactions, room domain.RoomID, pool *pgxpool.Pool) {
	t.Helper()
	pool = postgrestest.Open(t, "reservation")
	room = domain.RoomID(newUUID(t))
	deleteRoom(t, pool, room)
	return postgres.NewTransactions(platformpostgres.NewDB(pool)), room, pool
}

// deleteRoom deletes the reservations of the room, their events, and the
// usage of the room when the test ends.
func deleteRoom(t *testing.T, pool *pgxpool.Pool, room domain.RoomID) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		for _, statement := range []string{
			"DELETE FROM outbox WHERE payload #>> '{data,roomId}' = $1::uuid::text",
			"DELETE FROM idempotency_keys WHERE reservation_id IN (SELECT id FROM reservations WHERE room_id = $1)",
			"DELETE FROM reservations WHERE room_id = $1",
			"DELETE FROM room_usage WHERE room_id = $1",
		} {
			if _, err := pool.Exec(ctx, statement, uuid.UUID(room)); err != nil {
				t.Errorf("cannot delete the rows of the test: %v", err)
			}
		}
	})
}

func newUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// hours returns the period from h1:00 to h2:00 on the day of at.
func hours(h1, h2 int) domain.Period {
	day := at.Truncate(24 * time.Hour)
	return domain.Period{Start: day.Add(time.Duration(h1) * time.Hour), End: day.Add(time.Duration(h2) * time.Hour)}
}

// confirmed returns a new confirmed reservation of the room, with a key of its
// own.
func confirmed(t *testing.T, room domain.RoomID, period domain.Period) (domain.Reservation, app.IdempotencyKey) {
	t.Helper()
	id := domain.ReservationID(newUUID(t))
	r := domain.Restore(id, room, period, 4, owner, domain.StatusConfirmed)
	return r, app.IdempotencyKey{Key: "key-" + id.String(), Fingerprint: "fp-" + id.String(), Reservation: id}
}

// bookedEvents returns the events of the booking of r at at.
func bookedEvents(r domain.Reservation) []domain.Event {
	return []domain.Event{domain.ReservationConfirmed{
		Reservation: r.ID(), Room: r.Room(), Period: r.Period(), Attendees: r.Attendees(),
		Organizer: r.Organizer().Email(), OccurredAt: at,
	}}
}

// book stores a new reservation with its key and the events of its booking,
// as the use case does, and returns its version.
func book(ctx context.Context, st app.Stores, r domain.Reservation, events []domain.Event, key app.IdempotencyKey) (app.Version, error) {
	version, err := st.Reservations.Add(ctx, r, at)
	if err != nil {
		return 0, err
	}
	if err := st.Keys.Add(ctx, key, at); err != nil {
		return 0, err
	}
	return version, publish(ctx, st, events, version)
}

// change stores the changed reservation, which the function read at version
// read, and the events of the change, as the use cases do, and returns the
// new version.
func change(ctx context.Context, st app.Stores, r domain.Reservation, events []domain.Event, read app.Version) (app.Version, error) {
	version, err := st.Reservations.Update(ctx, r, read, at)
	if err != nil {
		return 0, err
	}
	return version, publish(ctx, st, events, version)
}

// publish stores the integration events of the domain events of a change,
// which brought the reservation to version, as the use cases do: through the
// mapping of the service.
func publish(ctx context.Context, st app.Stores, events []domain.Event, version app.Version) error {
	envelopes, err := eventadapter.NewMapping().Envelopes(events, version)
	if err != nil {
		return err
	}
	return st.Events.Add(ctx, envelopes, at)
}

// run runs fn in one transaction, and returns what fn returned in the run
// that committed.
func run[T any](ctx context.Context, store *postgres.Transactions, fn func(app.Stores) (T, error)) (T, error) {
	var result T
	err := store.Run(ctx, func(st app.Stores) error {
		var err error
		result, err = fn(st)
		return err
	})
	return result, err
}

// add books a new confirmed reservation of the room, with a key of its own.
func add(t *testing.T, store *postgres.Transactions, room domain.RoomID, period domain.Period) domain.Reservation {
	t.Helper()
	r, key := confirmed(t, room, period)
	_, err := run(t.Context(), store, func(st app.Stores) (app.Version, error) {
		return book(t.Context(), st, r, bookedEvents(r), key)
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// get reads the reservation with the id, through ReadStale.
func get(ctx context.Context, store *postgres.Transactions, id domain.ReservationID) (app.Versioned, error) {
	var v app.Versioned
	err := store.ReadStale(ctx, func(st app.ReadStores) error {
		var err error
		v, err = st.Reservations.Get(ctx, id)
		return err
	})
	return v, err
}

// findKey reads the idempotency key.
func findKey(ctx context.Context, store *postgres.Transactions, key string) (app.IdempotencyKey, error) {
	return run(ctx, store, func(st app.Stores) (app.IdempotencyKey, error) {
		return st.Keys.Find(ctx, key)
	})
}

// storedEvent is a row of the outbox.
type storedEvent struct {
	event.Envelope
	createdAt time.Time
	published bool
}

// storedEvents returns the events about the reservation that the outbox
// holds, the oldest first. Each one is a valid envelope that matches its
// contract, under the id, the type, the subject, and the sequence of its row.
func storedEvents(t *testing.T, pool *pgxpool.Pool, id domain.ReservationID) []storedEvent {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT id, event_type, subject, sequence, payload, created_at, published_at IS NOT NULL
		FROM outbox WHERE payload ->> 'subject' = $1 ORDER BY id`, id.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var events []storedEvent
	for rows.Next() {
		var (
			rowID     uuid.UUID
			eventType string
			subject   *string
			sequence  *int64
			payload   []byte
			stored    storedEvent
		)
		if err := rows.Scan(&rowID, &eventType, &subject, &sequence, &payload, &stored.createdAt, &stored.published); err != nil {
			t.Fatal(err)
		}
		if stored.Envelope, err = event.Parse(payload); err != nil {
			t.Fatalf("the outbox holds an event that does not parse: %v\n%s", err, payload)
		}
		eventtest.AssertMatchesContract(t, stored.Envelope)
		if stored.ID != rowID || stored.Type != eventType {
			t.Errorf("the row %s of type %s holds the event %s of type %s", rowID, eventType, stored.ID, stored.Type)
		}
		// The relay orders the events of a reservation by these columns.
		if subject == nil || *subject != stored.Subject || sequence == nil || event.Sequence(*sequence) != stored.Sequence {
			t.Errorf("the row %s has the subject %v and the sequence %v, want %q and %q, those of its event",
				rowID, deref(subject), deref(sequence), stored.Subject, stored.Sequence)
		}
		events = append(events, stored)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return events
}

// deref returns what p points to, or nil.
func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

// wantEventTypes fails the test unless the outbox holds events of these
// types about the reservation, in this order, none of them published yet,
// and returns them.
func wantEventTypes(t *testing.T, pool *pgxpool.Pool, id domain.ReservationID, types ...string) []storedEvent {
	t.Helper()
	events := storedEvents(t, pool, id)
	got := make([]string, 0, len(events))
	for _, e := range events {
		got = append(got, e.Type)
		if e.published {
			t.Errorf("the event %s is published already", e.ID)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(types) {
		t.Errorf("the outbox holds the events %v about the reservation %s, want %v", got, id, types)
	}
	return events
}

// The types of the events of Reservation.
const (
	typeConfirmed   = "reservation.ReservationConfirmed.v1"
	typeRescheduled = "reservation.ReservationRescheduled.v1"
	typeCancelled   = "reservation.ReservationCancelled.v1"
)

func TestStoreKeepsReservations(t *testing.T) {
	t.Parallel()
	store, room, _ := newStore(t)
	ctx := t.Context()

	r, key := confirmed(t, room, hours(10, 11))
	version, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return book(ctx, st, r, bookedEvents(r), key)
	})
	if err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Errorf("a new reservation is at version %d, want 1", version)
	}
	got, err := get(ctx, store, r.ID())
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Reservation.ID() != r.ID() || got.Reservation.Room() != room ||
		!got.Reservation.Period().Start.Equal(r.Period().Start) || !got.Reservation.Period().End.Equal(r.Period().End) ||
		got.Reservation.Attendees() != 4 || got.Reservation.Organizer() != owner ||
		got.Reservation.Status() != domain.StatusConfirmed {
		t.Errorf("got %+v, want the stored reservation %+v at version 1", got, r)
	}
	stored, err := findKey(ctx, store, key.Key)
	if err != nil {
		t.Fatal(err)
	}
	if stored != key {
		t.Errorf("got the key %+v, want %+v", stored, key)
	}
	if _, err := findKey(ctx, store, "no-such-key-"+r.ID().String()); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v for a key that does not exist, want app.ErrNotFound", err)
	}
	if _, err := get(ctx, store, domain.ReservationID(newUUID(t))); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v for a reservation that does not exist, want app.ErrNotFound", err)
	}

	// A change names the version that the function read, and counts. A row at
	// another version changed since the function read it: the store reports
	// the conflict of the platform, after which Run runs the function again.
	cancelled, events, err := got.Reservation.Cancel(at)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Run(ctx, func(st app.Stores) error {
		if _, err := st.Reservations.Update(ctx, cancelled, 2, at); !errors.Is(err, platformpostgres.ErrConflict) {
			t.Errorf("got %v for a change of version 2, want platformpostgres.ErrConflict", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A function that meets the conflict on every run gives up.
	runs := 0
	err = store.Run(ctx, func(st app.Stores) error {
		runs++
		_, err := st.Reservations.Update(ctx, cancelled, 2, at)
		return err
	})
	if !errors.Is(err, app.ErrTooManyConflicts) || !errors.Is(err, platformpostgres.ErrConflict) || runs != 3 {
		t.Errorf("got %v after %d runs, want app.ErrTooManyConflicts after 3 runs", err, runs)
	}
	version, err = run(ctx, store, func(st app.Stores) (app.Version, error) {
		return change(ctx, st, cancelled, events, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if version != 2 {
		t.Errorf("the change led to version %d, want 2", version)
	}
	if got, _ := get(ctx, store, r.ID()); got.Version != 2 || got.Reservation.Status() != domain.StatusCancelled {
		t.Errorf("got %+v, want the cancelled reservation at version 2", got)
	}
}

// The events of a change are stored with it, in its transaction, and wait in
// the outbox for the relay. A change that the store refuses stores none.
func TestStoreKeepsTheEventsOfEachChange(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx := t.Context()

	r := add(t, store, room, hours(10, 11))
	booked := wantEventTypes(t, pool, r.ID(), typeConfirmed)
	if len(booked) == 1 && (!booked[0].createdAt.Equal(at) || !booked[0].Time.Equal(at)) {
		t.Errorf("the event of the booking was created at %s and happened at %s, want both at %s", booked[0].createdAt, booked[0].Time, at)
	}

	// A rescheduling is an event of its own, with the new terms.
	room8 := domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}}
	moved, events, err := r.Reschedule(room8, hours(12, 13), 6, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, moved, events, 1) }); err != nil {
		t.Fatal(err)
	}
	cancelled, events, err := moved.Cancel(at)
	if err != nil {
		t.Fatal(err)
	}
	// A change of a version that is gone stores no event.
	_, err = run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, cancelled, events, 1) })
	if !errors.Is(err, app.ErrTooManyConflicts) {
		t.Errorf("got %v for a change of version 1, want app.ErrTooManyConflicts", err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, cancelled, events, 2) }); err != nil {
		t.Fatal(err)
	}
	stored := wantEventTypes(t, pool, r.ID(), typeConfirmed, typeRescheduled, typeCancelled)
	// Each event carries the version that its change gave the reservation,
	// and reports a fact of its own.
	facts := map[uuid.UUID]bool{}
	for i, e := range stored {
		if want := event.Sequence(int64(i + 1)); e.Sequence != want {
			t.Errorf("the event %d of the reservation has the sequence %q, want %q, its version after the change", i+1, e.Sequence, want)
		}
		if facts[e.FactID] || e.FactID == e.ID {
			t.Errorf("the event %d of the reservation has the fact id %s, want one of its own", i+1, e.FactID)
		}
		facts[e.FactID] = true
	}
	if len(stored) == 3 {
		var data struct {
			StartsAt  time.Time `json:"startsAt"`
			Attendees int32     `json:"attendees"`
		}
		if err := json.Unmarshal(stored[1].Data, &data); err != nil {
			t.Fatal(err)
		}
		if !data.StartsAt.Equal(hours(12, 13).Start) || data.Attendees != 6 {
			t.Errorf("the rescheduling published %s, want the new period and attendees", stored[1].Data)
		}
	}

	// An envelope that is not valid fails the change, which stores nothing.
	other, otherKey := confirmed(t, room, hours(15, 16))
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		version, err := st.Reservations.Add(ctx, other, at)
		if err != nil {
			return 0, err
		}
		return version, st.Events.Add(ctx, []event.Envelope{{Type: typeConfirmed}}, at)
	}); err == nil {
		t.Error("the store added a reservation with an envelope that is not valid")
	}
	if _, err := get(ctx, store, other.ID()); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v, want no reservation", err)
	}

	// A domain event that the mapping has no case for fails the change,
	// which stores nothing: neither the reservation, nor its key.
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return book(ctx, st, other, []domain.Event{nil}, otherKey)
	}); err == nil {
		t.Error("the store added a reservation with an event that has no integration event")
	}
	if _, err := get(ctx, store, other.ID()); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v, want no reservation", err)
	}
	if _, err := findKey(ctx, store, otherKey.Key); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v, want no idempotency key", err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return change(ctx, st, cancelled, []domain.Event{nil}, 3)
	}); err == nil {
		t.Error("the store changed a reservation with an event that has no integration event")
	}
	if got, _ := get(ctx, store, r.ID()); got.Version != 3 {
		t.Errorf("the reservation is at version %d, want 3: the failed change changed it", got.Version)
	}
}

func TestStoreRefusesOverlaps(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx := t.Context()
	first := add(t, store, room, hours(10, 12))

	overlapping, key := confirmed(t, room, hours(11, 13))
	_, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return book(ctx, st, overlapping, bookedEvents(overlapping), key)
	})
	if !errors.Is(err, app.ErrOverlap) {
		t.Errorf("got %v, want app.ErrOverlap", err)
	}
	// The transaction stored nothing: neither the reservation, nor its key,
	// nor its event.
	if _, err := get(ctx, store, overlapping.ID()); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v, want no reservation", err)
	}
	if _, err := findKey(ctx, store, key.Key); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v, want no idempotency key", err)
	}
	wantEventTypes(t, pool, overlapping.ID())
	// One may end when the next starts.
	add(t, store, room, hours(12, 13))
	add(t, store, room, hours(9, 10))

	// The use case asks first; the database answers the same.
	overlaps := func(except domain.ReservationID) (bool, error) {
		return run(ctx, store, func(st app.Stores) (bool, error) {
			return st.Reservations.Overlaps(ctx, room, hours(11, 12), except)
		})
	}
	if got, err := overlaps(domain.ReservationID{}); err != nil || !got {
		t.Errorf("got %v, %v, want an overlap from 11:00 to 12:00", got, err)
	}
	if got, err := overlaps(first.ID()); err != nil || got {
		t.Errorf("got %v, %v, want no overlap when the reservation itself is left out", got, err)
	}

	// A move onto another reservation is refused too.
	moved, events, err := first.Reschedule(domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}}, hours(10, 13), 4, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, moved, events, 1) }); !errors.Is(err, app.ErrOverlap) {
		t.Errorf("got %v, want app.ErrOverlap", err)
	}
	// The refused move stored no event: the booking is the only one.
	wantEventTypes(t, pool, first.ID(), typeConfirmed)

	// A cancelled reservation holds nothing.
	cancelled, events, err := first.Cancel(at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, cancelled, events, 1) }); err != nil {
		t.Fatal(err)
	}
	add(t, store, room, hours(10, 12))
}

func TestStoreRefusesATakenKey(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx := t.Context()
	_, key := confirmed(t, room, hours(10, 11))
	first, _ := confirmed(t, room, hours(10, 11))
	key.Reservation = first.ID()
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return book(ctx, st, first, bookedEvents(first), key)
	}); err != nil {
		t.Fatal(err)
	}
	second, _ := confirmed(t, room, hours(14, 15))
	key.Reservation = second.ID()
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return book(ctx, st, second, bookedEvents(second), key)
	}); !errors.Is(err, app.ErrKeyTaken) {
		t.Errorf("got %v, want app.ErrKeyTaken", err)
	}
	if _, err := get(ctx, store, second.ID()); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("got %v, want no reservation: the key and the reservation are stored together or not at all", err)
	}
	wantEventTypes(t, pool, second.ID())
}

func TestStoreListsInPages(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx := t.Context()
	for _, h := range [][2]int{{15, 16}, {9, 10}, {12, 13}, {10, 11}} {
		add(t, store, room, hours(h[0], h[1]))
	}
	other := domain.RoomID(newUUID(t))
	deleteRoom(t, pool, other)
	add(t, store, other, hours(10, 11))

	list := func(q app.ListQuery) string {
		t.Helper()
		var starts []int
		for {
			var page []domain.Reservation
			err := store.ReadStale(ctx, func(st app.ReadStores) error {
				var err error
				page, err = st.Reservations.List(ctx, q)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range page {
				starts = append(starts, r.Period().Start.UTC().Hour())
			}
			if len(page) < q.Limit {
				return fmt.Sprint(starts)
			}
			last := page[len(page)-1]
			q.AfterStart, q.AfterID = last.Period().Start, last.ID()
		}
	}
	from, to := hours(10, 15).Start, hours(10, 15).End
	if got := list(app.ListQuery{Room: &room, Limit: 2}); got != "[9 10 12 15]" {
		t.Errorf("got the starts %s, want [9 10 12 15]", got)
	}
	// The reservation from 9:00 ends when the window starts, and the one
	// from 15:00 starts when it ends.
	if got := list(app.ListQuery{Room: &room, From: &from, To: &to, Limit: 1}); got != "[10 12]" {
		t.Errorf("got the starts %s, want [10 12]", got)
	}
}

// A reservation from before people signed in to book has the address of its
// organizer alone, as the column organizer_id is null: the store reads it
// with an organizer without an id, in Get and in List, and writes such an
// organizer back as null. A reservation of a person keeps the id.
func TestAReservationWithoutTheIdOfItsOrganizer(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx := t.Context()
	var id uuid.UUID
	// The row as the code before the column wrote it.
	err := pool.QueryRow(ctx, `INSERT INTO reservations (room_id, starts_at, ends_at, attendees, organizer_email, status, created_at, updated_at)
		VALUES ($1, $2, $3, 4, 'before@example.com', 'confirmed', now(), now()) RETURNING id`,
		uuid.UUID(room), hours(10, 11).Start, hours(10, 11).End).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	before := domain.RestoreOrganizer("", "before@example.com")
	got, err := get(ctx, store, domain.ReservationID(id))
	if err != nil {
		t.Fatal(err)
	}
	if got.Reservation.Organizer() != before {
		t.Errorf("got the organizer %+v, want %+v", got.Reservation.Organizer(), before)
	}
	var page []domain.Reservation
	err = store.ReadStale(ctx, func(st app.ReadStores) error {
		var err error
		page, err = st.Reservations.List(ctx, app.ListQuery{Room: &room, Limit: 10})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].Organizer() != before {
		t.Errorf("got the page %+v, want the reservation with the organizer %+v", page, before)
	}

	// A change keeps the columns of the organizer as they are.
	cancelled, _, err := got.Reservation.Cancel(at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return st.Reservations.Update(ctx, cancelled, got.Version, at)
	}); err != nil {
		t.Fatal(err)
	}
	// The store writes an organizer without an id as null, and the id of a
	// person as it is.
	r, key := confirmed(t, room, hours(12, 13))
	r = domain.Restore(r.ID(), room, r.Period(), r.Attendees(), before, domain.StatusConfirmed)
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) {
		return book(ctx, st, r, bookedEvents(r), key)
	}); err != nil {
		t.Fatal(err)
	}
	mine := add(t, store, room, hours(14, 15))
	for _, tt := range []struct {
		id   uuid.UUID
		want *string
	}{
		{id, nil},
		{uuid.UUID(r.ID()), nil},
		{uuid.UUID(mine.ID()), new("it-organizer")},
	} {
		var stored *string
		var email string
		if err := pool.QueryRow(ctx, "SELECT organizer_id, organizer_email FROM reservations WHERE id = $1", tt.id).Scan(&stored, &email); err != nil {
			t.Fatal(err)
		}
		if (stored == nil) != (tt.want == nil) || (stored != nil && *stored != *tt.want) || email == "" {
			t.Errorf("the row %s holds the organizer %v with the address %q, want %v", tt.id, stored, email, tt.want)
		}
	}
}

// Two requests book the same slot at the same moment. The checks of the use
// case cannot see each other's rows, so the exclusion constraint decides:
// exactly one of them succeeds.
func TestConcurrentBookingsOfOneSlot(t *testing.T) {
	t.Parallel()
	store, room, _ := newStore(t)
	const requests = 2
	errs := make([]error, requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range requests {
		r, key := confirmed(t, room, hours(10, 11))
		wg.Go(func() {
			<-start
			_, errs[i] = run(t.Context(), store, func(st app.Stores) (app.Version, error) {
				return book(t.Context(), st, r, bookedEvents(r), key)
			})
		})
	}
	close(start)
	wg.Wait()
	succeeded, refused := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, app.ErrOverlap):
			refused++
		default:
			t.Errorf("got the error %v, want success or app.ErrOverlap", err)
		}
	}
	t.Logf("%d concurrent bookings of one slot: %d succeeded, %d refused as overlapping", requests, succeeded, refused)
	if succeeded != 1 || refused != requests-1 {
		t.Errorf("%d succeeded and %d were refused, want exactly 1 success", succeeded, refused)
	}
}

// The same race through the use case: many clients book overlapping periods
// of one room at once, and exactly one gets the room. The others get the
// business error, whether the check of the use case or the constraint of the
// database stopped them.
func TestConcurrentBookingsThroughTheUseCase(t *testing.T) {
	t.Parallel()
	store, room, _ := newStore(t)
	rooms := apptest.NewRooms(domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}})
	ids := app.IDGeneratorFunc(func() (domain.ReservationID, error) {
		id, err := uuid.NewV7()
		return domain.ReservationID(id), err
	})
	uc := app.New(store, eventadapter.NewMapping(), rooms, apptest.NewClock(at.Add(-24*time.Hour)), ids)

	const requests = 8
	errs := make([]error, requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range requests {
		in := app.BookRoomInput{
			Actor:          organizer,
			IdempotencyKey: fmt.Sprintf("race-%s-%d", room, i),
			Room:           room,
			Period:         hours(10+i%2, 12),
			Attendees:      2,
		}
		wg.Go(func() {
			<-start
			_, errs[i] = uc.BookRoom(t.Context(), in)
		})
	}
	close(start)
	wg.Wait()
	succeeded := 0
	for _, err := range errs {
		var business *app.Error
		switch {
		case err == nil:
			succeeded++
		case errors.As(err, &business) && business.Kind == app.KindRoomAlreadyBooked:
		default:
			t.Errorf("got the error %v, want success or the business error KindRoomAlreadyBooked", err)
		}
	}
	t.Logf("%d concurrent bookings through the use case: %d succeeded", requests, succeeded)
	if succeeded != 1 {
		t.Errorf("%d bookings succeeded, want exactly 1", succeeded)
	}
}

// meeting lets two functions wait for each other at one point of their first
// run.
type meeting struct {
	arrived chan struct{}
	all     chan struct{}
	once    sync.Once
}

func newMeeting() *meeting {
	return &meeting{arrived: make(chan struct{}, 2), all: make(chan struct{})}
}

// meet returns when both functions have come to it, or when ctx ends.
func (m *meeting) meet(ctx context.Context) error {
	m.arrived <- struct{}{}
	if len(m.arrived) == 2 {
		m.once.Do(func() { close(m.all) })
	}
	select {
	case <-m.all:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("the other function did not come: %w", ctx.Err())
	}
}

// Two changes of one reservation meet: each function reads the reservation
// at version 1 before either writes, and neither carries a version that a
// client read. The second write finds the reservation at version 2, the
// function runs again from its read, and both changes are stored, one after
// the other.
func TestTwoChangesWithoutTheVersionOfAClient(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	r := add(t, store, room, hours(10, 11))
	room8 := domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}}
	m := newMeeting()
	var runs atomic.Int32
	attend := func(attendees int32) func() error {
		first := true
		return func() error {
			return store.Run(ctx, func(st app.Stores) error {
				runs.Add(1)
				current, err := st.Reservations.Get(ctx, r.ID())
				if err != nil {
					return err
				}
				if first {
					first = false
					if err := m.meet(ctx); err != nil {
						return err
					}
				}
				changed, events, err := current.Reservation.Reschedule(room8, current.Reservation.Period(), attendees, at)
				if err != nil {
					return err
				}
				_, err = change(ctx, st, changed, events, current.Version)
				return err
			})
		}
	}
	var errs [2]error
	var wg sync.WaitGroup
	wg.Go(func() { errs[0] = attend(5)() })
	wg.Go(func() { errs[1] = attend(6)() })
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("got %v, want both changes to succeed", errs)
	}
	if n := runs.Load(); n != 3 {
		t.Errorf("the functions ran %d times, want 3: the one that wrote second ran again", n)
	}
	got, err := get(ctx, store, r.ID())
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 3 {
		t.Errorf("the reservation is at version %d, want 3: both changes are stored", got.Version)
	}
	stored := wantEventTypes(t, pool, r.ID(), typeConfirmed, typeRescheduled, typeRescheduled)
	for i, e := range stored {
		if want := event.Sequence(int64(i + 1)); e.Sequence != want {
			t.Errorf("the event %d has the sequence %q, want %q", i+1, e.Sequence, want)
		}
	}
}

// meetingBeforeUpdate makes the functions of a use case wait for those of
// another at the first write of their first run.
type meetingBeforeUpdate struct {
	app.Transactions
	meeting *meeting
	runs    atomic.Int32
	once    sync.Once
}

func (t *meetingBeforeUpdate) Run(ctx context.Context, fn func(app.Stores) error) error {
	return t.Transactions.Run(ctx, func(st app.Stores) error {
		t.runs.Add(1)
		st.Reservations = waitingReservations{ReservationStore: st.Reservations, t: t}
		return fn(st)
	})
}

type waitingReservations struct {
	app.ReservationStore
	t *meetingBeforeUpdate
}

func (s waitingReservations) Update(ctx context.Context, r domain.Reservation, read app.Version, at time.Time) (app.Version, error) {
	var err error
	s.t.once.Do(func() { err = s.t.meeting.meet(ctx) })
	if err != nil {
		return 0, err
	}
	return s.ReservationStore.Update(ctx, r, read, at)
}

// Two clients change one reservation at the same moment, each with the
// version 1 that it read: a rescheduling and a cancellation. Both functions
// read the reservation before either writes. One change is stored; the
// function of the other runs again, finds the reservation at version 2, and
// refuses the change with the business error of a stale version. Nothing of
// its first run is stored.
func TestTwoChangesOfTheSameVersion(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	r := add(t, store, room, hours(10, 11))
	rooms := apptest.NewRooms(domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}})
	clock := apptest.NewClock(at.Add(-24 * time.Hour))
	m := newMeeting()
	rescheduling := &meetingBeforeUpdate{Transactions: store, meeting: m}
	cancellation := &meetingBeforeUpdate{Transactions: store, meeting: m}

	attendees := int32(6)
	var errs [2]error
	var wg sync.WaitGroup
	wg.Go(func() {
		_, errs[0] = app.New(rescheduling, eventadapter.NewMapping(), rooms, clock, &apptest.IDs{}).RescheduleReservation(ctx,
			app.RescheduleReservationInput{Actor: organizer, Reservation: r.ID(), Read: 1, Attendees: &attendees})
	})
	wg.Go(func() {
		_, errs[1] = app.New(cancellation, eventadapter.NewMapping(), rooms, clock, &apptest.IDs{}).CancelReservation(ctx,
			app.CancelReservationInput{Actor: organizer, Reservation: r.ID(), Read: 1})
	})
	wg.Wait()

	refused := -1
	for i, err := range errs {
		var business *app.Error
		switch {
		case err == nil:
		case errors.As(err, &business) && business.Kind == app.KindVersionMismatch:
			refused = i
		default:
			t.Fatalf("got the error %v, want success or the business error KindVersionMismatch", err)
		}
	}
	if refused < 0 || errs[1-refused] != nil {
		t.Fatalf("got %v, want one change stored and the other refused", errs)
	}
	got, err := get(ctx, store, r.ID())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{typeConfirmed, typeRescheduled}
	if refused == 0 {
		// The cancellation was stored, and the rescheduling refused.
		want[1] = typeCancelled
		if got.Reservation.Status() != domain.StatusCancelled || got.Reservation.Attendees() != 4 {
			t.Errorf("got %+v, want the reservation cancelled, with its 4 attendees", got)
		}
	} else if got.Reservation.Status() != domain.StatusConfirmed || got.Reservation.Attendees() != 6 {
		t.Errorf("got %+v, want the reservation confirmed, with 6 attendees", got)
	}
	if got.Version != 2 {
		t.Errorf("the reservation is at version %d, want 2: one change is stored", got.Version)
	}
	wantEventTypes(t, pool, r.ID(), want...)
	// The rescheduling reads the reservation once before it asks Facility.
	if n := rescheduling.runs.Load() + cancellation.runs.Load(); n != 4 {
		t.Errorf("the use cases ran %d functions, want 4: the first read of the rescheduling, a run of each change, and a second run of the refused one", n)
	}
}

// The constraints of the schema reject what the use cases would never send.
func TestReservationConstraints(t *testing.T) {
	t.Parallel()
	_, room, pool := newStore(t)
	insert := `INSERT INTO reservations (room_id, starts_at, ends_at, attendees, organizer_email, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'organizer@example.com', $5, now(), now())`
	tests := []struct {
		name       string
		start, end time.Time
		attendees  int32
		status     string
	}{
		{"ends before it starts", hours(11, 10).Start, hours(11, 10).End, 4, "confirmed"},
		{"ends when it starts", hours(10, 10).Start, hours(10, 10).End, 4, "confirmed"},
		{"nobody attends", hours(10, 11).Start, hours(10, 11).End, 0, "confirmed"},
		{"an unknown status", hours(10, 11).Start, hours(10, 11).End, 4, "pending"},
	}
	for _, tt := range tests {
		if _, err := pool.Exec(t.Context(), insert, uuid.UUID(room), tt.start, tt.end, tt.attendees, tt.status); err == nil {
			t.Errorf("%s: the database accepted the row", tt.name)
		}
	}
}

// The runtime role works with the rows of its own schema, and with nothing
// else (TPL-0005, TPL-0009).
func TestRuntimeRolePrivileges(t *testing.T) {
	t.Parallel()
	pool := postgrestest.Open(t, "reservation")
	denied := map[string]string{
		"read the rooms of Facility":          "SELECT 1 FROM facility.rooms",
		"create a table in its schema":        "CREATE TABLE reservation.intruder (id integer)",
		"change a table":                      "ALTER TABLE reservations ADD COLUMN intruder integer",
		"drop a table":                        "DROP TABLE idempotency_keys",
		"empty a table":                       "TRUNCATE reservations",
		"empty the outbox":                    "TRUNCATE outbox",
		"create a table in the public schema": "CREATE TABLE public.intruder (id integer)",
	}
	for what, statement := range denied {
		if _, err := pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("the runtime role of Reservation could %s", what)
		}
	}
}
