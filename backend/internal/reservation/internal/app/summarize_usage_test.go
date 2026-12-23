package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// utc returns hour:minute in UTC on the given day of November 2026.
func utc(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, time.UTC)
}

// nightly is when the run of the tests started: 18:00 UTC on 18 November,
// 03:00 in Tokyo on the 19th, the time of the schedule of the job. The run
// summarizes the seven days from 11 November up to the day of the run.
var nightly = utc(18, 18, 0)

// summarize runs SummarizeUsage as the process of Reservation, for a run
// that started at startedAt, and fails the test on an error.
func summarize(t *testing.T, summaries *app.UsageSummaries, startedAt time.Time) app.UsageSummary {
	t.Helper()
	done, err := summaries.SummarizeUsage(t.Context(), app.SummarizeUsageInput{Actor: process, StartedAt: startedAt})
	if err != nil {
		t.Fatal(err)
	}
	return done
}

// wantUsage fails the test unless the store keeps the usage, each row
// written by the run that started at the time that it names.
func wantUsage(t *testing.T, store *apptest.Store, want ...apptest.Usage) {
	t.Helper()
	if got := store.Usage(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the usage is\n%v\nwant\n%v", got, want)
	}
}

// usageOf returns the usage of the room on the day, with the time of the
// run that wrote it.
func usageOf(room domain.RoomID, day time.Time, reservations, minutes int, summarizedAt time.Time) apptest.Usage {
	return apptest.Usage{
		RoomUsage:    domain.RoomUsage{Room: room, Day: day, Reservations: reservations, Minutes: minutes},
		SummarizedAt: summarizedAt,
	}
}

// usageReservations are the reservations of the tests of the usage, in the
// rooms A and B: two of room A on 17 November, the second from 23:00 to 01:00
// UTC; a cancelled one of room B that day; one of room B on the day of the
// run, which is not over; one of room B at the first moment of the seven
// days; and one of room A that starts the moment before them.
func usageReservations() []domain.Reservation {
	return []domain.Reservation{
		reservationOf(1, roomA.ID, domain.Period{Start: utc(17, 9, 0), End: utc(17, 10, 0)}, domain.StatusConfirmed),
		reservationOf(2, roomA.ID, domain.Period{Start: utc(17, 23, 0), End: utc(18, 1, 0)}, domain.StatusConfirmed),
		reservationOf(3, roomB.ID, domain.Period{Start: utc(17, 10, 0), End: utc(17, 11, 0)}, domain.StatusCancelled),
		reservationOf(4, roomB.ID, domain.Period{Start: utc(18, 9, 0), End: utc(18, 10, 0)}, domain.StatusConfirmed),
		reservationOf(5, roomB.ID, domain.Period{Start: utc(11, 0, 0), End: utc(11, 0, 30)}, domain.StatusConfirmed),
		reservationOf(6, roomA.ID, domain.Period{Start: utc(10, 23, 45), End: utc(11, 1, 0)}, domain.StatusConfirmed),
	}
}

// A run summarizes the seven days before the day on which it started. Each
// confirmed reservation counts whole in the day of UTC of its start, also
// the one that ends after midnight; the cancelled one counts nowhere; and
// neither does the one of the day of the run, which is not over, nor the one
// that starts before the seven days.
func TestSummarizeUsage(t *testing.T) {
	t.Parallel()
	if app.UsageDays != 7 {
		t.Errorf("a run summarizes %d days, want 7", app.UsageDays)
	}
	f := newFixture(t)
	stored(t, f.store, usageReservations()...)
	summaries := app.NewUsageSummaries(f.store)

	done := summarize(t, summaries, nightly)
	want := app.UsageSummary{From: utc(11, 0, 0), Until: utc(18, 0, 0), Written: 2}
	if done != want {
		t.Errorf("got %+v, want %+v", done, want)
	}
	wantUsage(t, f.store,
		usageOf(roomB.ID, utc(11, 0, 0), 1, 30, nightly),
		usageOf(roomA.ID, utc(17, 0, 0), 2, 60+120, nightly),
	)
	wantEvents(t, f.store)
}

