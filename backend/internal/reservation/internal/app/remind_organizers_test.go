package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// remindJob is the name of the job of the tests.
const remindJob = "remind-organizers"

// invocation returns a new invocation of the job. Its time is in the night
// before now, as for an invocation that waited in the queue outside the
// working hours: the use case decides by its clock alone.
func invocation() app.RemindOrganizersInput {
	return app.RemindOrganizersInput{Actor: process, Invocation: job.Invocation{
		Context: "reservation", Job: remindJob, ScheduledTime: at(18, 2, 0),
		Fact: event.Fact{ID: uuid.New(), EventID: uuid.New(), EventType: job.Type("reservation", remindJob)},
	}}
}

// soon returns the period of an hour that starts at hour:minute on 18
// November, the day of now.
func soon(hour, minute int) domain.Period {
	start := at(18, hour, minute)
	return domain.Period{Start: start, End: start.Add(time.Hour)}
}

// reminderEvent returns the event ReservationReminderDue of a reservation
// of room A by ann for 4 attendees, at now.
func reminderEvent(id domain.ReservationID, period domain.Period) domain.ReservationReminderDue {
	return domain.ReservationReminderDue{
		Reservation: id, Room: roomA.ID, Period: period, Attendees: 4,
		Organizer: "ann@example.com", OccurredAt: now,
	}
}

// remind runs RemindOrganizers for the input, and fails the test on an
// error.
func remind(t *testing.T, reminders *app.Reminders, in app.RemindOrganizersInput) app.ReminderRun {
	t.Helper()
	run, err := reminders.RemindOrganizers(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// wantVersions fails the test unless each reservation is at its version.
func wantVersions(t *testing.T, f fixture, want map[domain.ReservationID]app.Version) {
	t.Helper()
	for id, version := range want {
		got, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: id})
		if err != nil || got.Version != version {
			t.Errorf("reservation %v is %+v (%v), want it at version %d", id, got, err, version)
		}
	}
}

// Now is 10:00. The confirmed reservations that start after now and by
// 10:30 are due, the earliest first; one that starts at 10:45, one that
// starts now, one that has started, a cancelled one, and one whose organizer
// was reminded of its start are not.
func TestRemindOrganizers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store,
		reservationOf(1, roomA.ID, soon(10, 30), domain.StatusConfirmed),
		reservationOf(2, domain.RoomID{0x10}, soon(10, 45), domain.StatusConfirmed).RestoreReminder(at(18, 9, 0)),
		reservationOf(3, roomB.ID, soon(10, 15), domain.StatusConfirmed),
		reservationOf(4, roomB.ID, soon(10, 0), domain.StatusCancelled),
		reservationOf(5, domain.RoomID{0xc}, soon(10, 0), domain.StatusConfirmed),
		reservationOf(6, domain.RoomID{0xd}, soon(9, 30), domain.StatusConfirmed),
		reservationOf(7, domain.RoomID{0xe}, soon(10, 15), domain.StatusCancelled),
		reservationOf(8, domain.RoomID{0xf}, soon(10, 30), domain.StatusConfirmed).RestoreReminder(at(18, 10, 30)),
	)
	reminders := app.NewReminders(f.store, f.store.Mapping(), f.clock)

	run := remind(t, reminders, invocation())
	if run.Outcome != job.Ran || run.AtLimit || !slices.Equal(run.Reminded, []domain.ReservationID{apptest.ID(3), apptest.ID(1)}) {
		t.Errorf("got %+v, want reservations 3 and 1 reminded", run)
	}
	b := reminderEvent(apptest.ID(3), soon(10, 15))
	b.Room = roomB.ID
	wantEvents(t, f.store, b, reminderEvent(apptest.ID(1), soon(10, 30)))
	wantVersions(t, f, map[domain.ReservationID]app.Version{
		apptest.ID(1): 2, apptest.ID(2): 1, apptest.ID(3): 2, apptest.ID(4): 1,
		apptest.ID(5): 1, apptest.ID(6): 1, apptest.ID(7): 1, apptest.ID(8): 1,
	})
	got, err := f.uc.GetReservation(t.Context(), app.GetReservationInput{Actor: ann, Reservation: apptest.ID(1)})
	if err != nil || !got.Reservation.RemindedFor().Equal(at(18, 10, 30)) {
		t.Errorf("reservation 1 is %+v (%v), want it reminded of its start", got, err)
	}
	if f.store.Facts() != 1 {
		t.Errorf("the inbox holds %d facts, want the invocation", f.store.Facts())
	}
}

