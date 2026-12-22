//go:build integration

package postgres_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
)

// jobName returns the name of a job that no other test uses: the locks of
// jobs are shared by every schema of the database, and the tests of other
// packages run at the same time.
func jobName() string {
	return "test-" + strings.ToLower(rand.Text())
}

// invocation returns a new invocation of the job of the context.
func invocation(contextName, name string) job.Invocation {
	return job.Invocation{
		Context:       contextName,
		Job:           name,
		ScheduledTime: time.Now().UTC().Truncate(time.Second),
		Fact:          event.Fact{ID: uuid.New(), EventID: uuid.New(), EventType: job.Type(contextName, name)},
	}
}

// runJob runs the invocation with RunJob, with work as its work.
func (i *inbox) runJob(ctx context.Context, inv job.Invocation, work func(pgx.Tx) error) (job.Outcome, error) {
	return postgres.RunJob(ctx, i.db, tx, i.record, inv, work)
}

// effectOf is the work of a job: it writes the fact of its invocation to
// effects.
func effectOf(ctx context.Context, inv job.Invocation) func(pgx.Tx) error {
	return func(tx pgx.Tx) error { return effect(ctx, tx, inv.Fact) }
}

// running starts a run of the invocation whose work waits until the test
// lets it go, and returns once the work holds the lock of the job; the
// function that it returns lets the work go, and returns how the run ended.
func (i *inbox) running(t *testing.T, inv job.Invocation) func() (job.Outcome, error) {
	t.Helper()
	inside := make(chan struct{})
	release := make(chan struct{})
	type ended struct {
		outcome job.Outcome
		err     error
	}
	done := make(chan ended, 1)
	go func() {
		outcome, err := i.runJob(context.Background(), inv, func(tx pgx.Tx) error {
			close(inside)
			<-release
			return effect(context.Background(), tx, inv.Fact)
		})
		done <- ended{outcome, err}
	}()
	select {
	case <-inside:
	case e := <-done:
		t.Fatalf("the run ended before its work: %v, %v", e.outcome, e.err)
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not reach its work within 10 seconds")
	}
	var once bool
	finish := func() (job.Outcome, error) {
		if !once {
			once = true
			close(release)
		}
		e := <-done
		return e.outcome, e.err
	}
	t.Cleanup(func() {
		if !once {
			_, _ = finish()
		}
	})
	return finish
}

// The test of every job runs it twice (TPL-0036): a second delivery of one
// invocation is dropped by the inbox.
func TestRunJobRunsAnInvocationOnce(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	inv := invocation("test", jobName())
	for n, want := range []job.Outcome{job.Ran, job.HandledBefore} {
		outcome, err := in.runJob(ctx, inv, effectOf(ctx, inv))
		if err != nil || outcome != want {
			t.Fatalf("delivery %d: RunJob = %v, %v; want %v", n+1, outcome, err, want)
		}
	}
	if got := in.stored(t, "effects"); len(got) != 1 || got[0] != inv.Fact.EventID {
		t.Errorf("the effects are %v, want the one of the invocation", got)
	}
	if got := in.stored(t, "inbox"); len(got) != 1 {
		t.Errorf("the inbox holds %d records, want 1", len(got))
	}
}