// The test of a job runs it twice (TPL-0036): a second run writes the same
// rows, and changes none of them. A run two nights later, after a lost
// night, summarizes the day that the lost run would have, and keeps the rows
// of the days before its seven.
func TestSummarizeUsageTwice(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store, usageReservations()...)
	summaries := app.NewUsageSummaries(f.store)
	summarize(t, summaries, nightly)

	if again := summarize(t, summaries, nightly.Add(time.Minute)); again.Written != 0 || again.Removed != 0 {
		t.Errorf("a second run: got %+v, want nothing written and nothing removed", again)
	}
	wantUsage(t, f.store,
		usageOf(roomB.ID, utc(11, 0, 0), 1, 30, nightly),
		usageOf(roomA.ID, utc(17, 0, 0), 2, 180, nightly),
	)

	late := nightly.Add(48 * time.Hour)
	done := summarize(t, summaries, late)
	if want := (app.UsageSummary{From: utc(13, 0, 0), Until: utc(20, 0, 0), Written: 1}); done != want {
		t.Errorf("a run after a lost night: got %+v, want %+v", done, want)
	}
	wantUsage(t, f.store,
		usageOf(roomB.ID, utc(11, 0, 0), 1, 30, nightly),
		usageOf(roomA.ID, utc(17, 0, 0), 2, 180, nightly),
		usageOf(roomB.ID, utc(18, 0, 0), 1, 60, late),
	)
}

// A cancellation after a run changes the usage of its day at the next run:
// the row of a day with other confirmed reservations takes the new numbers,
// and the row of a day without one goes.
func TestSummarizeUsageAfterACancellation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store, usageReservations()...)
	summaries := app.NewUsageSummaries(f.store)
	summarize(t, summaries, nightly)
	err := f.store.Run(t.Context(), func(st app.Stores) error {
		for _, r := range []domain.Reservation{usageReservations()[1], usageReservations()[4]} {
			cancelled, _, err := r.CancelForRetiredRoom(r.Period().Start, now)
			if err != nil {
				return err
			}
			if _, err := st.Reservations.Update(t.Context(), cancelled, 1, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	later := nightly.Add(time.Hour)
	if done := summarize(t, summaries, later); done.Written != 1 || done.Removed != 1 {
		t.Errorf("got %+v, want one row changed and one removed", done)
	}
	wantUsage(t, f.store, usageOf(roomA.ID, utc(17, 0, 0), 1, 60, later))
}

// usageFails is a store of the usage that does not answer.
type usageFails struct{ app.UsageStore }

func (usageFails) Summarize(context.Context, time.Time, time.Time, time.Time) (app.UsageWrites, error) {
	return app.UsageWrites{}, errBroken
}

// A store that fails fails the run, which stores nothing.
func TestASummaryThatFailsStoresNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store, usageReservations()...)
	broken := withStores{Store: f.store, wrap: func(st app.Stores) app.Stores {
		st.Usage = usageFails{UsageStore: st.Usage}
		return st
	}}
	done, err := app.NewUsageSummaries(broken).SummarizeUsage(t.Context(), app.SummarizeUsageInput{Actor: process, StartedAt: nightly})
	if !errors.Is(err, errBroken) || done != (app.UsageSummary{}) {
		t.Errorf("got %+v and %v, want the failure of the store alone", done, err)
	}
	wantUsage(t, f.store)
}

// Another transaction commits while the run writes: its write meets a
// conflict, and the run writes again. The result is that of the run that
// committed.
func TestASummaryRunsAgainAfterAConflict(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	stored(t, f.store, usageReservations()...)
	f.store.Meanwhile(func(st app.Stores) error {
		_, err := st.Usage.Summarize(t.Context(), utc(17, 0, 0), utc(18, 0, 0), nightly.Add(-time.Hour))
		return err
	})
	summaries := app.NewUsageSummaries(f.store)
	var done app.UsageSummary
	if n := runs(f.store, func() { done = summarize(t, summaries, nightly) }); n != 2 {
		t.Errorf("the run ran %d functions, want 2", n)
	}
	// The other transaction wrote the row of 17 November first, with the
	// same numbers: the run that committed wrote that of the 11th alone.
	if want := (app.UsageSummary{From: utc(11, 0, 0), Until: utc(18, 0, 0), Written: 1}); done != want {
		t.Errorf("got %+v, want %+v", done, want)
	}
	wantUsage(t, f.store,
		usageOf(roomB.ID, utc(11, 0, 0), 1, 30, nightly),
		usageOf(roomA.ID, utc(17, 0, 0), 2, 180, nightly.Add(-time.Hour)),
	)
}