// The test of a job runs it twice (TPL-0036): a second delivery of the
// invocation changes nothing, and so does the next invocation, which finds
// every organizer reminded. A reservation that falls due later is reminded
// by the invocation of then.
func TestRemindOrganizersTwice(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store,
		reservationOf(1, roomA.ID, soon(10, 30), domain.StatusConfirmed),
		reservationOf(2, roomB.ID, soon(10, 45), domain.StatusConfirmed),
	)
	reminders := app.NewReminders(f.store, f.store.Mapping(), f.clock)
	in := invocation()
	remind(t, reminders, in)
	if again := remind(t, reminders, in); again.Outcome != job.HandledBefore || again.Reminded != nil || again.AtLimit {
		t.Errorf("a second delivery: got %+v, want the invocation handled before, and nothing reminded", again)
	}
	if next := remind(t, reminders, invocation()); next.Outcome != job.Ran || len(next.Reminded) != 0 {
		t.Errorf("the next invocation: got %+v, want a run that reminds nobody", next)
	}
	wantEvents(t, f.store, reminderEvent(apptest.ID(1), soon(10, 30)))

	f.clock.Set(at(18, 10, 15))
	if later := remind(t, reminders, invocation()); !slices.Equal(later.Reminded, []domain.ReservationID{apptest.ID(2)}) {
		t.Errorf("at 10:15: got %+v, want reservation 2 reminded", later)
	}
	if f.store.Facts() != 3 {
		t.Errorf("the inbox holds %d facts, want one for each invocation", f.store.Facts())
	}
}

// A reservation that was rescheduled after its reminder is reminded again,
// of its new start, when that start comes near.
func TestRemindOrganizersAgainAfterARescheduling(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	booked := f.book(t, "k1", soon(10, 30))
	reminders := app.NewReminders(f.store, f.store.Mapping(), f.clock)
	if run := remind(t, reminders, invocation()); !slices.Equal(run.Reminded, []domain.ReservationID{booked.Reservation.ID()}) {
		t.Fatalf("got %+v, want the reservation reminded", run)
	}
	start, end := at(18, 11, 0), at(18, 12, 0)
	moved, err := f.uc.RescheduleReservation(t.Context(), app.RescheduleReservationInput{
		Actor: ann, Reservation: booked.Reservation.ID(), Read: 2, Start: &start, End: &end,
	})
	if err != nil {
		t.Fatal(err)
	}
	if nothing := remind(t, reminders, invocation()); len(nothing.Reminded) != 0 {
		t.Errorf("before the new start is near: got %+v, want nobody reminded", nothing)
	}
	f.clock.Set(at(18, 10, 30))
	run := remind(t, reminders, invocation())
	if !slices.Equal(run.Reminded, []domain.ReservationID{booked.Reservation.ID()}) {
		t.Errorf("got %+v, want the reservation reminded of its new start", run)
	}
	again := reminderEvent(booked.Reservation.ID(), moved.Reservation.Period())
	again.OccurredAt = at(18, 10, 30)
	wantEvents(t, f.store,
		confirmedEvent(booked.Reservation.ID(), soon(10, 30)),
		reminderEvent(booked.Reservation.ID(), soon(10, 30)),
		rescheduledEvent(booked.Reservation.ID(), moved.Reservation.Period(), 4),
		again,
	)
}

