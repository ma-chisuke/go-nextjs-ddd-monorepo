package job

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
)

// The keys of the line that Dispatch writes after each run of a job, beside
// the fields of TPL-0035.
const (
	// JobKey names the job, such as "remind-organizers".
	JobKey = "job"
	// ScheduledTimeKey holds the time for which the schedule invoked the
	// job, in RFC 3339.
	ScheduledTimeKey = "scheduled_time"
)

// Dispatch returns the handler of the consumer of a context that runs jobs of
// the way Queue: the message of a job of the context goes to the handler of
// that job in jobs, by its name, and every other envelope to events, the
// handler of the events that the context consumes. A message of a job that
// jobs lacks, or of a job of another context, is an error that wraps
// ErrUnknownJob, so that it ends in the dead-letter queue of the context.
//
// After each run, Dispatch writes one line with the job, the time for which
// it was scheduled, and the fact of the invocation, which says how the run
// ended: a run that found the lock of the job taken ended at once, without an
// error, and the line says so (TPL-0036). The use case of the job writes its
// own line, of who did what (TPL-0035).
func Dispatch(contextName string, jobs map[string]Handler, events event.Handler, logger *slog.Logger) event.Handler {
	return func(ctx context.Context, e event.Envelope) error {
		inv, ok := InvocationOf(e)
		if !ok {
			if events == nil {
				return fmt.Errorf("job: the context %s consumes no events, and %s is no job", contextName, e.Type)
			}
			return events(ctx, e)
		}
		handle := jobs[inv.Job]
		if inv.Context != contextName || handle == nil {
			return fmt.Errorf("job: %w: %s, in the context %s", ErrUnknownJob, e.Type, contextName)
		}
		outcome, err := handle(ctx, inv)
		if err != nil {
			return fmt.Errorf("job %s, scheduled for %s: %w", inv.Job, inv.ScheduledTime.Format(time.RFC3339), err)
		}
		attrs := []slog.Attr{
			slog.String(JobKey, inv.Job),
			slog.String(ScheduledTimeKey, inv.ScheduledTime.Format(time.RFC3339)),
			slog.String(logging.FactIDKey, inv.Fact.ID.String()),
		}
		switch outcome {
		case Ran:
			logger.LogAttrs(ctx, slog.LevelInfo, "the job ran", attrs...)
		case HandledBefore:
			logger.LogAttrs(ctx, slog.LevelInfo, "the invocation of the job was handled before, so the job did not run again", attrs...)
		case LockTaken:
			logger.LogAttrs(ctx, slog.LevelInfo, "another run of the job held its lock, so this run did nothing; the next invocation does the work", attrs...)
		default:
			return errors.New("job " + inv.Job + ": the handler reported no outcome")
		}
		return nil
	}
}
