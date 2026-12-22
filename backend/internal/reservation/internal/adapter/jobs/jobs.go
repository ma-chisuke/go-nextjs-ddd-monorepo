// Package jobs holds the handlers of the jobs of Reservation: the scheduled
// work that a schedule of EventBridge Scheduler starts, through a message to
// the queue of Reservation, and that its consumer runs (TPL-0036). Each
// handler takes an invocation of its job, which platform/job made of the
// message, and calls a use case in the words of Reservation, as the process
// of the context (TPL-0030). The list of the jobs, which names each with its
// handler, is in cmd/reservation.
package jobs

import (
	"context"
	"errors"
	"log/slog"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// process is the actor of every use case that a handler calls: the process
// of Reservation, which runs its jobs (TPL-0030).
var process = domain.ProcessActor("reservation")

// RemindOrganizers is the use case of the job remind-organizers, as
// module.go hands it over: through usecase.Change, it writes the line of
// who did what, with the fact of the invocation (TPL-0035).
type RemindOrganizers func(context.Context, app.RemindOrganizersInput) (app.ReminderRun, error)

// NewRemindOrganizers returns the handler of the job remind-organizers. It
// runs the use case for the invocation, and logs each reservation whose
// organizer the run reminded, and a run that stopped at the limit of a run
// (app.RemindersPerRun), on logger. How the run ended, the use case says
// (job.Outcome); platform/job logs it. An error of the use case is the error
// of the handler: the invocation then comes again, and after the last
// attempt waits in the dead-letter queue of Reservation. It fails without
// the use case or a logger.
func NewRemindOrganizers(remind RemindOrganizers, logger *slog.Logger) (job.Handler, error) {
	if remind == nil {
		return nil, errors.New("reservation jobs: the handler of remind-organizers needs its use case")
	}
	if logger == nil {
		return nil, errors.New("reservation jobs: the handler of remind-organizers needs a logger")
	}
	return func(ctx context.Context, inv job.Invocation) (job.Outcome, error) {
		run, err := remind(ctx, app.RemindOrganizersInput{Actor: process, Invocation: inv})
		if err != nil {
			return 0, err
		}
		for _, id := range run.Reminded {
			logger.InfoContext(ctx, "the organizer of a reservation that starts soon is due a reminder",
				slog.String("reservation_id", id.String()))
		}
		if run.AtLimit {
			logger.InfoContext(ctx, "the run stopped at the limit of reminders in a run; the others wait for the next run",
				slog.String(job.JobKey, inv.Job), slog.Int("limit", app.RemindersPerRun))
		}
		return run.Outcome, nil
	}, nil
}
