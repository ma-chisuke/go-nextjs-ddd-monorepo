//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// retiredAt is when Facility retired the room in these tests: 12:00 UTC on
// the day of at, when the reservations of hours begin and end.
var retiredAt = hours(12, 13).Start

// process is the actor of the consumer of Reservation.
var process = domain.ProcessActor("reservation")

// newRetirement returns the input of RetireRoom for the retirement of the
// room at retiredAt, under a new fact, whose row of the inbox, and the record
// of the room, are deleted when the test ends.
func newRetirement(t *testing.T, pool *pgxpool.Pool, room domain.RoomID) app.RetireRoomInput {
	t.Helper()
	fact := event.Fact{ID: newUUID(t), EventID: newUUID(t), EventType: "facility.RoomRetired.v1"}
	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := pool.Exec(ctx, "DELETE FROM inbox WHERE fact_id = $1", fact.ID); err != nil {
			t.Errorf("cannot delete the fact of the test: %v", err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM retired_rooms WHERE room_id = $1", uuid.UUID(room)); err != nil {
			t.Errorf("cannot delete the retirement of the test: %v", err)
		}
	})
	return app.RetireRoomInput{Actor: process, Fact: fact, Room: room, RetiredAt: retiredAt}
}

// retirementsOver returns the use case over the store and the mapping, at a
// clock a day after at: the consumer learns of the retirement after the
// reservations ended.
func retirementsOver(store *postgres.Transactions, mapping app.EventMapping) *app.Retirements {
	return app.NewRetirements(store, mapping, apptest.NewClock(at.Add(24*time.Hour)))
}

// recorded returns what the database holds of the retirement: when the room
// was retired, or the zero time, and whether the inbox holds the fact.
func recorded(t *testing.T, pool *pgxpool.Pool, in app.RetireRoomInput) (time.Time, bool) {
	t.Helper()
	var retired time.Time
	err := pool.QueryRow(t.Context(), "SELECT retired_at FROM retired_rooms WHERE room_id = $1", uuid.UUID(in.Room)).Scan(&retired)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	var facts int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM inbox WHERE fact_id = $1", in.Fact.ID).Scan(&facts); err != nil {
		t.Fatal(err)
	}
	return retired, facts == 1
}

// wantStatus fails the test unless the reservation has the status and the
// version.
func wantStatus(t *testing.T, store *postgres.Transactions, r domain.Reservation, status domain.Status, version app.Version) {
	t.Helper()
	got, err := get(t.Context(), store, r.ID())
	if err != nil || got.Reservation.Status() != status || got.Version != version {
		t.Errorf("the reservation of %v is %+v (%v), want it %s at version %d", r.Period(), got, err, status, version)
	}
}