// A run while another run holds the lock of the job does nothing, and ends
// without an error. Its invocation is handled, so that a second delivery of
// it does nothing either, and the next invocation does the work.
func TestRemindOrganizersWhileTheLockIsTaken(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store, reservationOf(1, roomA.ID, soon(10, 30), domain.StatusConfirmed))
	reminders := app.NewReminders(f.store, f.store.Mapping(), f.clock)
	f.store.TakeLock(remindJob)
	in := invocation()
	if run := remind(t, reminders, in); run.Outcome != job.LockTaken || run.Reminded != nil {
		t.Errorf("got %+v, want the lock taken, and nothing reminded", run)
	}
	if run := remind(t, reminders, in); run.Outcome != job.HandledBefore {
		t.Errorf("a second delivery: got %+v, want the invocation handled before", run)
	}
	wantEvents(t, f.store)
	f.store.ReleaseLock(remindJob)
	if run := remind(t, reminders, invocation()); run.Outcome != job.Ran || !slices.Equal(run.Reminded, []domain.ReservationID{apptest.ID(1)}) {
		t.Errorf("the next invocation: got %+v, want reservation 1 reminded", run)
	}
}

// One run reminds 100 reservations at most, the earliest first, and says
// that it stopped at the limit; the next run reminds the rest. To know
// whether others wait, the run asks the store for one more than it reminds.
func TestRemindOrganizersStopsAtTheLimit(t *testing.T) {
	t.Parallel()
	const perRun = 100
	if app.RemindersPerRun != perRun {
		t.Errorf("a run reminds %d at most, want %d", app.RemindersPerRun, perRun)
	}
	for _, tc := range []struct {
		due     int
		atLimit bool
	}{
		{perRun, false},
		{perRun + 1, true},
		{perRun + 2, true},
	} {
		f := newFixture(t)
		var all []domain.Reservation
		for i := range tc.due {
			// Each in a room of its own, so that none overlaps another; the
			// later ones start later.
			start := soon(10, 15)
			if i >= perRun {
				start = soon(10, 30)
			}
			all = append(all, reservationOf(uint64(i+1), domain.RoomID{0xc, byte(i)}, start, domain.StatusConfirmed))
		}
		stored(t, f.store, all...)
		var limits []int
		asked := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
			st.Reservations = dueAsked{ReservationStore: st.Reservations, limits: &limits}
			return st
		}}
		reminders := app.NewReminders(asked, f.store.Mapping(), f.clock)
		run := remind(t, reminders, invocation())
		if len(run.Reminded) != perRun || run.AtLimit != tc.atLimit {
			t.Errorf("%d due: got %d reminded, at the limit %v; want %d, %v", tc.due, len(run.Reminded), run.AtLimit, perRun, tc.atLimit)
		}
		if run.Reminded[0] != apptest.ID(1) || run.Reminded[perRun-1] != apptest.ID(perRun) {
			t.Errorf("%d due: the run reminded %v first and %v last, want the earliest", tc.due, run.Reminded[0], run.Reminded[perRun-1])
		}
		rest := remind(t, reminders, invocation())
		if len(rest.Reminded) != tc.due-perRun || rest.AtLimit {
			t.Errorf("%d due: the next run reminded %d, at the limit %v; want the %d left", tc.due, len(rest.Reminded), rest.AtLimit, tc.due-perRun)
		}
		if !slices.Equal(limits, []int{perRun + 1, perRun + 1}) {
			t.Errorf("%d due: the runs asked the store for %v reservations, want %d each", tc.due, limits, perRun+1)
		}
	}
}

// When one reminder fails, the run stores nothing, the fact of the
// invocation included, so that the invocation comes again; a store that
// fails fails the run too.
func TestARunOfRemindersThatFailsStoresNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store,
		reservationOf(1, roomA.ID, soon(10, 15), domain.StatusConfirmed),
		reservationOf(2, roomB.ID, soon(10, 30), domain.StatusConfirmed),
	)
	noCase := errors.New("the domain event has no case")
	reminders := app.NewReminders(f.store, &failingAt{EventMapping: f.store.Mapping(), n: 2, err: noCase}, f.clock)
	run, err := reminders.RemindOrganizers(t.Context(), invocation())
	var business *app.Error
	if !errors.Is(err, noCase) || errors.As(err, &business) || run.Outcome != 0 || run.Reminded != nil {
		t.Errorf("got %+v and %v, want the failure of the mapping alone", run, err)
	}
	wantEvents(t, f.store)
	if f.store.Facts() != 0 {
		t.Errorf("the inbox holds %d facts, want none", f.store.Facts())
	}
	wantVersions(t, f, map[domain.ReservationID]app.Version{apptest.ID(1): 1, apptest.ID(2): 1})

	broken := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
		st.Reservations = dueFails{ReservationStore: st.Reservations}
		return st
	}}
	failing := app.NewReminders(broken, f.store.Mapping(), f.clock)
	if _, err := failing.RemindOrganizers(t.Context(), invocation()); !errors.Is(err, errBroken) {
		t.Errorf("got %v, want the failure of the store", err)
	}
}