// A run while another holds the lock of the job does nothing and ends without
// an error (TPL-0036). Its invocation is handled all the same, so a second
// delivery of it does nothing either, and the next invocation works.
func TestARunWhileTheLockIsTakenDoesNothing(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	name := jobName()
	first := invocation("test", name)
	finish := in.running(t, first)

	late := invocation("test", name)
	for n, want := range []job.Outcome{job.LockTaken, job.HandledBefore} {
		outcome, err := in.runJob(ctx, late, effectOf(ctx, late))
		if err != nil || outcome != want {
			t.Fatalf("delivery %d while the lock is taken: RunJob = %v, %v; want %v", n+1, outcome, err, want)
		}
	}
	if outcome, err := finish(); err != nil || outcome != job.Ran {
		t.Fatalf("the run that held the lock: RunJob = %v, %v; want ran", outcome, err)
	}

	next := invocation("test", name)
	if outcome, err := in.runJob(ctx, next, effectOf(ctx, next)); err != nil || outcome != job.Ran {
		t.Fatalf("the next invocation: RunJob = %v, %v; want ran", outcome, err)
	}
	got := in.stored(t, "effects")
	if len(got) != 2 || got[0] != first.Fact.EventID || got[1] != next.Fact.EventID {
		t.Errorf("the effects are %v, want those of the first and of the next invocation", got)
	}
	if got := in.stored(t, "inbox"); len(got) != 3 {
		t.Errorf("the inbox holds %d records, want one for each invocation", len(got))
	}
}

// The lock is the lock of one job of one context: another job, and the job of
// the same name of another context, run beside it.
func TestTheLockIsThatOfOneJob(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	name := jobName()
	finish := in.running(t, invocation("test", name))
	for _, other := range []job.Invocation{invocation("test", jobName()), invocation("other", name)} {
		if outcome, err := in.runJob(ctx, other, effectOf(ctx, other)); err != nil || outcome != job.Ran {
			t.Errorf("%s of %s beside the run: RunJob = %v, %v; want ran", other.Job, other.Context, outcome, err)
		}
	}
	if outcome, err := finish(); err != nil || outcome != job.Ran {
		t.Errorf("the run: RunJob = %v, %v; want ran", outcome, err)
	}
}

// A conflict runs the whole function again, the record and the lock with it;
// another error rolls the record back, so that the invocation comes again.
func TestRunJobRunsAgainAfterAConflict(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	inv := invocation("test", jobName())
	tries := 0
	outcome, err := in.runJob(ctx, inv, func(tx pgx.Tx) error {
		tries++
		if tries == 1 {
			return fmt.Errorf("the row moved: %w", postgres.ErrConflict)
		}
		return effect(ctx, tx, inv.Fact)
	})
	if err != nil || outcome != job.Ran || tries != 2 {
		t.Fatalf("RunJob = %v, %v after %d tries; want ran after 2", outcome, err, tries)
	}

	failing := invocation("test", jobName())
	failure := errors.New("the work failed")
	if outcome, err := in.runJob(ctx, failing, func(pgx.Tx) error { return failure }); !errors.Is(err, failure) || outcome != 0 {
		t.Fatalf("RunJob = %v, %v; want the failure and no outcome", outcome, err)
	}
	if outcome, err := in.runJob(ctx, failing, effectOf(ctx, failing)); err != nil || outcome != job.Ran {
		t.Errorf("the invocation after a failure: RunJob = %v, %v; want ran", outcome, err)
	}
	if got := in.stored(t, "inbox"); len(got) != 2 {
		t.Errorf("the inbox holds %d records, want one for each invocation that ran", len(got))
	}
}

