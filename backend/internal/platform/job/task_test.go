package job_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// tryLock stands for the lock of a job in the database: a run takes it, or
// finds it taken and does not wait, as HoldJobLock does. failures is how
// often it fails to take the lock before it works, as a database that
// resumes from a pause does.
type tryLock struct {
	mu       sync.Mutex
	held     bool
	failures int
	takes    []string
}

func (l *tryLock) lock(ctx context.Context, contextName, name string, fn func(context.Context) error) (bool, error) {
	l.mu.Lock()
	l.takes = append(l.takes, contextName+"/"+name)
	if l.failures > 0 {
		l.failures--
		l.mu.Unlock()
		return false, errors.New("the database does not answer")
	}
	if l.held {
		l.mu.Unlock()
		return false, nil
	}
	l.held = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.held = false
		l.mu.Unlock()
	}()
	return true, fn(ctx)
}

// task returns the handler of the job close-the-day of Reservation, which
// ends with outcome and err after work, and the invocations that it got.
func task(outcome job.Outcome, err error, work func()) (map[string]job.Handler, *[]job.Invocation) {
	var mu sync.Mutex
	var invocations []job.Invocation
	return map[string]job.Handler{
		"close-the-day": func(_ context.Context, inv job.Invocation) (job.Outcome, error) {
			mu.Lock()
			invocations = append(invocations, inv)
			mu.Unlock()
			work()
			return outcome, err
		},
	}, &invocations
}

func logger(log *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(log, nil))
}

func TestATaskRunsItsJobOnceUnderTheLockOfTheJob(t *testing.T) {
	lock := &tryLock{}
	jobs, invocations := task(job.Ran, nil, func() {})
	var log bytes.Buffer
	before := time.Now().UTC().Truncate(time.Second)
	if err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, lock.lock, logger(&log)); err != nil {
		t.Fatalf("RunTask = %v, want nil: the status 0", err)
	}
	after := time.Now().UTC()
	if len(*invocations) != 1 || strings.Join(lock.takes, " ") != "reservation/close-the-day" {
		t.Fatalf("the job got %+v under the locks %v, want one invocation under the lock of the job", *invocations, lock.takes)
	}
	inv := (*invocations)[0]
	if inv.Context != "reservation" || inv.Job != "close-the-day" || inv.Fact != (event.Fact{}) {
		t.Errorf("the invocation is %+v, want the job of Reservation without a fact", inv)
	}
	if inv.ScheduledTime.Before(before) || inv.ScheduledTime.After(after) || inv.ScheduledTime.Location() != time.UTC ||
		!inv.ScheduledTime.Equal(inv.ScheduledTime.Truncate(time.Second)) {
		t.Errorf("the invocation starts at %v, want the start of the run in whole seconds of UTC, from %v to %v", inv.ScheduledTime, before, after)
	}
	line := log.String()
	for _, field := range []string{`msg="the job ran"`, "job=close-the-day", "scheduled_time=" + inv.ScheduledTime.Format(time.RFC3339)} {
		if !strings.Contains(line, field) {
			t.Errorf("the log does not say %q:\n%s", field, line)
		}
	}
	if strings.Contains(line, "fact_id") {
		t.Errorf("the log names a fact, and a task has none:\n%s", line)
	}
}

