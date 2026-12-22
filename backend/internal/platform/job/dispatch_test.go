package job_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
)

// dispatcher returns the handler of Dispatch for Reservation with the job
// remind-organizers, whose run ends with outcome and err, and the invocations
// that the job got, the events that the handler of events got, and the log.
func dispatcher(outcome job.Outcome, err error) (event.Handler, *[]job.Invocation, *[]event.Envelope, *bytes.Buffer) {
	var invocations []job.Invocation
	var events []event.Envelope
	var log bytes.Buffer
	handle := job.Dispatch("reservation", map[string]job.Handler{
		"remind-organizers": func(_ context.Context, inv job.Invocation) (job.Outcome, error) {
			invocations = append(invocations, inv)
			return outcome, err
		},
	}, func(_ context.Context, e event.Envelope) error {
		events = append(events, e)
		return nil
	}, slog.New(slog.NewTextHandler(&log, nil)))
	return handle, &invocations, &events, &log
}

func parsed(t *testing.T, contextName, name string) event.Envelope {
	t.Helper()
	e, err := job.Parse(message(t, contextName, name, scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestTheMessageOfAJobGoesToItsHandler(t *testing.T) {
	for outcome, want := range map[job.Outcome]string{
		job.Ran:           `msg="the job ran"`,
		job.HandledBefore: "handled before, so the job did not run again",
		job.LockTaken:     "held its lock, so this run did nothing; the next invocation does the work",
	} {
		t.Run(outcome.String(), func(t *testing.T) {
			handle, invocations, events, log := dispatcher(outcome, nil)
			e := parsed(t, "reservation", "remind-organizers")
			if err := handle(t.Context(), e); err != nil {
				t.Fatalf("handle = %v, want nil", err)
			}
			inv, _ := job.InvocationOf(e)
			if len(*invocations) != 1 || (*invocations)[0] != inv || len(*events) != 0 {
				t.Errorf("the job got %+v and the events %d envelopes, want the invocation %+v alone", *invocations, len(*events), inv)
			}
			line := log.String()
			for _, field := range []string{want, "job=remind-organizers", "scheduled_time=" + scheduled, "fact_id=" + e.FactID.String()} {
				if !strings.Contains(line, field) {
					t.Errorf("the log does not say %q:\n%s", field, line)
				}
			}
		})
	}
}

func TestAnEventGoesToTheHandlerOfTheEvents(t *testing.T) {
	handle, invocations, events, log := dispatcher(job.Ran, nil)
	e := event.Envelope{Type: event.Type("facility", "RoomRetired", 1)}
	if err := handle(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	if len(*events) != 1 || (*events)[0].Type != e.Type || len(*invocations) != 0 || log.Len() != 0 {
		t.Errorf("the events got %+v and the job %+v, want the event alone, and no line", *events, *invocations)
	}

	none := job.Dispatch("reservation", nil, nil, slog.New(slog.DiscardHandler))
	if err := none(t.Context(), e); err == nil || !strings.Contains(err.Error(), "consumes no events") {
		t.Errorf("a context without events handles an event: %v", err)
	}
}

func TestTheMessageOfAnUnknownJobEndsInTheDeadLetterQueue(t *testing.T) {
	for name, e := range map[string]event.Envelope{
		"a job that the list lacks": parsed(t, "reservation", "expire-holds"),
		"a job of another context":  parsed(t, "facility", "remind-organizers"),
	} {
		t.Run(name, func(t *testing.T) {
			handle, invocations, events, _ := dispatcher(job.Ran, nil)
			err := handle(t.Context(), e)
			if !errors.Is(err, job.ErrUnknownJob) || !strings.Contains(err.Error(), e.Type) {
				t.Errorf("handle = %v, want ErrUnknownJob for %s", err, e.Type)
			}
			if len(*invocations) != 0 || len(*events) != 0 {
				t.Error("an unknown job went to a handler")
			}
		})
	}
}

func TestARunThatFailedComesAgain(t *testing.T) {
	failure := errors.New("the database is down")
	handle, _, _, log := dispatcher(0, failure)
	err := handle(t.Context(), parsed(t, "reservation", "remind-organizers"))
	if !errors.Is(err, failure) || !strings.Contains(err.Error(), "job remind-organizers, scheduled for "+scheduled) {
		t.Errorf("handle = %v, want the failure with the job and its time", err)
	}
	if log.Len() != 0 {
		t.Errorf("a failed run wrote a line of its own; the consumer writes it:\n%s", log)
	}

	handle, _, _, _ = dispatcher(0, nil)
	if err := handle(t.Context(), parsed(t, "reservation", "remind-organizers")); err == nil {
		t.Error("a run without an outcome passed")
	}
}
