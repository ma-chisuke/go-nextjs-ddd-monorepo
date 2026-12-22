//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// typeReminderDue is the type of the event of a reminder.
const typeReminderDue = "reservation.ReservationReminderDue.v1"

// The clocks of the reminders in these tests: 09:00 UTC, each on a day on
// which no other test stores a reservation, as the use case reminds of every
// reservation of the database that starts soon.
var (
	remindNow = time.Date(2031, time.January, 15, 9, 0, 0, 0, time.UTC)
	lockedNow = remindNow.Add(24 * time.Hour)
)

// startingAt returns the period of an hour that starts at minute past now.
func startingAt(now time.Time, minute int) domain.Period {
	start := now.Add(time.Duration(minute) * time.Minute)
	return domain.Period{Start: start, End: start.Add(time.Hour)}
}

// newJob returns the name of a job of its own for the test, so that the
// tests, which run at the same time, do not take each other's lock.
func newJob(t *testing.T) string {
	t.Helper()
	return "remind-test-" + newUUID(t).String()[24:]
}

// newInvocation returns a new invocation of the job, whose row of the inbox
// is deleted when the test ends.
func newInvocation(t *testing.T, pool *pgxpool.Pool, name string) app.RemindOrganizersInput {
	t.Helper()
	inv := job.Invocation{
		Context: "reservation", Job: name, ScheduledTime: time.Date(2031, time.January, 1, 0, 0, 0, 0, time.UTC),
		Fact: event.Fact{ID: newUUID(t), EventID: newUUID(t), EventType: job.Type("reservation", name)},
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM inbox WHERE fact_id = $1", inv.Fact.ID); err != nil {
			t.Errorf("cannot delete the fact of the test: %v", err)
		}
	})
	return app.RemindOrganizersInput{Actor: process, Invocation: inv}
}

// remindersAt returns the use case over the store, at the clock.
func remindersAt(store *postgres.Transactions, now time.Time) *app.Reminders {
	return app.NewReminders(store, eventadapter.NewMapping(), apptest.NewClock(now))
}

