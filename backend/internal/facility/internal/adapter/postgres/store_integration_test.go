//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// at is the instant at which the tests retire rooms.
var at = time.Date(2030, time.June, 3, 9, 0, 0, 0, time.UTC)

// typeRetired is the type of the event of a retirement.
const typeRetired = "facility.RoomRetired.v1"

// staff may register and retire rooms.
var staff = app.PersonActor("it-staff", []string{app.RoleStaff})

// sequence numbers the tests of one run of this package, so that two of them
// never share a prefix.
var sequence atomic.Int64

// env is a test over the real database, connected as the runtime role of
// Facility.
type env struct {
	pool *pgxpool.Pool
	tx   *postgres.Transactions
	// rooms are the use cases over tx, with the mapping of the service, at
	// the instant at.
	rooms *app.Rooms
	// prefix starts the name of every room of the test.
	prefix string
	// marker is the roomId in the data of the rows that the test writes by
	// hand, by which it deletes them.
	marker uuid.UUID
}

// newEnv returns a test over the real database. When the test ends, it
// deletes its rooms, their events, and the rows that it wrote by hand.
func newEnv(t *testing.T) env {
	t.Helper()
	pool := postgrestest.Open(t, "facility")
	e := env{
		pool:   pool,
		tx:     postgres.NewTransactions(platformpostgres.NewDB(pool)),
		prefix: fmt.Sprintf("it-outbox-%d-%d-", time.Now().UnixNano(), sequence.Add(1)),
		marker: newUUID(t),
	}
	e.rooms = app.NewRooms(e.tx, func() time.Time { return at }).WithMapping(eventadapter.NewMapping())
	t.Cleanup(func() {
		ctx := context.Background()
		const events = `DELETE FROM outbox WHERE payload #>> '{data,roomId}' = $1::uuid::text
			OR subject IN (SELECT id::text FROM rooms WHERE name LIKE $2 || '%')`
		if _, err := pool.Exec(ctx, events, e.marker, e.prefix); err != nil {
			t.Errorf("cannot delete the events of the test: %v", err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM rooms WHERE name LIKE $1 || '%'", e.prefix); err != nil {
			t.Errorf("cannot delete the rooms of the test: %v", err)
		}
	})
	return e
}

func newUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// register registers a room of the test.
func (e env) register(t *testing.T, name string) app.Room {
	t.Helper()
	room, err := e.rooms.RegisterRoom(t.Context(), app.RegisterRoomInput{
		Actor: staff, Name: e.prefix + name, Capacity: 8, OpenFrom: 9 * 60, OpenUntil: 18 * 60, TimeZone: "Asia/Tokyo",
	})
	if err != nil {
		t.Fatal(err)
	}
	return room
}

// retire retires a room of the test, which must succeed.
func (e env) retire(t *testing.T, room app.Room) app.Room {
	t.Helper()
	retired, err := e.rooms.RetireRoom(t.Context(), app.RetireRoomInput{Actor: staff, Room: room.ID})
	if err != nil {
		t.Fatal(err)
	}
	return retired
}

// storedEvent is an event as the outbox holds it.
type storedEvent struct {
	event.Envelope
	createdAt time.Time
	published bool
}

// storedEvents returns the events about the room that the outbox holds, in
// the order of their ids. Each must match its contract, and its row the
// envelope that it holds.
func storedEvents(t *testing.T, pool *pgxpool.Pool, room uuid.UUID) []storedEvent {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT id, event_type, subject, sequence, payload, created_at, published_at IS NOT NULL
		FROM outbox WHERE payload ->> 'subject' = $1 ORDER BY id`, room.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var events []storedEvent
	for rows.Next() {
		var (
			rowID     uuid.UUID
			eventType string
			subject   string
			sequence  int64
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
		if stored.ID != rowID || stored.Type != eventType || subject != stored.Subject || event.Sequence(sequence) != stored.Sequence {
			t.Errorf("the row %s of type %s, subject %s, and sequence %d holds the event %+v", rowID, eventType, subject, sequence, stored.Envelope)
		}
		events = append(events, stored)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return events
}

// A retirement stores its event with it: the type and the data of the
// contract, the room as subject, the version of the room after the change as
// sequence, the moment of the retirement, and the trace of the request that
// retired the room (TPL-0013, TPL-0031, TPL-0035).
func TestTheStoreKeepsTheEventOfARetirement(t *testing.T) {
	e := newEnv(t)
	room := e.register(t, "Aoba")
	if got := storedEvents(t, e.pool, room.ID); len(got) != 0 {
		t.Fatalf("the registration stored the events %+v, want none: Facility publishes only retirements", got)
	}
	inRequest, request := telemetrytest.Start(t, "POST /rooms/{roomId}/retirement")
	defer request.End()
	retired, err := e.rooms.RetireRoom(inRequest, app.RetireRoomInput{Actor: staff, Room: room.ID})
	if err != nil {
		t.Fatal(err)
	}

	events := storedEvents(t, e.pool, room.ID)
	if len(events) != 1 {
		t.Fatalf("the outbox holds %d events of the retirement, want 1", len(events))
	}
	got := events[0]
	if got.Type != typeRetired || got.Source != "/contexts/facility" || got.Subject != room.ID.String() ||
		got.Sequence != "0000000000000000002" || !got.Time.Equal(retired.RetiredAt) || got.published || !got.createdAt.Equal(at) {
		t.Errorf("the outbox holds %+v, want %s about the room at version 2, at the moment of the retirement, waiting", got, typeRetired)
	}
	var data map[string]any
	if err := json.Unmarshal(got.Data, &data); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"roomId": room.ID.String(), "retiredAt": "2030-06-03T09:00:00Z"}; fmt.Sprint(data) != fmt.Sprint(want) {
		t.Errorf("the event holds the data %s, want %v", got.Data, want)
	}
	traced := request.SpanContext()
	if want := "00-" + traced.TraceID().String() + "-" + traced.SpanID().String() + "-01"; got.TraceParent != want {
		t.Errorf("the event carries the traceparent %q, want %q, the span of the request that retired the room", got.TraceParent, want)
	}
}

// A refused retirement stores no event: a second retirement of the room, a
// room that does not exist, a person without the role staff, and two
// retirements at the same moment, of which one stores its event.
func TestARefusedRetirementStoresNoEvent(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	aoba := e.register(t, "Aoba")
	e.retire(t, aoba)
	if _, err := e.rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: aoba.ID}); !isKind(err, app.KindRoomRetired) {
		t.Errorf("a second retirement: got %v, want room retired", err)
	}
	if got := storedEvents(t, e.pool, aoba.ID); len(got) != 1 {
		t.Errorf("the outbox holds %d events of a room retired twice, want the one of the first retirement", len(got))
	}

	birch := e.register(t, "Birch")
	guest := app.PersonActor("it-guest", nil)
	if _, err := e.rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: guest, Room: birch.ID}); !isKind(err, app.KindForbidden) {
		t.Errorf("a retirement by a guest: got %v, want forbidden", err)
	}
	missing := newUUID(t)
	if _, err := e.rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: missing}); !isKind(err, app.KindRoomNotFound) {
		t.Errorf("a retirement of a room that does not exist: got %v, want room not found", err)
	}
	if got := len(storedEvents(t, e.pool, birch.ID)) + len(storedEvents(t, e.pool, missing)); got != 0 {
		t.Errorf("the refused retirements stored %d events, want none", got)
	}

	cedar := e.register(t, "Cedar")
	const tries = 8
	errs := make(chan error, tries)
	for range tries {
		go func() {
			_, err := e.rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: cedar.ID})
			errs <- err
		}()
	}
	for range tries {
		if err := <-errs; err != nil && !isKind(err, app.KindRoomRetired) {
			t.Errorf("a retirement at the same moment: got %v, want success or room retired", err)
		}
	}
	if got := storedEvents(t, e.pool, cedar.ID); len(got) != 1 {
		t.Errorf("%d retirements at the same moment stored %d events, want 1", tries, len(got))
	}
}

// failingMapping makes no envelope.
type failingMapping struct{}

var errNoEnvelope = errors.New("the mapping makes no envelope")

func (failingMapping) Envelopes([]app.Event, app.Version) ([]event.Envelope, error) {
	return nil, errNoEnvelope
}

// brokenMapping makes an envelope that is not valid.
type brokenMapping struct{}

func (brokenMapping) Envelopes([]app.Event, app.Version) ([]event.Envelope, error) {
	return []event.Envelope{{ID: uuid.Must(uuid.NewV7()), Type: typeRetired}}, nil
}

// The retirement and its event are one transaction: when the event cannot be
// stored, the room stays in use, and the outbox holds nothing of it.
func TestARetirementWithoutItsEventChangesNothing(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	for name, mapping := range map[string]app.EventMapping{"no envelope": failingMapping{}, "a broken envelope": brokenMapping{}} {
		room := e.register(t, name)
		rooms := app.NewRooms(e.tx, func() time.Time { return at }).WithMapping(mapping)
		if _, err := rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: room.ID}); err == nil {
			t.Errorf("%s: the retirement succeeded, want an error", name)
		}
		got, err := e.rooms.GetRoom(ctx, app.GetRoomInput{Actor: staff, Room: room.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got.Retired() || len(storedEvents(t, e.pool, room.ID)) != 0 {
			t.Errorf("%s: the room is retired (%t), or its event stored, want neither", name, got.Retired())
		}
	}
	// Without a mapping, a retirement fails before it changes anything.
	room := e.register(t, "without a mapping")
	if _, err := app.NewRooms(e.tx, time.Now).RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: room.ID}); err == nil {
		t.Error("a retirement without a mapping succeeded, want an error")
	}
	if got, err := e.rooms.GetRoom(ctx, app.GetRoomInput{Actor: staff, Room: room.ID}); err != nil || got.Retired() {
		t.Errorf("after a retirement without a mapping, the room is retired (%t, %v), want it in use", got.Retired(), err)
	}
}

// The store writes its envelopes in the transaction that it gets: no other
// transaction sees them before the commit, and a rollback leaves none.
func TestTheStoreWritesInTheTransactionOfTheChange(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	envelope, err := event.New(newUUID(t), newUUID(t), event.Source("facility"), typeRetired, newUUID(t).String(), event.Sequence(2), at,
		map[string]string{"roomId": e.marker.String(), "retiredAt": "2030-06-03T09:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	visible := func() bool {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM outbox WHERE id = $1", envelope.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	refused := errors.New("the change is refused")
	err = e.tx.Run(ctx, func(q postgres.Querier) error {
		if err := postgres.NewEvents(q).Add(ctx, []event.Envelope{envelope}, at); err != nil {
			return err
		}
		if visible() {
			t.Error("another transaction sees the event before the commit")
		}
		return refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("got %v, want the refusal of the change", err)
	}
	if visible() {
		t.Error("the outbox holds the event of a change that rolled back")
	}
	if err := e.tx.Run(ctx, func(q postgres.Querier) error {
		return postgres.NewEvents(q).Add(ctx, []event.Envelope{envelope}, at)
	}); err != nil {
		t.Fatal(err)
	}
	if !visible() {
		t.Error("the outbox does not hold the event of a change that committed")
	}
}

func isKind(err error, kind app.Kind) bool {
	var business *app.Error
	return errors.As(err, &business) && business.Kind == kind
}
