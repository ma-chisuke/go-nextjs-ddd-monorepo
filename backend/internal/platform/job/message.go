package job

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// The message of a job of the way Queue (TPL-0036).
//
// Scheduler sends the input of the schedule as the body of the message, and
// fills in it the context attributes that its documentation names, such as
// <aws.scheduler.scheduled-time>, the time for which the schedule invoked
// its target ("Adding context attributes in EventBridge Scheduler"). It
// computes nothing else, so the message cannot carry a UUID of its own. The
// module infra/modules/job-schedules therefore writes the part of the
// envelope that is fixed for a job, and the time; Parse derives the rest,
// here and nowhere else, so that every job of every context gets its fact in
// the same way:
//
//	the schedule writes   specversion, source /contexts/<context>,
//	                      type <context>.job.<name>, subject <name>,
//	                      time <aws.scheduler.scheduled-time>,
//	                      datacontenttype, and the data {}
//	Parse derives         factid, from the type and the time: one fact for
//	                      one invocation, however often Scheduler and SQS
//	                      deliver it; id, from the same, since a retry of
//	                      Scheduler sends the envelope of the same invocation
//	                      again; and sequence, the time in seconds since 1970,
//	                      so that the invocations of a job compare in the
//	                      order of their times
//
// Both ids are UUIDs version 5, named in the namespace below, where the ids
// of events are version 7 (TPL-0012): an id that must come out the same at
// every delivery cannot hold the moment at which it was made. The message has
// no traceparent, so the consumer handles it in a new trace.
//
// The template of the input is infra/modules/job-schedules/message.json.tftpl;
// the tests of this package fill it as Scheduler does, and parse it.

// typeForm is the form of the type of the message of a job, with the
// context and the name of the job in its groups.
var typeForm = regexp.MustCompile(`^([a-z][a-z0-9]*(?:-[a-z0-9]+)*)\.job\.([a-z][a-z0-9]*(?:-[a-z0-9]+)*)$`)

// namespace is the namespace of the UUIDs that Parse derives. It never
// changes: a new namespace would give a delivered invocation a new fact.
var namespace = uuid.MustParse("6f0d3c52-8a4e-4b7f-9d21-5c3e7a90b184")

// Type returns the type of the messages of a job, such as
// "reservation.job.remind-organizers". The type of an event has the name of
// the event in UpperCamelCase and a version at its end, so the two never
// meet.
func Type(contextName, name string) string {
	return contextName + ".job." + name
}

// split returns the context and the name of the job of a type, and whether
// the type is that of a job.
func split(eventType string) (contextName, name string, ok bool) {
	m := typeForm.FindStringSubmatch(eventType)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// Parse reads the body of a message of a queue: the message of a job, which
// it completes as above and validates, or an envelope of an event, which
// event.Parse reads. It refuses the message of a job that carries an id, a
// factid, or a sequence of its own, whose source is not its context, or
// whose subject is not its name.
func Parse(raw []byte) (event.Envelope, error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return event.Envelope{}, fmt.Errorf("event: not an envelope: %w", err)
	}
	contextName, name, ok := split(head.Type)
	if !ok {
		return event.Parse(raw)
	}
	var e event.Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return event.Envelope{}, fmt.Errorf("job: not the message of a job: %w", err)
	}
	var problems []error
	if e.ID != uuid.Nil || e.FactID != uuid.Nil || e.Sequence != "" {
		problems = append(problems, errors.New("the message carries an id, a factid, or a sequence, which the consumer derives"))
	}
	if want := event.Source(contextName); e.Source != want {
		problems = append(problems, fmt.Errorf("source is %q, want %q", e.Source, want))
	}
	if e.Subject != name {
		problems = append(problems, fmt.Errorf("subject is %q, want the name of the job, %q", e.Subject, name))
	}
	if e.Time.IsZero() {
		problems = append(problems, errors.New("time is missing"))
	}
	if len(problems) > 0 {
		return event.Envelope{}, fmt.Errorf("job: invalid message of the job %s: %w", e.Type, errors.Join(problems...))
	}
	e.Time = e.Time.UTC()
	scheduled := e.Type + " " + e.Time.Format(time.RFC3339Nano)
	e.FactID = uuid.NewSHA1(namespace, []byte("fact "+scheduled))
	e.ID = uuid.NewSHA1(namespace, []byte("envelope "+scheduled))
	e.Sequence = event.Sequence(e.Time.Unix())
	e.TraceParent = ""
	if err := e.Validate(); err != nil {
		return event.Envelope{}, fmt.Errorf("job: %w", err)
	}
	return e, nil
}

// InvocationOf returns the invocation that the envelope of a job, which
// Parse returned, is, and whether e is such an envelope.
func InvocationOf(e event.Envelope) (Invocation, bool) {
	contextName, name, ok := split(e.Type)
	if !ok {
		return Invocation{}, false
	}
	return Invocation{Context: contextName, Job: name, ScheduledTime: e.Time, Fact: e.Fact()}, true
}
