package job_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
)

// deps stands for what a context hands the makers of its handlers.
type deps struct{ name string }

func maker(made *[]string) func(deps) (job.Handler, error) {
	return func(d deps) (job.Handler, error) {
		*made = append(*made, d.name)
		return func(context.Context, job.Invocation) (job.Outcome, error) { return job.Ran, nil }, nil
	}
}

func TestTheListMakesTheHandlerOfEachJob(t *testing.T) {
	var made []string
	list := job.List[deps]{
		{Name: "remind-organizers", Way: job.Queue, New: maker(&made)},
		{Name: "expire-holds", Way: job.Queue, New: maker(&made)},
	}
	handlers, err := list.Handlers(job.Queue, deps{name: "reservation"})
	if err != nil {
		t.Fatal(err)
	}
	if len(handlers) != 2 || handlers["remind-organizers"] == nil || handlers["expire-holds"] == nil {
		t.Errorf("Handlers = %v, want a handler for each job", handlers)
	}
	if strings.Join(made, " ") != "reservation reservation" {
		t.Errorf("the makers got %q, want the deps once each", made)
	}
}

func TestTheListHandsOutTheJobsOfOneWay(t *testing.T) {
	var made []string
	list := job.List[deps]{
		{Name: "remind-organizers", Way: job.Queue, New: maker(&made)},
		{Name: "close-the-day", Way: job.Task, New: maker(&made)},
	}
	for way, want := range map[job.Way]string{job.Queue: "remind-organizers", job.Task: "close-the-day"} {
		handlers, err := list.Handlers(way, deps{name: string(way)})
		if err != nil {
			t.Fatal(err)
		}
		if len(handlers) != 1 || handlers[want] == nil {
			t.Errorf("Handlers(%s) = %v, want the handler of %s alone", way, handlers, want)
		}
	}
	slices.Sort(made)
	if strings.Join(made, " ") != "queue task" {
		t.Errorf("the makers got %q, want each job made for its own way alone", made)
	}
}

func TestAListThatCannotBeRunIsRefused(t *testing.T) {
	var made []string
	ok := job.Job[deps]{Name: "remind-organizers", Way: job.Queue, New: maker(&made)}
	failure := errors.New("no database")
	for name, tc := range map[string]struct {
		list job.List[deps]
		want string
	}{
		"a name in capitals": {job.List[deps]{{Name: "RemindOrganizers", Way: job.Queue, New: ok.New}}, "is not in lowercase"},
		"a name with a hyphen at the end": {
			job.List[deps]{{Name: "remind-", Way: job.Queue, New: ok.New}}, "is not in lowercase",
		},
		"a name twice":       {job.List[deps]{ok, ok}, "comes twice"},
		"another way":        {job.List[deps]{{Name: "report", Way: "lambda", New: ok.New}}, `the way "lambda"`},
		"no way":             {job.List[deps]{{Name: "report", New: ok.New}}, `the way ""`},
		"no maker":           {job.List[deps]{{Name: "report", Way: job.Queue}}, "has no New"},
		"a maker that fails": {job.List[deps]{{Name: "report", Way: job.Queue, New: func(deps) (job.Handler, error) { return nil, failure }}}, "report: no database"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := tc.list.Handlers(job.Queue, deps{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Handlers = %v, want an error that says %q", err, tc.want)
			}
		})
	}
}

func TestTheOutcomesHaveNames(t *testing.T) {
	for outcome, want := range map[job.Outcome]string{
		job.Ran: "ran", job.HandledBefore: "handled before", job.LockTaken: "lock taken", 0: "Outcome(0)",
	} {
		if got := outcome.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", int(outcome), got, want)
		}
	}
}
