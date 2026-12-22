// Package job holds what every job of every context shares: a piece of work
// of one context that a schedule of Amazon EventBridge Scheduler starts
// (TPL-0036).
//
// The command of a context knows its jobs by name, in one List. The unit of
// the context names the same jobs, each with its schedule and its way
// (infra/live/_units/contexts/<context>.jobs.json), and the module
// context-service creates the schedules; lint-arch fails when the two lists
// differ (rule job-list).
//
// A job of the way Queue runs in the consumer of its context: Scheduler sends
// a message to the queue of the context, the consumer reads it with Parse,
// which completes the envelope, and Dispatch hands it to the Handler of the
// job. The handler runs the use case of the job as the process of its
// context, and the use case runs its work through postgres.RunJob, which
// records the fact of the invocation in the inbox of the context and takes
// the lock of the job in the same transaction (lint-arch rule job-lock).
//
// A job of the way Task runs as a task of its own: Scheduler starts a task of
// ECS whose command is the mode job of the command of the context, which
// calls RunTask with the name of the job. RunTask holds the lock of the job
// for the whole run, runs the handler of the job once, and ends: the process
// exits with the status 0 when the work is done or another run held the
// lock, and with another status when the work failed.
//
// A job takes no data beyond its name and the time for which it was
// scheduled: what it works on, it reads from the database of its context. So
// a job has no schema in contracts/.
package job

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// Way is how a schedule starts a job (TPL-0036).
type Way string

// The ways of a job. The unit of a context names the way of each job with the
// same word.
const (
	// Queue: Scheduler sends a message to the queue of the context, and its
	// consumer runs the job, for work that ends in seconds and runs often.
	// One run ends well inside the visibility timeout of the queue.
	Queue Way = "queue"
	// Task: Scheduler starts a task of ECS of its own for each run, whose
	// command is the mode job of the command of the context (RunTask), for
	// work that takes long or runs rarely, such as once a day. Such a job
	// calls no API of another context: the contexts call each other by the
	// names of ECS Service Connect, which serves only the tasks that services
	// create, and a task that Scheduler starts belongs to no service
	// ("Service Connect doesn't support the following: ... Standalone tasks",
	// Amazon ECS Service Connect components, read on 2026-12-23). A job that
	// calls one takes the way Queue, whose consumer is a task of a service.
	Task Way = "task"
)

// nameForm is the form of the name of a job and of a context: lowercase
// letters and digits in words joined by single hyphens, starting with a
// letter, as the module context-service accepts them.
var nameForm = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// Job is one job that the command of a context knows: its name, its way, and
// how the command makes its handler from what the context needs, D.
type Job[D any] struct {
	// Name names the job, such as "remind-organizers": the key of the job in
	// the unit of the context, and the name of its schedule.
	Name string
	// Way is how the schedule starts the job.
	Way Way
	// New makes the handler of the job.
	New func(D) (Handler, error)
}

// List is the jobs of the command of a context. The command declares it once,
// as a literal whose elements name each job with a string and its way with
// one of the constants of Way, so that lint-arch reads it without running the
// command.
type List[D any] []Job[D]

// Handlers makes the handler of each job of the list whose way is way, by its
// name. It refuses a list with a name that is not in the form of a name, a
// name that comes twice, a way that the platform does not know, or a job
// without New, and returns the error of a New that failed.
func (l List[D]) Handlers(way Way, deps D) (map[string]Handler, error) {
	handlers := map[string]Handler{}
	seen := map[string]bool{}
	for _, j := range l {
		switch {
		case !nameForm.MatchString(j.Name):
			return nil, fmt.Errorf("job: the name %q is not in lowercase letters, digits, and single hyphens", j.Name)
		case seen[j.Name]:
			return nil, fmt.Errorf("job: the job %s comes twice in the list", j.Name)
		case j.Way != Queue && j.Way != Task:
			return nil, fmt.Errorf("job: the job %s has the way %q, and the platform knows the ways %q and %q alone", j.Name, j.Way, Queue, Task)
		case j.New == nil:
			return nil, fmt.Errorf("job: the job %s has no New", j.Name)
		}
		seen[j.Name] = true
		if j.Way != way {
			continue
		}
		h, err := j.New(deps)
		if err != nil {
			return nil, fmt.Errorf("job: %s: %w", j.Name, err)
		}
		handlers[j.Name] = h
	}
	return handlers, nil
}

