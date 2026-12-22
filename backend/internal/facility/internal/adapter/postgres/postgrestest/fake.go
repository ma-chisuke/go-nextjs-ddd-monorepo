// Package postgrestest provides an in-memory stand-in for the generated
// queries of the Facility context and for the transactions that run them,
// for tests that must run without a database. It keeps the rules of the
// schema and of the queries that the use cases rely on: the unique name, the
// order of a listing without the retired rooms, a retirement that changes no
// room that is retired already, and a transaction that keeps nothing of a
// function that failed. It keeps the events that the use cases write to the
// outbox, for the tests to read; the relay reads the outbox in the database
// alone. The tests against a real database (build tag integration) check the
// queries, the outbox, and the transactions themselves.
package postgrestest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
)

// Fake implements postgres.Querier in memory, and runs the functions of the
// use cases on itself as postgres.Transactions does.
type Fake struct {
	// TooManyConflicts makes Run and ReadStale answer as after a conflict on
	// every try, without running the function.
	TooManyConflicts bool
	// RefuseEvents makes InsertOutboxEvent fail, as a database that refuses
	// the row would.
	RefuseEvents bool

	mu     sync.Mutex
	rooms  []postgres.Room
	outbox []postgres.InsertOutboxEventParams
}

var _ postgres.Querier = (*Fake)(nil)

// ErrRefused is the error of InsertOutboxEvent when RefuseEvents is set.
var ErrRefused = errors.New("fake: the outbox refuses the event")

// errRelay is the error of the queries of the relay: the relay reads the
// outbox in the database, and no use case runs them.
var errRelay = errors.New("fake: the relay reads the outbox in the database, not in the fake")

// Run runs fn on the fake. When fn returns an error, Run puts back the rooms
// and the events as they were before, as a rollback does: a retirement
// writes the room and its event, and keeps both or neither.
func (f *Fake) Run(_ context.Context, fn func(postgres.Querier) error) error {
	if f.TooManyConflicts {
		return fmt.Errorf("fake: 3 tries: %w", postgres.ErrTooManyConflicts)
	}
	f.mu.Lock()
	rooms, outbox := slices.Clone(f.rooms), slices.Clone(f.outbox)
	f.mu.Unlock()
	err := fn(f)
	if err != nil {
		f.mu.Lock()
		f.rooms, f.outbox = rooms, outbox
		f.mu.Unlock()
	}
	return err
}

// ReadStale runs fn on the fake, which only reads through postgres.Reads.
func (f *Fake) ReadStale(_ context.Context, fn func(postgres.Reads) error) error {
	if f.TooManyConflicts {
		return fmt.Errorf("fake: 3 tries: %w", postgres.ErrTooManyConflicts)
	}
	return fn(f)
}

// InsertRoom stores a room, and fails like the database when the name is taken.
func (f *Fake) InsertRoom(_ context.Context, arg postgres.InsertRoomParams) (postgres.Room, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, room := range f.rooms {
		if room.Name == arg.Name {
			return postgres.Room{}, &pgconn.PgError{Code: "23505", ConstraintName: "rooms_name_key"}
		}
	}
	room := postgres.Room{
		ID: arg.ID, Name: arg.Name, Capacity: arg.Capacity, OpenFrom: arg.OpenFrom, OpenUntil: arg.OpenUntil,
		TimeZone: arg.TimeZone, CreatedAt: arg.CreatedAt, Version: 1,
	}
	f.rooms = append(f.rooms, room)
	return room, nil
}

// RetireRoom retires the room with the id at the instant, and gives it its
// next version. It returns pgx.ErrNoRows, as the database does, for a room
// that does not exist or that is retired already.
func (f *Fake) RetireRoom(_ context.Context, arg postgres.RetireRoomParams) (postgres.Room, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, room := range f.rooms {
		if room.ID == arg.ID && room.RetiredAt == nil {
			at := arg.RetiredAt
			f.rooms[i].RetiredAt = &at
			f.rooms[i].Version++
			return f.rooms[i], nil
		}
	}
	return postgres.Room{}, pgx.ErrNoRows
}

// InsertOutboxEvent keeps the event, or fails with ErrRefused when
// RefuseEvents is set.
func (f *Fake) InsertOutboxEvent(_ context.Context, arg postgres.InsertOutboxEventParams) error {
	if f.RefuseEvents {
		return ErrRefused
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, arg)
	return nil
}

// Outbox returns the events that the use cases wrote to the outbox, in the
// order in which they wrote them, without those of a function that failed.
func (f *Fake) Outbox() []postgres.InsertOutboxEventParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.outbox)
}

// LockUnpublishedEvents fails: the relay reads the outbox in the database.
func (f *Fake) LockUnpublishedEvents(context.Context, int32) ([]postgres.LockUnpublishedEventsRow, error) {
	return nil, errRelay
}

// MarkEventsPublished fails: the relay reads the outbox in the database.
func (f *Fake) MarkEventsPublished(context.Context, postgres.MarkEventsPublishedParams) (int64, error) {
	return 0, errRelay
}

// DeletePublishedEvents fails: the relay reads the outbox in the database.
func (f *Fake) DeletePublishedEvents(context.Context, time.Time) (int64, error) {
	return 0, errRelay
}

// OldestUnpublishedEvent fails: the relay reads the outbox in the database.
func (f *Fake) OldestUnpublishedEvent(context.Context) (time.Time, error) {
	return time.Time{}, errRelay
}

// GetRoom returns the room with the id, or pgx.ErrNoRows.
func (f *Fake) GetRoom(_ context.Context, id uuid.UUID) (postgres.Room, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, room := range f.rooms {
		if room.ID == id {
			return room, nil
		}
	}
	return postgres.Room{}, pgx.ErrNoRows
}

// ListRooms returns the rooms in use after (AfterName, AfterID) in the order
// of (name, id), at most PageSize of them.
func (f *Fake) ListRooms(_ context.Context, arg postgres.ListRoomsParams) ([]postgres.Room, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sorted := slices.Clone(f.rooms)
	slices.SortFunc(sorted, func(a, b postgres.Room) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	page := []postgres.Room{}
	for _, room := range sorted {
		after := cmp.Or(cmp.Compare(room.Name, arg.AfterName), cmp.Compare(room.ID.String(), arg.AfterID.String())) > 0
		if after && room.RetiredAt == nil && len(page) < int(arg.PageSize) {
			page = append(page, room)
		}
	}
	return page, nil
}