// Each confirmed reservation that starts within 30 minutes is reminded, in
// one transaction with the fact of the invocation, the earliest first, with
// one event that matches its contract; one that starts later, and a
// cancelled one, are not. A second delivery of the invocation changes
// nothing. After a rescheduling, the reservation is reminded again of its
// new start, once.
func TestRemindOrganizersInTheDatabase(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	other, third := domain.RoomID(newUUID(t)), domain.RoomID(newUUID(t))
	deleteRoom(t, pool, other)
	deleteRoom(t, pool, third)
	half := add(t, store, room, startingAt(remindNow, 30))
	quarter := add(t, store, other, startingAt(remindNow, 15))
	later := add(t, store, room, startingAt(remindNow, 90))
	cancelled := add(t, store, third, startingAt(remindNow, 20))
	if _, err := run(t.Context(), store, func(st app.Stores) (app.Version, error) {
		gone, events, err := cancelled.Cancel(at)
		if err != nil {
			return 0, err
		}
		return change(t.Context(), st, gone, events, 1)
	}); err != nil {
		t.Fatal(err)
	}
	name := newJob(t)
	reminders := remindersAt(store, remindNow)
	in := newInvocation(t, pool, name)

	done, err := reminders.RemindOrganizers(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if done.Outcome != job.Ran || done.AtLimit || fmt.Sprint(done.Reminded) != fmt.Sprint([]domain.ReservationID{quarter.ID(), half.ID()}) {
		t.Errorf("got %+v, want the reservations of 09:15 and 09:30 reminded", done)
	}
	for _, r := range []domain.Reservation{quarter, half} {
		got, err := get(t.Context(), store, r.ID())
		if err != nil || got.Version != 2 || !got.Reservation.RemindedFor().Equal(r.Period().Start) {
			t.Errorf("the reservation of %v is %+v (%v), want it reminded of its start at version 2", r.Period(), got, err)
		}
		events := wantEventTypes(t, pool, r.ID(), typeConfirmed, typeReminderDue)
		if len(events) == 2 && events[1].Sequence != event.Sequence(2) {
			t.Errorf("the reminder of %v has the sequence %v, want 2", r.Period(), events[1].Sequence)
		}
	}
	wantStatus(t, store, later, domain.StatusConfirmed, 1)
	wantEventTypes(t, pool, later.ID(), typeConfirmed)
	wantEventTypes(t, pool, cancelled.ID(), typeConfirmed, typeCancelled)
	if !recordedFact(t, pool, in.Invocation.Fact) {
		t.Error("the inbox does not hold the fact of the invocation")
	}

	again, err := reminders.RemindOrganizers(t.Context(), in)
	if err != nil || again.Outcome != job.HandledBefore || again.Reminded != nil {
		t.Errorf("a second delivery: got %+v and %v, want the invocation handled before", again, err)
	}

	// A rescheduling to 09:15 keeps when the organizer was reminded, which
	// is no longer the start.
	moved := startingAt(remindNow, 15)
	if _, err := run(t.Context(), store, func(st app.Stores) (app.Version, error) {
		v, err := st.Reservations.Get(t.Context(), half.ID())
		if err != nil {
			return 0, err
		}
		rescheduled, events, err := v.Reservation.Reschedule(domain.Room{
			ID: room, Capacity: 8, TimeZone: time.UTC,
			Hours: domain.OpeningHours{Opens: domain.NewTimeOfDay(0, 0), Closes: domain.NewTimeOfDay(23, 45)},
		}, moved, v.Reservation.Attendees(), at)
		if err != nil {
			return 0, err
		}
		return change(t.Context(), st, rescheduled, events, v.Version)
	}); err != nil {
		t.Fatal(err)
	}
	next, err := reminders.RemindOrganizers(t.Context(), newInvocation(t, pool, name))
	if err != nil || fmt.Sprint(next.Reminded) != fmt.Sprint([]domain.ReservationID{half.ID()}) {
		t.Errorf("after the rescheduling: got %+v and %v, want the rescheduled reservation alone reminded", next, err)
	}
	got, err := get(t.Context(), store, half.ID())
	if err != nil || got.Version != 4 || !got.Reservation.RemindedFor().Equal(moved.Start) {
		t.Errorf("the rescheduled reservation is %+v (%v), want it reminded of its new start at version 4", got, err)
	}
	wantEventTypes(t, pool, half.ID(), typeConfirmed, typeReminderDue, typeRescheduled, typeReminderDue)
	if last, err := reminders.RemindOrganizers(t.Context(), newInvocation(t, pool, name)); err != nil || len(last.Reminded) != 0 {
		t.Errorf("the next invocation: got %+v and %v, want nobody reminded", last, err)
	}
}

// A run while another run of the job holds its lock, such as a run of the
// second way of TPL-0036 that holds it for its session, does nothing and
// ends without an error, and its fact is recorded. Once the lock is
// released, the next invocation does the work.
func TestARunOfRemindersWhileTheLockIsTaken(t *testing.T) {
	t.Parallel()
	store, room, pool := newStore(t)
	soon := add(t, store, room, startingAt(lockedNow, 25))
	name := newJob(t)
	reminders := remindersAt(store, lockedNow)
	in := newInvocation(t, pool, name)
	held, err := platformpostgres.HoldJobLock(t.Context(), platformpostgres.NewDB(pool), "reservation", name, func(ctx context.Context) error {
		done, err := reminders.RemindOrganizers(ctx, in)
		if err != nil || done.Outcome != job.LockTaken || done.Reminded != nil {
			t.Errorf("got %+v and %v, want the lock taken, and nobody reminded", done, err)
		}
		return nil
	})
	if err != nil || !held {
		t.Fatalf("HoldJobLock = %v, %v", held, err)
	}
	wantStatus(t, store, soon, domain.StatusConfirmed, 1)
	wantEventTypes(t, pool, soon.ID(), typeConfirmed)
	if !recordedFact(t, pool, in.Invocation.Fact) {
		t.Error("the inbox does not hold the fact of the run that found the lock taken")
	}
	done, err := reminders.RemindOrganizers(t.Context(), newInvocation(t, pool, name))
	if err != nil || fmt.Sprint(done.Reminded) != fmt.Sprint([]domain.ReservationID{soon.ID()}) {
		t.Errorf("the next invocation: got %+v and %v, want the reservation reminded", done, err)
	}
}

// recordedFact reports whether the inbox holds the fact, under the type of
// the invocation.
func recordedFact(t *testing.T, pool *pgxpool.Pool, f event.Fact) bool {
	t.Helper()
	var eventType string
	err := pool.QueryRow(t.Context(), "SELECT event_type FROM inbox WHERE fact_id = $1", f.ID).Scan(&eventType)
	return err == nil && eventType == f.EventType
}