// The run of a task is one span of a new trace, which the handler of the job
// works in, and which says whether the run failed.
func TestATaskRunsInASpanOfItsOwn(t *testing.T) {
	telemetrytest.Install()
	for _, tc := range []struct {
		name string
		err  error
		want codes.Code
	}{
		{name: "a run that works", want: codes.Unset},
		{name: "a run that fails", err: errors.New("the work failed"), want: codes.Error},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock := &tryLock{}
			var inHandler trace.SpanContext
			jobs := map[string]job.Handler{
				"close-the-day": func(ctx context.Context, _ job.Invocation) (job.Outcome, error) {
					inHandler = trace.SpanContextFromContext(ctx)
					return job.Ran, tc.err
				},
			}
			var log bytes.Buffer
			outside, parent := telemetrytest.Start(t, "what came before the run")
			err := job.RunTask(outside, "reservation", "close-the-day", jobs, lock.lock, logger(&log))
			parent.End()
			if (err != nil) != (tc.err != nil) {
				t.Fatalf("RunTask = %v, want an error: %t", err, tc.err != nil)
			}
			if !inHandler.IsValid() {
				t.Fatal("the handler of the job ran in no span")
			}
			if inHandler.TraceID() == parent.SpanContext().TraceID() {
				t.Error("the run continues the trace of what came before it, want a new trace")
			}
			spans := telemetrytest.Named(inHandler.TraceID(), "run reservation.job.close-the-day")
			if len(spans) != 1 {
				t.Fatalf("the trace of the handler has %d spans named after the run of the job, want 1", len(spans))
			}
			if spans[0].SpanContext.SpanID() != inHandler.SpanID() {
				t.Error("the handler ran in another span than that of the run")
			}
			if spans[0].Status.Code != tc.want {
				t.Errorf("the status of the span is %v, want %v", spans[0].Status.Code, tc.want)
			}
		})
	}
}

func TestATaskThatRunsTwiceWorksTwice(t *testing.T) {
	// A second start of the task for one invocation runs the job again: a
	// job is safe to run twice, and decides by its clock what to do.
	lock := &tryLock{}
	jobs, invocations := task(job.Ran, nil, func() {})
	var log bytes.Buffer
	for range 2 {
		if err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, lock.lock, logger(&log)); err != nil {
			t.Fatalf("RunTask = %v, want nil", err)
		}
	}
	if len(*invocations) != 2 || strings.Count(log.String(), `msg="the job ran"`) != 2 {
		t.Errorf("two runs one after the other gave %d invocations and the log\n%s\nwant two runs", len(*invocations), log.String())
	}
}

func TestATaskWhileTheLockIsTakenEndsWellAndDoesNothing(t *testing.T) {
	lock := &tryLock{}
	started, release := make(chan struct{}), make(chan struct{})
	jobs, invocations := task(job.Ran, nil, func() {
		close(started)
		<-release
	})
	var log bytes.Buffer
	first := make(chan error, 1)
	go func() {
		first <- job.RunTask(t.Context(), "reservation", "close-the-day", jobs, lock.lock, slog.New(slog.DiscardHandler))
	}()
	<-started
	// The second run, at the same moment: the first holds the lock.
	if err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, lock.lock, logger(&log)); err != nil {
		t.Errorf("RunTask while the lock is taken = %v, want nil: the status 0", err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Errorf("the first run = %v, want nil", err)
	}
	if len(*invocations) != 1 {
		t.Errorf("the job ran %d times, want once", len(*invocations))
	}
	line := log.String()
	for _, field := range []string{"held its lock, so this run did nothing; the next invocation does the work", "job=close-the-day", "scheduled_time="} {
		if !strings.Contains(line, field) {
			t.Errorf("the log of the second run does not say %q:\n%s", field, line)
		}
	}
	if strings.Contains(line, "the job ran") {
		t.Errorf("the second run says that the job ran:\n%s", line)
	}
}

func TestATaskWhoseWorkFailsEndsWithAnError(t *testing.T) {
	failure := errors.New("the report could not be written")
	jobs, _ := task(job.Ran, failure, func() {})
	var log bytes.Buffer
	err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, (&tryLock{}).lock, logger(&log))
	if !errors.Is(err, failure) || !strings.Contains(err.Error(), "job close-the-day, started at ") {
		t.Errorf("RunTask = %v, want the error of the work, with the job: a status other than 0", err)
	}
	if strings.Contains(log.String(), "the job ran") {
		t.Errorf("a run that failed says that the job ran:\n%s", log.String())
	}
	if !strings.Contains(log.String(), `level=ERROR msg="the job failed" job=close-the-day scheduled_time=`) ||
		!strings.Contains(log.String(), `error="job close-the-day, started at `) {
		t.Errorf("a run that failed writes no line of its failure, with the job and the error:\n%s", log.String())
	}
}

