//go:build integration

package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// sequence numbers the tests of one run of this package. The clock alone does
// not tell two parallel tests apart: where it counts in microseconds, as on
// macOS, two of them get the same time, and each then sees and deletes the
// rooms of the other.
var sequence atomic.Int64

// newRooms returns the use cases over the real database, connected as the
// runtime role of Facility, with the mapping of their events, and a prefix
// for the names of the rooms of this test. The rooms with that prefix, and
// their events, are deleted when the test ends.
func newRooms(t *testing.T) (rooms *app.Rooms, prefix string, pool *pgxpool.Pool) {
	t.Helper()
	pool = postgrestest.Open(t, "facility")
	prefix = fmt.Sprintf("it-%d-%d-", time.Now().UnixNano(), sequence.Add(1))
	t.Cleanup(func() {
		const events = "DELETE FROM outbox WHERE subject IN (SELECT id::text FROM rooms WHERE name LIKE $1)"
		if _, err := pool.Exec(context.Background(), events, prefix+"%"); err != nil {
			t.Errorf("cannot delete the events of the test: %v", err)
		}
		if _, err := pool.Exec(context.Background(), "DELETE FROM rooms WHERE name LIKE $1", prefix+"%"); err != nil {
			t.Errorf("cannot delete the rooms of the test: %v", err)
		}
	})
	now := func() time.Time { return time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC) }
	return newRoomsAt(pool, now), prefix, pool
}

// newRoomsAt returns the use cases over pool, with the mapping of their
// events, at the time that now gives.
func newRoomsAt(pool *pgxpool.Pool, now func() time.Time) *app.Rooms {
	return app.NewRooms(postgres.NewTransactions(platformpostgres.NewDB(pool)), now).WithMapping(event.NewMapping())
}

// staff is a person of the staff, who may register rooms.
var staff = app.PersonActor("it-staff", []string{app.RoleStaff})

func input(name string) app.RegisterRoomInput {
	return app.RegisterRoomInput{Actor: staff, Name: name, Capacity: 8, OpenFrom: 9 * 60, OpenUntil: 18 * 60, TimeZone: "Asia/Tokyo"}
}

func wantKind(t *testing.T, err error, kind app.Kind) {
	t.Helper()
	var business *app.Error
	if !errors.As(err, &business) || business.Kind != kind {
		t.Errorf("got the error %v, want a business error of kind %d", err, kind)
	}
}

