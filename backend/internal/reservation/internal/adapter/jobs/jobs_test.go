package jobs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// invocation is an invocation of remind-organizers.
var invocation = job.Invocation{
	Context: "reservation", Job: "remind-organizers", ScheduledTime: time.Date(2026, time.December, 23, 1, 5, 0, 0, time.UTC),
	Fact: event.Fact{ID: uuid.New(), EventID: uuid.New(), EventType: "reservation.job.remind-organizers"},
}

// runWith hands the invocation to the handler over a use case that answers
// run and err, and returns the input of the use case, the outcome, what the
// handler logged, and the error.
func runWith(t *testing.T, run app.ReminderRun, err error) (app.RemindOrganizersInput, job.Outcome, string, error) {
	t.Helper()
	var got app.RemindOrganizersInput
	var log bytes.Buffer
	handler, newErr := NewRemindOrganizers(func(_ context.Context, in app.RemindOrganizersInput) (app.ReminderRun, error) {
		got = in
		return run, err
	}, slog.New(slog.NewJSONHandler(&log, nil)))
	if newErr != nil {
		t.Fatal(newErr)
	}
	outcome, handleErr := handler(t.Context(), invocation)
	return got, outcome, log.String(), handleErr
}

// The handler runs the use case as the process of Reservation, for the
// invocation, and logs each reservation that the run reminded.
func TestTheHandlerOfRemindOrganizers(t *testing.T) {
	t.Parallel()
	a, b := domain.ReservationID{0xa}, domain.ReservationID{0xb}
	in, outcome, log, err := runWith(t, app.ReminderRun{Outcome: job.Ran, Reminded: []domain.ReservationID{a, b}}, nil)
	if err != nil || outcome != job.Ran {
		t.Fatalf("got %v and %v, want a run", outcome, err)
	}
	if !in.Actor.IsProcess() || in.Actor.ID() != "reservation" || in.Invocation != invocation {
		t.Errorf("the use case got %+v, want the invocation, by the process of Reservation", in)
	}
	for _, id := range []domain.ReservationID{a, b} {
		if !strings.Contains(log, `"reservation_id":"`+id.String()+`"`) {
			t.Errorf("the log does not name reservation %v:\n%s", id, log)
		}
	}
	if strings.Contains(log, "limit") {
		t.Errorf("the log says that the run stopped at the limit:\n%s", log)
	}
}

// A run that stopped at the limit says so in the log, with the job.
func TestTheHandlerSaysThatTheRunStoppedAtTheLimit(t *testing.T) {
	t.Parallel()
	_, _, log, err := runWith(t, app.ReminderRun{Outcome: job.Ran, AtLimit: true}, nil)
	if err != nil || !strings.Contains(log, "the run stopped at the limit") ||
		!strings.Contains(log, `"job":"remind-organizers"`) || !strings.Contains(log, `"limit":100`) {
		t.Errorf("got %v and the log\n%s\nwant the limit in the log", err, log)
	}
}

// The handler passes on what the use case says of the run, and its error.
func TestTheHandlerPassesOnTheOutcomeAndTheError(t *testing.T) {
	t.Parallel()
	for _, want := range []job.Outcome{job.HandledBefore, job.LockTaken} {
		if _, got, _, err := runWith(t, app.ReminderRun{Outcome: want}, nil); got != want || err != nil {
			t.Errorf("got %v and %v, want %v", got, err, want)
		}
	}
	broken := errors.New("the database went away")
	if _, _, _, err := runWith(t, app.ReminderRun{}, broken); !errors.Is(err, broken) {
		t.Errorf("got %v, want the error of the use case", err)
	}
}

// A handler without its use case, or without a logger, does not start.
func TestTheHandlerNeedsItsUseCaseAndALogger(t *testing.T) {
	t.Parallel()
	if _, err := NewRemindOrganizers(nil, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("the handler started without its use case")
	}
	remind := func(context.Context, app.RemindOrganizersInput) (app.ReminderRun, error) {
		return app.ReminderRun{}, nil
	}
	if _, err := NewRemindOrganizers(remind, nil); err == nil {
		t.Error("the handler started without a logger")
	}
}

// run is a run of summarize-usage, as job.RunTask hands it over: the time at
// which it started, and no fact.
var run = job.Invocation{Context: "reservation", Job: "summarize-usage", ScheduledTime: time.Date(2026, time.December, 23, 18, 0, 0, 0, time.UTC)}

// The handler runs the use case as the process of Reservation, for the time
// at which the run started, logs the days that it summarized with the rows
// that it wrote and deleted, and reports a run.
func TestTheHandlerOfSummarizeUsage(t *testing.T) {
	t.Parallel()
	var got app.SummarizeUsageInput
	var log bytes.Buffer
	handler, err := NewSummarizeUsage(func(_ context.Context, in app.SummarizeUsageInput) (app.UsageSummary, error) {
		got = in
		return app.UsageSummary{
			From: time.Date(2026, time.December, 16, 0, 0, 0, 0, time.UTC), Until: time.Date(2026, time.December, 23, 0, 0, 0, 0, time.UTC),
			Written: 12, Removed: 3,
		}, nil
	}, slog.New(slog.NewJSONHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := handler(t.Context(), run)
	if err != nil || outcome != job.Ran {
		t.Fatalf("got %v and %v, want a run", outcome, err)
	}
	if !got.Actor.IsProcess() || got.Actor.ID() != "reservation" || !got.StartedAt.Equal(run.ScheduledTime) {
		t.Errorf("the use case got %+v, want the time of the run, by the process of Reservation", got)
	}
	for _, field := range []string{`"first_day":"2026-12-16"`, `"last_day":"2026-12-22"`, `"rows_written":12`, `"rows_removed":3`} {
		if !strings.Contains(log.String(), field) {
			t.Errorf("the log lacks %s:\n%s", field, log.String())
		}
	}
}

// The handler fails with the error of the use case, and reports no run.
func TestTheHandlerOfSummarizeUsageFailsWithItsUseCase(t *testing.T) {
	t.Parallel()
	broken := errors.New("the database went away")
	var log bytes.Buffer
	handler, err := NewSummarizeUsage(func(context.Context, app.SummarizeUsageInput) (app.UsageSummary, error) {
		return app.UsageSummary{}, broken
	}, slog.New(slog.NewJSONHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if outcome, err := handler(t.Context(), run); !errors.Is(err, broken) || outcome != 0 {
		t.Errorf("got %v and %v, want the error of the use case and no outcome", outcome, err)
	}
	if log.Len() != 0 {
		t.Errorf("a run that failed logged a summary:\n%s", log.String())
	}
}

// A handler of summarize-usage without its use case, or without a logger,
// does not start.
func TestTheHandlerOfSummarizeUsageNeedsItsUseCaseAndALogger(t *testing.T) {
	t.Parallel()
	if _, err := NewSummarizeUsage(nil, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("the handler started without its use case")
	}
	summarize := func(context.Context, app.SummarizeUsageInput) (app.UsageSummary, error) {
		return app.UsageSummary{}, nil
	}
	if _, err := NewSummarizeUsage(summarize, nil); err == nil {
		t.Error("the handler started without a logger")
	}
}