// A job that runs longer than one transaction holds the lock for its run
// with HoldJobLock: under the same key as RunJob, so that neither form runs
// beside the other.
func TestHoldJobLockHoldsTheLockOfTheJobForTheRun(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	name := jobName()

	var inside []string
	held, err := postgres.HoldJobLock(ctx, in.db, "test", name, func(ctx context.Context) error {
		inside = append(inside, "run")
		again, err := postgres.HoldJobLock(ctx, in.db, "test", name, func(context.Context) error {
			inside = append(inside, "a second run")
			return nil
		})
		if err != nil || again {
			t.Errorf("a second HoldJobLock during the run = %v, %v; want false", again, err)
		}
		inv := invocation("test", name)
		if outcome, err := in.runJob(ctx, inv, effectOf(ctx, inv)); err != nil || outcome != job.LockTaken {
			t.Errorf("RunJob during the run = %v, %v; want lock taken", outcome, err)
		}
		return nil
	})
	if err != nil || !held || strings.Join(inside, ", ") != "run" {
		t.Fatalf("HoldJobLock = %v, %v and ran %q; want the run alone", held, err, inside)
	}

	finish := in.running(t, invocation("test", name))
	if held, err := postgres.HoldJobLock(ctx, in.db, "test", name, func(context.Context) error { return nil }); err != nil || held {
		t.Errorf("HoldJobLock during a run of RunJob = %v, %v; want false", held, err)
	}
	if _, err := finish(); err != nil {
		t.Fatal(err)
	}

	failure := errors.New("the work failed")
	if held, err := postgres.HoldJobLock(ctx, in.db, "test", name, func(context.Context) error { return failure }); !held || !errors.Is(err, failure) {
		t.Errorf("HoldJobLock = %v, %v; want the failure of the run", held, err)
	}
	// The lock went back after the failure.
	if held, err := postgres.HoldJobLock(ctx, in.db, "test", name, func(context.Context) error { return nil }); err != nil || !held {
		t.Errorf("HoldJobLock after a run = %v, %v; want the lock", held, err)
	}
}

// A job of the way Task runs under the lock that job.RunTask holds with
// JobLock, for the whole run, across the transactions of its work: two runs
// at the same moment work once, and both end well, with the status 0; a run
// after them works again (TPL-0036).
func TestATaskRunsUnderTheLockOfTheDatabase(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	name := jobName()
	lock := postgres.JobLock(in.db)
	logger := slog.New(slog.DiscardHandler)

	started, release := make(chan struct{}), make(chan struct{})
	var runs atomic.Int32
	work := func(ctx context.Context) error {
		for range 2 {
			if err := postgres.Run(ctx, in.db, tx, func(tx pgx.Tx) error {
				return effect(ctx, tx, event.Fact{ID: uuid.New(), EventID: uuid.New()})
			}); err != nil {
				return err
			}
		}
		return nil
	}
	jobs := map[string]job.Handler{name: func(ctx context.Context, _ job.Invocation) (job.Outcome, error) {
		if runs.Add(1) == 1 {
			close(started)
			<-release
		}
		return job.Ran, work(ctx)
	}}
	first := make(chan error, 1)
	go func() { first <- job.RunTask(context.Background(), "test", name, jobs, lock, logger) }()
	select {
	case <-started:
	case err := <-first:
		t.Fatalf("the first run ended before its work: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the first run did not reach its work within 10 seconds")
	}
	if err := job.RunTask(ctx, "test", name, jobs, lock, logger); err != nil {
		t.Errorf("a run while the lock is taken = %v, want nil", err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("the first run = %v, want nil", err)
	}
	if n := runs.Load(); n != 1 || len(in.stored(t, "effects")) != 2 {
		t.Fatalf("two runs at the same moment worked %d times, with %d effects; want once, with 2", n, len(in.stored(t, "effects")))
	}
	if err := job.RunTask(ctx, "test", name, jobs, lock, logger); err != nil || runs.Load() != 2 {
		t.Errorf("a run after the others = %v, and %d runs; want nil, and 2", err, runs.Load())
	}

	// A use case that runs its work through RunJob finds the lock taken by
	// its own run: the task fails, and RunJob refuses the invocation of a
	// task, which has no fact.
	jobs[name] = func(ctx context.Context, inv job.Invocation) (job.Outcome, error) {
		if _, err := in.runJob(ctx, inv, effectOf(ctx, inv)); err == nil || !strings.Contains(err.Error(), "has no fact") {
			t.Errorf("RunJob with the invocation of a task = %v, want a refusal", err)
		}
		return in.runJob(ctx, invocation("test", name), effectOf(ctx, inv))
	}
	if err := job.RunTask(ctx, "test", name, jobs, lock, logger); err == nil || !strings.Contains(err.Error(), "without RunJob") {
		t.Errorf("a task whose use case runs through RunJob = %v, want an error", err)
	}
}