func TestRoomsInTheDatabase(t *testing.T) {
	t.Parallel()
	rooms, prefix, _ := newRooms(t)
	ctx := t.Context()

	created, err := rooms.RegisterRoom(ctx, input(prefix+"Aoba"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := rooms.GetRoom(ctx, app.GetRoomInput{Actor: staff, Room: created.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got != created {
		t.Errorf("got %+v, want the registered room %+v", got, created)
	}
	if got.OpenFrom.String() != "09:00" || got.OpenUntil.String() != "18:00" {
		t.Errorf("the opening hours changed in the database: %s to %s", got.OpenFrom, got.OpenUntil)
	}

	// The unique constraint of the database decides that a name is taken.
	_, err = rooms.RegisterRoom(ctx, input(prefix+"Aoba"))
	wantKind(t, err, app.KindRoomNameTaken)
}

func TestListRoomsInTheDatabase(t *testing.T) {
	t.Parallel()
	rooms, prefix, _ := newRooms(t)
	ctx := t.Context()
	for _, name := range []string{"Cedar", "Aoba", "Birch"} {
		if _, err := rooms.RegisterRoom(ctx, input(prefix+name)); err != nil {
			t.Fatal(err)
		}
	}

	// Other tests add rooms at the same time, so read every page and keep the
	// rooms of this test.
	var names []string
	cursor := ""
	for {
		page, next, err := rooms.ListRooms(ctx, app.ListRoomsInput{Actor: staff, Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, room := range page {
			if len(room.Name) > len(prefix) && room.Name[:len(prefix)] == prefix {
				names = append(names, room.Name[len(prefix):])
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if got := fmt.Sprint(names); got != "[Aoba Birch Cedar]" {
		t.Errorf("got the rooms %s, want [Aoba Birch Cedar], each once and in the order of their names", got)
	}
}

// A retired room leaves the list, stays readable, keeps its name, and is
// retired once.
func TestRetireRoomInTheDatabase(t *testing.T) {
	t.Parallel()
	rooms, prefix, pool := newRooms(t)
	ctx := t.Context()
	aoba, err := rooms.RegisterRoom(ctx, input(prefix+"Aoba"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.RegisterRoom(ctx, input(prefix+"Birch")); err != nil {
		t.Fatal(err)
	}

	retiredAt := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	later := newRoomsAt(pool, func() time.Time { return retiredAt })
	retired, err := later.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: aoba.ID})
	if err != nil {
		t.Fatal(err)
	}
	want := aoba
	want.RetiredAt = retiredAt
	if retired != want || !retired.Retired() {
		t.Errorf("got %+v, want the registered room, retired at %s", retired, retiredAt)
	}
	got, err := rooms.GetRoom(ctx, app.GetRoomInput{Actor: staff, Room: aoba.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %+v, want the retired room %+v", got, want)
	}
	if got := listed(t, rooms, prefix); got != "[Birch]" {
		t.Errorf("got the rooms %s, want [Birch]: a retired room is in no page", got)
	}

	_, err = rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: aoba.ID})
	wantKind(t, err, app.KindRoomRetired)
	if got, err := rooms.GetRoom(ctx, app.GetRoomInput{Actor: staff, Room: aoba.ID}); err != nil || got.RetiredAt != retiredAt {
		t.Errorf("after a second retirement, the room is retired at %s (%v), want %s", got.RetiredAt, err, retiredAt)
	}
	_, err = rooms.RegisterRoom(ctx, input(prefix+"Aoba"))
	wantKind(t, err, app.KindRoomNameTaken)
	_, err = rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: uuid.Must(uuid.NewV7())})
	wantKind(t, err, app.KindRoomNotFound)
}

// Of retirements of one room at the same moment, one retires it; the update
// of each other waits for the first to commit, finds the room retired, and is
// refused.
func TestRetireRoomAtTheSameMoment(t *testing.T) {
	t.Parallel()
	rooms, prefix, _ := newRooms(t)
	ctx := t.Context()
	room, err := rooms.RegisterRoom(ctx, input(prefix+"Aoba"))
	if err != nil {
		t.Fatal(err)
	}
	const tries = 8
	errs := make(chan error, tries)
	start := make(chan struct{})
	for range tries {
		go func() {
			<-start
			_, err := rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: staff, Room: room.ID})
			errs <- err
		}()
	}
	close(start)
	retired := 0
	for range tries {
		err := <-errs
		if err == nil {
			retired++
			continue
		}
		wantKind(t, err, app.KindRoomRetired)
	}
	if retired != 1 {
		t.Errorf("%d of %d retirements at the same moment retired the room, want 1", retired, tries)
	}
}

// listed returns the names, without the prefix, of the rooms of the test that
// the list holds, from every page: other tests add rooms at the same time.
func listed(t *testing.T, rooms *app.Rooms, prefix string) string {
	t.Helper()
	var names []string
	cursor := ""
	for {
		page, next, err := rooms.ListRooms(t.Context(), app.ListRoomsInput{Actor: staff, Limit: 100, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, room := range page {
			if name, ok := strings.CutPrefix(room.Name, prefix); ok {
				names = append(names, name)
			}
		}
		if next == "" {
			return fmt.Sprint(names)
		}
		cursor = next
	}
}

// The constraints of the schema reject what the use case would never send.
func TestRoomConstraints(t *testing.T) {
	t.Parallel()
	_, prefix, pool := newRooms(t)
	insert := `INSERT INTO rooms (name, capacity, open_from, open_until, time_zone, created_at)
		VALUES ($1, $2, $3::time, $4::time, 'Asia/Tokyo', now())`
	tests := []struct {
		name      string
		capacity  int
		openFrom  string
		openUntil string
	}{
		{"zero-capacity", 0, "09:00", "18:00"},
		{"huge-capacity", 1001, "09:00", "18:00"},
		{"closes-before-it-opens", 8, "18:00", "09:00"},
	}
	for _, tt := range tests {
		if _, err := pool.Exec(t.Context(), insert, prefix+tt.name, tt.capacity, tt.openFrom, tt.openUntil); err == nil {
			t.Errorf("%s: the database accepted the row", tt.name)
		}
	}
}

// The runtime role works with the rows of its own schema, and with nothing
// else (TPL-0005, TPL-0009).
func TestRuntimeRolePrivileges(t *testing.T) {
	t.Parallel()
	pool := postgrestest.Open(t, "facility")
	denied := map[string]string{
		"create a table in its schema":        "CREATE TABLE facility.intruder (id integer)",
		"change a table":                      "ALTER TABLE rooms ADD COLUMN intruder integer",
		"drop a table":                        "DROP TABLE rooms",
		"empty a table":                       "TRUNCATE rooms",
		"read the schema of another context":  "SELECT 1 FROM reservation.reservations",
		"create a table in the public schema": "CREATE TABLE public.intruder (id integer)",
	}
	for what, statement := range denied {
		if _, err := pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("the runtime role of Facility could %s", what)
		}
	}
}