// Invocation is one invocation of a job: the job, the time for which its
// schedule invoked it, and the fact that the invocation is, which the inbox
// of the context records once however often the invocation is delivered
// (TPL-0031).
//
// The invocation of a job of the way Task is the run that RunTask starts.
// infra/modules/job-schedules gives the schedule of such a job no input:
// EcsParameters of the API of Scheduler has no member for the command or the
// environment of a container, and the documentation does not say what the
// Input of a target does for ECS. So the task does not learn the time for
// which it was scheduled: ScheduledTime is the time at which the run
// started, and Fact is zero, because nothing records the invocation in the
// inbox. A second start of the task for one invocation runs the job again:
// the lock that RunTask holds keeps two runs from working at once, and a job
// is safe to run twice.
type Invocation struct {
	// Context names the context of the job, such as "reservation".
	Context string
	// Job names the job, such as "remind-organizers".
	Job string
	// ScheduledTime is the time for which the schedule invoked the job, in
	// whole seconds; for a job of the way Task, the time at which its run
	// started. A job decides by its clock, not by this time: an
	// invocation that waited in the queue, such as during a night outside
	// the working hours of an environment (TPL-0034), does the work of now.
	ScheduledTime time.Time
	// Fact is the fact of the invocation, made from the job and the
	// scheduled time (Parse): every delivery of the invocation carries it.
	// It is zero for a job of the way Task.
	Fact event.Fact
}

// Handler runs one invocation of a job, and reports how the run ended. It
// returns nil when the run is over, also when it did nothing because the
// invocation was handled before or the lock of the job was taken: the
// message is then gone. On an error the message comes again, as an event
// does whose handler failed, and after the attempts that the queue allows it
// moves to the dead-letter queue of the context.
//
// The handler of a job of the way Task runs while RunTask holds the lock of
// the job, and reports Ran when the work is done: its use case does the work
// in transactions of its own, without RunJob, whose lock RunTask holds
// already. On an error the task ends with a status other than 0, which the
// rule of the failed jobs sends to the topic of the alarms (TPL-0035).
type Handler func(ctx context.Context, inv Invocation) (Outcome, error)

// Outcome is how one run of a job ended.
type Outcome int

// The outcomes of a run.
const (
	// Ran: the run did the work of the job, and recorded the fact of its
	// invocation with it.
	Ran Outcome = iota + 1
	// HandledBefore: the inbox held the fact of the invocation already, so
	// the run did nothing: a run of the same invocation did the work, or
	// found the lock taken.
	HandledBefore
	// LockTaken: another run of the job held its lock, so this run did
	// nothing. It recorded the fact of its invocation all the same: the
	// invocation is handled, and does not come again, and the next
	// invocation does the work, because a job decides by its clock what
	// there is to do.
	LockTaken
)

// String writes the outcome in words, for the log.
func (o Outcome) String() string {
	switch o {
	case Ran:
		return "ran"
	case HandledBefore:
		return "handled before"
	case LockTaken:
		return "lock taken"
	}
	return fmt.Sprintf("Outcome(%d)", int(o))
}

// ErrUnknownJob is what the handler of Dispatch returns for a message of a
// job that the command of the context does not run, such as a job of another
// context or one that the list lacks: the message ends in the dead-letter
// queue of the context, where a person finds it, as an event of an unknown
// type does. Such a message means that the schedules and the command
// disagree.
var ErrUnknownJob = errors.New("no job of the command has this name")
