package job

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/codes"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
)

// Lock runs fn while it holds the lock of the job name of the context, and
// reports whether it held the lock: when another run holds it, fn does not
// run, and Lock returns false and no error. An error with false means that
// the lock could not be taken, such as for a database that is not reached,
// and fn did not run; an error with true is the error of fn.
// postgres.JobLock returns the lock of the database of a context, which
// HoldJobLock takes (TPL-0036).
type Lock func(ctx context.Context, contextName, name string, fn func(context.Context) error) (bool, error)

// The attempts to take the lock of a job, and the pause between two. The
// database of an environment with working hours pauses when nothing uses it,
// and resumes at the first connection, which can take more than the 30
// seconds that a connection waits (platform/postgres, TPL-0034): a run that
// could not take the lock tries again, before it fails.
const lockAttempts = 3

// lockPause is a variable, so that a test need not wait.
var lockPause = 15 * time.Second

// RunTask runs the job name of the way Task of the context once, as the mode
// job of the command of the context does, and returns when the run is over
// (TPL-0036). jobs are the handlers of the jobs of the way Task, from
// List.Handlers; lock is the lock of the database of the context.
//
// It holds the lock of the job for the whole run, and hands the handler of
// the job an Invocation with the time at which the run started and no fact:
// the schedule of the job gives the task no input, so the task learns no
// time for which it was scheduled (Invocation). It returns nil, and so ends
// the process with the status 0, when the work is done, or when another run
// held the lock: that run does the work, and this one ends at once. It
// returns an error, and so ends the process with another status,
// when the work failed, when the lock could not be taken after lockAttempts
// attempts, when the handler did not report job.Ran, or for a job that jobs
// lacks: the rule of the failed jobs sends each such task to the topic of
// the alarms (TPL-0035). SIGTERM cancels ctx, and a run that it stops fails.
//
// It writes the line that Dispatch writes after each run, with the keys
// JobKey and ScheduledTimeKey, which holds the time at which the run
// started; there is no fact to name. A run that fails writes the line "the
// job failed" at the level error, with the error, which the process also
// returns. The use case of the job writes its own line, of who did what.
//
// The run is one span, which begins a new trace (telemetry.StartRunning):
// the lines of the run carry its ids, the transactions of the job are its
// children, and a run that fails marks it as an error (TPL-0035).
func RunTask(ctx context.Context, contextName, name string, jobs map[string]Handler, lock Lock, logger *slog.Logger) error {
	inv := Invocation{Context: contextName, Job: name, ScheduledTime: time.Now().UTC().Truncate(time.Second)}
	started := inv.ScheduledTime.Format(time.RFC3339)
	attrs := []slog.Attr{slog.String(JobKey, name), slog.String(ScheduledTimeKey, started)}
	ctx, span := telemetry.StartRunning(ctx, Type(contextName, name))
	defer span.End()
	err := runTask(ctx, inv, jobs, lock, logger, attrs)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		logger.LogAttrs(ctx, slog.LevelError, "the job failed", append(attrs, slog.Any("error", err))...)
	}
	return err
}

// runTask is RunTask without the line of a failure.
func runTask(ctx context.Context, inv Invocation, jobs map[string]Handler, lock Lock, logger *slog.Logger, attrs []slog.Attr) error {
	name, started := inv.Job, inv.ScheduledTime.Format(time.RFC3339)
	handle := jobs[name]
	if handle == nil {
		return fmt.Errorf("job: %w: %s, of the way %s, in the context %s", ErrUnknownJob, name, Task, inv.Context)
	}
	var outcome Outcome
	held, err := holdLock(ctx, lock, inv, logger, attrs, func(ctx context.Context) error {
		var err error
		outcome, err = handle(ctx, inv)
		return err
	})
	if err != nil {
		return fmt.Errorf("job %s, started at %s: %w", name, started, err)
	}
	if !held {
		logger.LogAttrs(ctx, slog.LevelInfo, "another run of the job held its lock, so this run did nothing; the next invocation does the work", attrs...)
		return nil
	}
	if outcome != Ran {
		// A use case that ran through RunJob finds the lock taken that this
		// run holds, and would never do its work.
		return fmt.Errorf("job %s, started at %s: the handler reported %q, and a job of the way %s reports %q: "+
			"its use case does the work without RunJob, whose lock the run holds already", name, started, outcome, Task, Ran)
	}
	logger.LogAttrs(ctx, slog.LevelInfo, "the job ran", attrs...)
	return nil
}

// holdLock runs fn under the lock of the job of inv, and tries again to take
// the lock when it could not, before fn ran.
func holdLock(ctx context.Context, lock Lock, inv Invocation, logger *slog.Logger, attrs []slog.Attr,
	fn func(context.Context) error,
) (bool, error) {
	for attempt := 1; ; attempt++ {
		held, err := lock(ctx, inv.Context, inv.Job, fn)
		if held || err == nil || attempt == lockAttempts {
			return held, err
		}
		logger.LogAttrs(ctx, slog.LevelWarn, "the lock of the job could not be taken; the run tries again",
			append(attrs, slog.Int("attempt", attempt), slog.Any("error", err))...)
		select {
		case <-ctx.Done():
			return false, errors.Join(err, ctx.Err())
		case <-time.After(lockPause):
		}
	}
}