// A store that selects a reservation that is not due, as a wrong query
// would, fails the run with the refusal of the domain, and stores nothing.
func TestARunOfRemindersFailsOnAReservationThatIsNotDue(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store,
		reservationOf(1, roomA.ID, soon(10, 15), domain.StatusConfirmed),
		reservationOf(2, roomB.ID, soon(10, 30), domain.StatusCancelled),
	)
	wrong := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
		st.Reservations = dueAlso{ReservationStore: st.Reservations, also: apptest.ID(2)}
		return st
	}}
	reminders := app.NewReminders(wrong, f.store.Mapping(), f.clock)
	run, err := reminders.RemindOrganizers(t.Context(), invocation())
	if err == nil || !strings.Contains(err.Error(), apptest.ID(2).String()+": the reservation is cancelled") || run.Outcome != 0 {
		t.Errorf("got %+v and %v, want the refusal to remind the cancelled reservation", run, err)
	}
	wantEvents(t, f.store)
	wantVersions(t, f, map[domain.ReservationID]app.Version{apptest.ID(1): 1, apptest.ID(2): 1})
	if f.store.Facts() != 0 {
		t.Errorf("the inbox holds %d facts, want none", f.store.Facts())
	}
}

// When the try that RunJob keeps is not the one that ran the work, as after
// a commit that met a conflict, and a second delivery of the invocation
// committed meanwhile, the run reports the outcome of the try that was kept,
// and nothing of the try that was rolled back.
func TestARunOfRemindersReportsTheTryThatWasKept(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store, reservationOf(1, roomA.ID, soon(10, 15), domain.StatusConfirmed))
	reminders := app.NewReminders(handledAfterATry{Store: f.store}, f.store.Mapping(), f.clock)
	run := remind(t, reminders, invocation())
	if run.Outcome != job.HandledBefore || run.Reminded != nil || run.AtLimit {
		t.Errorf("got %+v, want the invocation handled before, and nothing reminded", run)
	}
	wantEvents(t, f.store)
}

// An organizer cancels a due reservation while the run reminds: its first
// write meets a conflict, and the next run finds the reservation cancelled,
// and reminds of the other alone. The result is that of the run that
// committed.
func TestARunOfRemindersRunsAgainAfterAConflict(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store,
		reservationOf(1, roomA.ID, soon(10, 15), domain.StatusConfirmed),
		reservationOf(2, roomB.ID, soon(10, 30), domain.StatusConfirmed),
	)
	f.store.Meanwhile(func(st app.Stores) error {
		_, err := st.Reservations.Update(t.Context(), reservationOf(1, roomA.ID, soon(10, 15), domain.StatusCancelled), 1, now)
		return err
	})
	reminders := app.NewReminders(f.store, f.store.Mapping(), f.clock)
	var run app.ReminderRun
	var err error
	if n := runs(f.store, func() { run, err = reminders.RemindOrganizers(t.Context(), invocation()) }); n != 2 {
		t.Errorf("the run ran %d functions, want 2", n)
	}
	b := reminderEvent(apptest.ID(2), soon(10, 30))
	b.Room = roomB.ID
	if err != nil || run.Outcome != job.Ran || !slices.Equal(run.Reminded, []domain.ReservationID{apptest.ID(2)}) {
		t.Errorf("got %+v and %v, want reservation 2 alone reminded", run, err)
	}
	wantEvents(t, f.store, b)
}