func TestATaskWhoseUseCaseRanThroughRunJobFails(t *testing.T) {
	// RunJob takes the lock of the job in a transaction, and finds it taken
	// by the run itself: such a job would never work, and must not end well.
	for _, outcome := range []job.Outcome{job.LockTaken, job.HandledBefore, 0} {
		t.Run(outcome.String(), func(t *testing.T) {
			jobs, _ := task(outcome, nil, func() {})
			var log bytes.Buffer
			err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, (&tryLock{}).lock, logger(&log))
			if err == nil || !strings.Contains(err.Error(), "without RunJob") {
				t.Errorf("RunTask = %v, want an error that names RunJob", err)
			}
			if strings.Contains(log.String(), "the job ran") {
				t.Errorf("the log says that the job ran:\n%s", log.String())
			}
		})
	}
}

func TestATaskOfAJobThatTheCommandLacksFails(t *testing.T) {
	lock := &tryLock{}
	jobs, _ := task(job.Ran, nil, func() {})
	err := job.RunTask(t.Context(), "reservation", "open-the-day", jobs, lock.lock, slog.New(slog.DiscardHandler))
	if !errors.Is(err, job.ErrUnknownJob) || !strings.Contains(err.Error(), "open-the-day") {
		t.Errorf("RunTask = %v, want ErrUnknownJob for open-the-day", err)
	}
	if len(lock.takes) != 0 {
		t.Errorf("an unknown job took the locks %v, want none", lock.takes)
	}
}

func TestATaskTriesAgainToTakeTheLock(t *testing.T) {
	job.PauseBetweenLocks(t, time.Millisecond)
	lock := &tryLock{failures: job.LockAttempts - 1}
	jobs, invocations := task(job.Ran, nil, func() {})
	var log bytes.Buffer
	if err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, lock.lock, logger(&log)); err != nil {
		t.Fatalf("RunTask = %v, want nil after %d attempts", err, job.LockAttempts)
	}
	if len(lock.takes) != job.LockAttempts || len(*invocations) != 1 {
		t.Errorf("the run took the lock %d times and ran %d times, want %d and 1", len(lock.takes), len(*invocations), job.LockAttempts)
	}
	if n := strings.Count(log.String(), "the lock of the job could not be taken; the run tries again"); n != job.LockAttempts-1 {
		t.Errorf("the log says %d times that the run tries again, want %d:\n%s", n, job.LockAttempts-1, log.String())
	}
}

func TestATaskThatNeverGetsTheLockFails(t *testing.T) {
	job.PauseBetweenLocks(t, time.Millisecond)
	lock := &tryLock{failures: job.LockAttempts}
	jobs, invocations := task(job.Ran, nil, func() {})
	err := job.RunTask(t.Context(), "reservation", "close-the-day", jobs, lock.lock, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "the database does not answer") {
		t.Errorf("RunTask = %v, want the error of the lock", err)
	}
	if len(lock.takes) != job.LockAttempts || len(*invocations) != 0 {
		t.Errorf("the run took the lock %d times and ran %d times, want %d and 0", len(lock.takes), len(*invocations), job.LockAttempts)
	}
}

func TestATaskThatIsStoppedWhileItWaitsForTheLockFails(t *testing.T) {
	job.PauseBetweenLocks(t, time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	lock := &tryLock{failures: 1}
	jobs, invocations := task(job.Ran, nil, func() {})
	done := make(chan error, 1)
	go func() {
		done <- job.RunTask(ctx, "reservation", "close-the-day", jobs, lock.lock, slog.New(slog.DiscardHandler))
	}()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("RunTask = %v, want the cancellation of SIGTERM", err)
	}
	if len(*invocations) != 0 {
		t.Errorf("the job ran %d times, want never", len(*invocations))
	}
}
