// Package postgrestest provides an in-memory stand-in for the generated
// queries of the Facility context and for the transactions that run them,
// for tests that must run without a database. It keeps the rules of the
// schema and of the queries that the use cases rely on: the unique name, the
// order of a listing without the retired rooms, and a retirement that changes
// no room that is retired already. The tests against a real database (build
// tag integration) check the queries and the transactions themselves.
package postgrestest

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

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

	mu    sync.Mutex
	rooms []postgres.Room
}

var _ postgres.Querier = (*Fake)(nil)

// Run runs fn on the fake. No use case of Facility writes twice in one
// function, so the fake keeps no copy to roll back to.
func (f *Fake) Run(_ context.Context, fn func(postgres.Querier) error) error {
	if f.TooManyConflicts {
		return fmt.Errorf("fake: 3 tries: %w", postgres.ErrTooManyConflicts)
	}
	return fn(f)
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
		TimeZone: arg.TimeZone, CreatedAt: arg.CreatedAt,
	}
	f.rooms = append(f.rooms, room)
	return room, nil
}

// RetireRoom retires the room with the id at the instant, and returns
// pgx.ErrNoRows, as the database does, for a room that does not exist or
// that is retired already.
func (f *Fake) RetireRoom(_ context.Context, arg postgres.RetireRoomParams) (postgres.Room, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, room := range f.rooms {
		if room.ID == arg.ID && room.RetiredAt == nil {
			at := arg.RetiredAt
			f.rooms[i].RetiredAt = &at
			return f.rooms[i], nil
		}
	}
	return postgres.Room{}, pgx.ErrNoRows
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