// The retirement cancels, in one transaction with the record of the room and
// of the fact, each confirmed reservation of the room that ends after the
// retirement, the one that ended just after it included, and stores one
// event for each, which matches its contract and names the reason. A
// reservation that ended by the retirement, exactly at it included, stays,
// as do a cancelled one and one of another room. A second delivery of the
// fact changes nothing, and stores no event.
func TestRetireRoomInTheDatabase(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	before := add(t, store, room, hours(10, 11))
	atRetirement := add(t, store, room, hours(11, 12))
	across := add(t, store, room, domain.Period{Start: retiredAt, End: retiredAt.Add(15 * time.Minute)})
	later := add(t, store, room, hours(14, 15))
	cancelled := add(t, store, room, hours(16, 17))
	_, err := run(t.Context(), store, func(st app.Stores) (app.Version, error) {
		v, err := st.Reservations.Get(t.Context(), cancelled.ID())
		if err != nil {
			return 0, err
		}
		gone, events, err := v.Reservation.Cancel(at)
		if err != nil {
			return 0, err
		}
		return change(t.Context(), st, gone, events, v.Version)
	})
	if err != nil {
		t.Fatal(err)
	}
	other := domain.RoomID(newUUID(t))
	deleteRoom(t, pool, other)
	elsewhere := add(t, store, other, hours(14, 15))

	in := newRetirement(t, pool, room)
	retirements := retirementsOver(store, eventadapter.NewMapping())
	done, err := retirements.RetireRoom(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !done.Handled || fmt.Sprint(done.Cancelled) != fmt.Sprint([]domain.ReservationID{across.ID(), later.ID()}) {
		t.Errorf("got %+v, want the fact handled, and the reservations from 12:00 and 14:00 cancelled", done)
	}
	wantStatus(t, store, before, domain.StatusConfirmed, 1)
	wantStatus(t, store, atRetirement, domain.StatusConfirmed, 1)
	wantStatus(t, store, across, domain.StatusCancelled, 2)
	wantStatus(t, store, later, domain.StatusCancelled, 2)
	wantStatus(t, store, cancelled, domain.StatusCancelled, 2)
	wantStatus(t, store, elsewhere, domain.StatusConfirmed, 1)
	for _, r := range []domain.Reservation{across, later} {
		events := wantEventTypes(t, pool, r.ID(), typeConfirmed, typeCancelled)
		if len(events) == 2 && (events[1].Sequence != event.Sequence(2) ||
			!jsonHas(t, events[1].Data, "reason", "room-retired")) {
			t.Errorf("the cancellation of %v is %+v, want sequence 2 and the reason room-retired", r.Period(), events[1])
		}
	}
	wantEventTypes(t, pool, before.ID(), typeConfirmed)
	wantEventTypes(t, pool, cancelled.ID(), typeConfirmed, typeCancelled)
	if events := storedEvents(t, pool, cancelled.ID()); len(events) == 2 && !jsonHas(t, events[1].Data, "reason", "requested") {
		t.Errorf("the cancellation that the organizer asked for has the data %s, want the reason requested", events[1].Data)
	}
	if retired, fact := recorded(t, pool, in); !retired.Equal(retiredAt) || !fact {
		t.Errorf("the database holds the retirement at %v and the fact %v, want %v and the fact", retired, fact, retiredAt)
	}

	// The event comes again.
	again, err := retirements.RetireRoom(t.Context(), in)
	if err != nil || again.Handled || again.Cancelled != nil {
		t.Errorf("got %+v and %v for the second delivery, want the fact handled before", again, err)
	}
	wantEventTypes(t, pool, later.ID(), typeConfirmed, typeCancelled)
}

// jsonHas reports whether the JSON object data has the string value at key.
func jsonHas(t *testing.T, data []byte, key, value string) bool {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields[key] == value
}

// Two deliveries of one fact at the same moment have one effect: one handles
// the fact, and the other waits for it and finds the fact handled. Each
// reservation has one cancellation.
func TestTwoDeliveriesOfARetirementAtOnce(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	reservations := []domain.Reservation{add(t, store, room, hours(14, 15)), add(t, store, room, hours(15, 16))}
	in := newRetirement(t, pool, room)
	retirements := retirementsOver(store, eventadapter.NewMapping())
	const deliveries = 2
	results := make([]app.RoomRetirement, deliveries)
	errs := make([]error, deliveries)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range deliveries {
		wg.Go(func() {
			<-start
			results[i], errs[i] = retirements.RetireRoom(t.Context(), in)
		})
	}
	close(start)
	wg.Wait()
	handled := 0
	for i := range deliveries {
		if errs[i] != nil {
			t.Errorf("delivery %d failed: %v", i, errs[i])
		}
		if results[i].Handled {
			handled++
		}
	}
	if handled != 1 {
		t.Errorf("%d deliveries handled the fact, want 1: %+v", handled, results)
	}
	for _, r := range reservations {
		wantEventTypes(t, pool, r.ID(), typeConfirmed, typeCancelled)
	}
}

// failingAt is a mapping that fails at its nth call.
type failingAt struct {
	app.EventMapping
	mu  sync.Mutex
	n   int
	err error
}

func (m *failingAt) Envelopes(events []domain.Event, version app.Version) ([]event.Envelope, error) {
	m.mu.Lock()
	m.n--
	failed := m.n == 0
	m.mu.Unlock()
	if failed {
		return nil, m.err
	}
	return m.EventMapping.Envelopes(events, version)
}

// When the second of three cancellations fails, the database holds nothing
// of the transaction: no record of the room, no cancellation, no event, and
// no fact in the inbox, so the event comes again and does it all.
func TestARetirementThatFailsInTheDatabase(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	reservations := []domain.Reservation{
		add(t, store, room, hours(14, 15)), add(t, store, room, hours(15, 16)), add(t, store, room, hours(16, 17)),
	}
	in := newRetirement(t, pool, room)
	noCase := errors.New("the domain event has no case")
	failing := &failingAt{EventMapping: eventadapter.NewMapping(), n: 2, err: noCase}
	if _, err := retirementsOver(store, failing).RetireRoom(t.Context(), in); !errors.Is(err, noCase) {
		t.Fatalf("got %v, want the failure of the mapping", err)
	}
	for _, r := range reservations {
		wantStatus(t, store, r, domain.StatusConfirmed, 1)
		wantEventTypes(t, pool, r.ID(), typeConfirmed)
	}
	if retired, fact := recorded(t, pool, in); !retired.IsZero() || fact {
		t.Errorf("the database holds the retirement at %v and the fact %v, want neither", retired, fact)
	}
	// The event comes again, and the mapping works this time.
	done, err := retirementsOver(store, eventadapter.NewMapping()).RetireRoom(t.Context(), in)
	if err != nil || !done.Handled || len(done.Cancelled) != len(reservations) {
		t.Errorf("got %+v and %v for the next delivery, want every reservation cancelled", done, err)
	}
}

// askedRooms is a directory of rooms that says on asked when it was asked.
type askedRooms struct {
	app.RoomDirectory
	asked chan<- struct{}
}

func (d askedRooms) Room(ctx context.Context, id domain.RoomID) (domain.Room, error) {
	d.asked <- struct{}{}
	return d.RoomDirectory.Room(ctx, id)
}

// The rule of a retired room holds however the bookings and the retirement
// of the room interleave: once the retirement committed, no confirmed
// reservation of the room ends after it, and no booking stores one later.
// Each round books a new room from many clients at once, each for a slot of
// its own, as Facility answered before the retirement, while the event of
// the retirement is handled. A booking that held the room first is stored,
// and the retirement cancels it; one that comes after the retirement is
// refused with KindRoomRetired. The test fails without the hold of the room
// in a booking (RoomStore.Hold): a booking that read no retirement then
// commits after the retirement selected the reservations of the room.
func TestNoReservationOutlivesTheRetirementOfItsRoom(t *testing.T) {
	t.Parallel()
	const (
		rounds   = 20
		bookings = 12
	)
	ids := app.IDGeneratorFunc(func() (domain.ReservationID, error) {
		id, err := uuid.NewV7()
		return domain.ReservationID(id), err
	})
	store, _, pool := newStore(t)
	stored, refused := 0, 0
	for round := range rounds {
		room := domain.RoomID(newUUID(t))
		deleteRoom(t, pool, room)
		asked := make(chan struct{}, bookings)
		facility := askedRooms{
			RoomDirectory: apptest.NewRooms(domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 45)}}),
			asked:         asked,
		}
		uc := app.New(store, eventadapter.NewMapping(), facility, apptest.NewClock(at.Add(-24*time.Hour)), ids)
		in := newRetirement(t, pool, room)
		in.RetiredAt = at.Add(-24 * time.Hour)
		retirements := app.NewRetirements(store, eventadapter.NewMapping(), apptest.NewClock(at.Add(-24*time.Hour)))

		errs := make([]error, bookings)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range bookings {
			slot := hours(0, 0).Start.Add(time.Duration(i) * time.Hour)
			booking := app.BookRoomInput{
				Actor: organizer, IdempotencyKey: fmt.Sprintf("retire-%s-%d", room, i),
				Room: room, Period: domain.Period{Start: slot, End: slot.Add(45 * time.Minute)}, Attendees: 2,
			}
			wg.Go(func() {
				<-start
				_, errs[i] = uc.BookRoom(t.Context(), booking)
			})
		}
		var retireErr error
		// The retirement starts once half of the bookings have their answer
		// from Facility, so that some of them are in their transactions.
		wg.Go(func() {
			<-start
			for range bookings / 2 {
				<-asked
			}
			_, retireErr = retirements.RetireRoom(t.Context(), in)
		})
		close(start)
		wg.Wait()
		if retireErr != nil {
			t.Fatalf("round %d: the retirement failed: %v", round, retireErr)
		}
		for _, err := range errs {
			var business *domain.Error
			switch {
			case err == nil:
				stored++
			case errors.As(err, &business) && business.Kind == domain.KindRoomRetired:
				refused++
			default:
				t.Errorf("round %d: got the error %v, want a booking or KindRoomRetired", round, err)
			}
		}
		var outliving int
		err := pool.QueryRow(t.Context(),
			"SELECT count(*) FROM reservations WHERE room_id = $1 AND status = 'confirmed' AND ends_at > $2",
			uuid.UUID(room), in.RetiredAt).Scan(&outliving)
		if err != nil {
			t.Fatal(err)
		}
		if outliving != 0 {
			t.Fatalf("round %d: %d confirmed reservations of the retired room end after its retirement", round, outliving)
		}
	}
	t.Logf("%d rounds of %d bookings beside a retirement: %d stored and then cancelled, %d refused", rounds, bookings, stored, refused)
}
