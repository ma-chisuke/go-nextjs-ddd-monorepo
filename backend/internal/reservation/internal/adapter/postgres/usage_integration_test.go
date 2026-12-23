//go:build integration

package postgres_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// usageNow is when the first run of the test of the usage started: 18:00
// UTC on 10 March 2032, a time at which no other test stores a reservation,
// as a run summarizes the reservations of every room of the database. The
// run summarizes the days from 3 to 9 March.
var usageNow = time.Date(2032, time.March, 10, 18, 0, 0, 0, time.UTC)

// march returns hour:minute in UTC on the given day of March 2032.
func march(day, hour, minute int) time.Time {
	return time.Date(2032, time.March, day, hour, minute, 0, 0, time.UTC)
}

// between returns the period from start to end.
func between(start, end time.Time) domain.Period {
	return domain.Period{Start: start, End: end}
}

// usageRow is a row of room_usage, written for a person who reads a failure.
func usageRow(day string, room domain.RoomID, reservations, minutes int, summarizedAt time.Time) string {
	return fmt.Sprintf("%s %s: %d reservations, %d minutes, summarized at %s",
		day, room, reservations, minutes, summarizedAt.UTC().Format(time.RFC3339))
}

// storedUsage returns the rows of room_usage of the rooms, in the order of
// the day and then of the room.
func storedUsage(t *testing.T, pool *pgxpool.Pool, rooms ...domain.RoomID) []string {
	t.Helper()
	ids := make([]uuid.UUID, 0, len(rooms))
	for _, room := range rooms {
		ids = append(ids, uuid.UUID(room))
	}
	rows, err := pool.Query(t.Context(), `SELECT day, room_id, reservations, minutes, summarized_at
		FROM room_usage WHERE room_id = ANY($1) ORDER BY day, room_id`, ids)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var (
			day                   time.Time
			room                  uuid.UUID
			reservations, minutes int
			summarizedAt          time.Time
		)
		if err := rows.Scan(&day, &room, &reservations, &minutes, &summarizedAt); err != nil {
			t.Fatal(err)
		}
		got = append(got, usageRow(day.Format(time.DateOnly), domain.RoomID(room), reservations, minutes, summarizedAt))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

// wantStoredUsage fails the test unless the rows of the rooms are want, in
// any order.
func wantStoredUsage(t *testing.T, pool *pgxpool.Pool, rooms []domain.RoomID, want ...string) {
	t.Helper()
	got := storedUsage(t, pool, rooms...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the usage of the rooms is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// summarizeAt runs the use case over the store, for a run that started at
// startedAt.
func summarizeAt(t *testing.T, store *postgres.Transactions, startedAt time.Time) app.UsageSummary {
	t.Helper()
	done, err := app.NewUsageSummaries(store).SummarizeUsage(t.Context(), app.SummarizeUsageInput{Actor: process, StartedAt: startedAt})
	if err != nil {
		t.Fatal(err)
	}
	return done
}

// cancel cancels the reservation, which is at version 1, and returns it as
// the store holds it now.
func cancel(t *testing.T, store *postgres.Transactions, r domain.Reservation) domain.Reservation {
	t.Helper()
	gone, events, err := r.Cancel(at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(t.Context(), store, func(st app.Stores) (app.Version, error) {
		return change(t.Context(), st, gone, events, 1)
	}); err != nil {
		t.Fatal(err)
	}
	return gone
}

// The statement of the store computes the usage as the domain does
// (domain.UsageOf): each confirmed reservation counts whole in the room and
// the day of UTC of its start, also one from 23:00 to 01:00; a cancelled one
// counts nowhere, and neither does one of the day of the run, which is not
// over, nor one that starts before the seven days. A second run writes the
// same rows, and changes none. After cancellations, the next run changes the
// row of a day with other reservations, and deletes the row of a day
// without one. A run after a lost night writes the day of the lost run, and
// keeps the rows before its seven days.
func TestSummarizeUsageInTheDatabase(t *testing.T) {
	t.Parallel()
	store, a, pool := newStore(t)
	b, c := domain.RoomID(newUUID(t)), domain.RoomID(newUUID(t))
	deleteRoom(t, pool, b)
	deleteRoom(t, pool, c)
	rooms := []domain.RoomID{a, b, c}
	book := func(room domain.RoomID, start, end time.Time) domain.Reservation {
		return add(t, store, room, between(start, end))
	}
	afternoon := book(a, march(9, 13, 0), march(9, 15, 30))
	overnight := book(a, march(8, 23, 0), march(9, 1, 0))
	held := []domain.Reservation{
		book(a, march(9, 9, 0), march(9, 10, 0)),
		afternoon,
		overnight,
		cancel(t, store, book(b, march(9, 10, 0), march(9, 11, 0))),
		book(a, march(10, 8, 0), march(10, 9, 0)),
		book(c, march(3, 0, 0), march(3, 0, 15)),
		book(c, march(2, 23, 0), march(3, 0, 0)),
	}

	done := summarizeAt(t, store, usageNow)
	if !done.From.Equal(march(3, 0, 0)) || !done.Until.Equal(march(10, 0, 0)) || done.Written < 3 {
		t.Errorf("the first run: got %+v, want the days from 3 to 9 March, and 3 rows written at least", done)
	}
	first := []string{
		usageRow("2032-03-03", c, 1, 15, usageNow),
		usageRow("2032-03-08", a, 1, 120, usageNow),
		usageRow("2032-03-09", a, 2, 60+150, usageNow),
	}
	wantStoredUsage(t, pool, rooms, first...)
	// The domain says the same of the reservations that the database holds.
	var fromDomain []string
	for _, u := range domain.UsageOf(held, done.From, done.Until) {
		fromDomain = append(fromDomain, usageRow(u.Day.Format(time.DateOnly), u.Room, u.Reservations, u.Minutes, usageNow))
	}
	wantStoredUsage(t, pool, rooms, fromDomain...)

	if again := summarizeAt(t, store, usageNow.Add(time.Minute)); again.Written != 0 || again.Removed != 0 {
		t.Errorf("a second run: got %+v, want nothing written and nothing removed", again)
	}
	wantStoredUsage(t, pool, rooms, first...)

	cancel(t, store, afternoon)
	cancel(t, store, overnight)
	later := usageNow.Add(time.Hour)
	if done := summarizeAt(t, store, later); done.Written != 1 || done.Removed != 1 {
		t.Errorf("the run after the cancellations: got %+v, want one row changed and one removed", done)
	}
	wantStoredUsage(t, pool, rooms,
		usageRow("2032-03-03", c, 1, 15, usageNow),
		usageRow("2032-03-09", a, 1, 60, later),
	)

	late := usageNow.Add(48 * time.Hour)
	if done := summarizeAt(t, store, late); !done.From.Equal(march(5, 0, 0)) || done.Written != 1 || done.Removed != 0 {
		t.Errorf("a run after a lost night: got %+v, want the days from 5 to 11 March, with one row written", done)
	}
	wantStoredUsage(t, pool, rooms,
		usageRow("2032-03-03", c, 1, 15, usageNow),
		usageRow("2032-03-09", a, 1, 60, later),
		usageRow("2032-03-10", a, 1, 60, late),
	)
}
