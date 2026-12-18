package logging

// The names of the fields of a line that TPL-0035 fixes, in the table of
// "The fields of a log". The searches and the dashboards of a project depend
// on them, so every line of the backend names these fields by the constants
// here, and no line calls one of them by another name: the linter sloglint
// refuses a key that is not in snake case, and the near misses of these
// names, such as user_id for actor_id or result for outcome (.golangci.yml).
const (
	// TraceIDKey holds the id of the trace of the line, in lower case
	// hexadecimal, as W3C Trace Context writes it. A problem calls the id of
	// the trace by the same name. Traced writes it.
	TraceIDKey = "trace_id"
	// SpanIDKey holds the id of the span of the line, in lower case
	// hexadecimal. Traced writes it.
	SpanIDKey = "span_id"
	// ServiceKey names the process, such as "reservation" or
	// "reservation-relay": the name of the service of its traces and its
	// metrics too. New writes it into every line.
	ServiceKey = "service"
	// EventIDKey holds the id of the envelope of an integration event that
	// the line is about, which a relay publishes or a consumer handles
	// (TPL-0031).
	EventIDKey = "event_id"
	// EventTypeKey holds the type of that envelope, such as
	// "reservation.ReservationConfirmed.v1".
	EventTypeKey = "event_type"
	// FactIDKey holds the id of the fact that the envelope reports, which
	// every envelope of the fact carries (TPL-0031).
	FactIDKey = "fact_id"
	// ActorKindKey says who acts: a person, or the process of a context
	// (TPL-0030). Its values are ActorPerson and ActorProcess.
	ActorKindKey = "actor_kind"
	// ActorIDKey holds the id of the person who acts, as the token names
	// the person, or the name of the context whose process acts. It never
	// holds an email address.
	ActorIDKey = "actor_id"
	// UseCaseKey names the use case of the line, such as "BookRoom".
	UseCaseKey = "use_case"
	// OutcomeKey says how the use case ended: OutcomeSucceeded,
	// OutcomeRefused, or OutcomeFailed.
	OutcomeKey = "outcome"
)

// AggregateIDKey holds the id of what a use case changed, such as the
// reservation that it booked or cancelled, or the room that it registered:
// the line of a use case carries it next to the fields of the table, and a
// person finds the lines of one aggregate by it. The table of TPL-0035 does
// not name the field, and the semantic conventions of OpenTelemetry have
// none for it.
const AggregateIDKey = "aggregate_id"

// The values of ActorKindKey. They are the kinds of the caller of a token
// (apitoken.CallerKind): the caller of a request is the actor of the use
// cases that it runs (TPL-0030).
const (
	ActorPerson  = "person"
	ActorProcess = "process"
)

// The values of OutcomeKey.
const (
	// OutcomeSucceeded: the use case did what it was asked.
	OutcomeSucceeded = "succeeded"
	// OutcomeRefused: a rule of the domain or an authorization said no, a
	// problem of the caller's making.
	OutcomeRefused = "refused"
	// OutcomeFailed: the system could not do it, such as when the database
	// or another context did not answer.
	OutcomeFailed = "failed"
)
