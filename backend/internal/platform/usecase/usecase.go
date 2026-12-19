// Package usecase writes the line of a use case that changes something: who
// acted, which use case ran, the id of what it changed, and how it ended
// (TPL-0035). These lines are the record of who did what.
//
// A use case does not write its line itself. The composition of a context,
// its module.go, hands each use case of app to Change, or to
// ChangeWithoutResult for a use case that returns an error alone, which
// writes the line after each call, and each use case that changes nothing to
// Read, which writes none; the adapters call what module.go hands them. The
// rule use-case-line of lint-arch holds that module.go hands over every use
// case, by its own name, so that a new use case cannot go without its line
// unseen.
//
// The line names the actor from the field Actor of the input of the use
// case, which every use case has (TPL-0030, lint-arch rule actor-input), and
// derives the outcome from the error that the use case returns, here and
// nowhere else: none is a success; an error that says, with a method
// Refused, that it is a refusal, is a refusal; any other error, and a panic,
// is a failure. The business errors of a context implement Refused. The
// line is written at the level info whatever the outcome, in the context of
// the call, so it carries the ids of its trace; an error keeps a line of its
// own, which the adapter writes.
package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
)

// Message is the message of the line of a use case.
const Message = "use case"

// Changed names what a use case changed, for its line.
type Changed struct {
	// AggregateID is the id of what the use case changed, or was asked to
	// change, such as the reservation that it booked or cancels; "" when it
	// has none, such as a booking that was refused, or a deletion of what is
	// too old.
	AggregateID string
	// Fact is the fact of the event that the use case handled, when a
	// worker runs it for an event: the line names the envelope, its id, its
	// type, and its fact (TPL-0031). Its zero value names none.
	Fact event.Fact
}

// ID returns the text of an id for Changed.AggregateID: "" for the zero id,
// such as the id of what a refused use case did not make.
func ID[T interface {
	comparable
	String() string
}](id T) string {
	var zero T
	if id == zero {
		return ""
	}
	return id.String()
}

// Actor is what the line reads of the actor of a use case: the type Actor of
// each context has these methods (TPL-0030).
type Actor interface {
	// ID returns the id of the person, or the name of the context whose
	// process acts.
	ID() string
	// IsProcess reports whether the process of a context acts, and not a
	// person.
	IsProcess() bool
}

// refusal is an error by which a use case says no: a rule of the domain or
// an authorization refused what the caller asked, a problem of the caller's
// making. The business errors of a context implement it, and say false for a
// kind that tells of a failure of the system, such as another context that
// does not answer.
type refusal interface {
	Refused() bool
}

// Change returns run as a use case that writes its line after each call:
// name is the name of the use case, such as "BookRoom", and changed tells
// what it changed, from its input and its result; the result is the zero
// value of Out when run returned an error. It panics when In has no field
// Actor whose type has the methods of Actor, which lint-arch forbids
// already (rule actor-input).
func Change[In, Out any](logger *slog.Logger, name string, run func(context.Context, In) (Out, error), changed func(In, Out) Changed) func(context.Context, In) (Out, error) {
	l := newLine[In](logger, name)
	return func(ctx context.Context, in In) (out Out, err error) {
		defer l.recordPanic(ctx, in, func() Changed {
			var zero Out
			return changed(in, zero)
		})
		out, err = run(ctx, in)
		l.write(ctx, in, changed(in, out), err)
		return out, err
	}
}

// ChangeWithoutResult is Change for a use case that returns an error alone,
// such as one that a worker runs for an event.
func ChangeWithoutResult[In any](logger *slog.Logger, name string, run func(context.Context, In) error, changed func(In) Changed) func(context.Context, In) error {
	l := newLine[In](logger, name)
	return func(ctx context.Context, in In) error {
		defer l.recordPanic(ctx, in, func() Changed { return changed(in) })
		err := run(ctx, in)
		l.write(ctx, in, changed(in), err)
		return err
	}
}

// Read returns run as it is: a use case that changes nothing writes no line.
// module.go hands each such use case to Read, so that lint-arch sees that
// none was forgotten.
func Read[F any](run F) F {
	return run
}

// Complete returns an error that names each use case of useCases, a struct
// whose fields are the use cases that an adapter calls, that is nil. The
// adapter checks what module.go hands it, so that a process without one of
// its use cases does not start.
func Complete(useCases any) error {
	v := reflect.ValueOf(useCases)
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("usecase: the use cases are a %s, not a struct of functions", v.Kind())
	}
	var missing []error
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Func && f.IsNil() {
			missing = append(missing, fmt.Errorf("usecase: the use case %s of %s is missing", v.Type().Field(i).Name, v.Type()))
		}
	}
	return errors.Join(missing...)
}

// line writes the lines of one use case.
type line[In any] struct {
	logger *slog.Logger
	name   string
	// actor is the index of the field Actor of In.
	actor []int
}

// actorType is the interface that the type of the field Actor implements.
var actorType = reflect.TypeFor[Actor]()

// newLine returns the writer of the lines of the use case with the name. It
// panics when In has no field Actor of a type with the methods of Actor.
func newLine[In any](logger *slog.Logger, name string) line[In] {
	in := reflect.TypeFor[In]()
	if in.Kind() == reflect.Struct {
		if field, ok := in.FieldByName("Actor"); ok && field.Type.Implements(actorType) {
			return line[In]{logger: logger, name: name, actor: field.Index}
		}
	}
	panic(fmt.Sprintf("usecase: the input %s of the use case %s has no field Actor with the methods ID and IsProcess (TPL-0030)", in, name))
}

// write writes the line of one call of the use case, which returned err.
func (l line[In]) write(ctx context.Context, in In, changed Changed, err error) {
	l.writeOutcome(ctx, in, changed, outcome(err))
}

// recordPanic writes the line of a call that panicked, as a failure, and
// panics again with the same value, so that the server recovers from it as
// it would without the line.
func (l line[In]) recordPanic(ctx context.Context, in In, changed func() Changed) {
	v := recover()
	if v == nil {
		return
	}
	l.writeOutcome(ctx, in, changed(), logging.OutcomeFailed)
	panic(v)
}

// writeOutcome writes the line of one call of the use case.
func (l line[In]) writeOutcome(ctx context.Context, in In, changed Changed, outcome string) {
	actor, _ := reflect.ValueOf(in).FieldByIndex(l.actor).Interface().(Actor)
	kind := logging.ActorPerson
	if actor.IsProcess() {
		kind = logging.ActorProcess
	}
	attrs := []slog.Attr{
		slog.String(logging.UseCaseKey, l.name),
		slog.String(logging.ActorKindKey, kind),
		slog.String(logging.ActorIDKey, actor.ID()),
	}
	if changed.AggregateID != "" {
		attrs = append(attrs, slog.String(logging.AggregateIDKey, changed.AggregateID))
	}
	if fact := changed.Fact; fact != (event.Fact{}) {
		attrs = append(attrs,
			slog.String(logging.EventIDKey, fact.EventID.String()),
			slog.String(logging.EventTypeKey, fact.EventType),
			slog.String(logging.FactIDKey, fact.ID.String()),
		)
	}
	attrs = append(attrs, slog.String(logging.OutcomeKey, outcome))
	l.logger.LogAttrs(ctx, slog.LevelInfo, Message, attrs...)
}

// outcome returns the outcome of a use case that returned err.
func outcome(err error) string {
	if err == nil {
		return logging.OutcomeSucceeded
	}
	var r refusal
	if errors.As(err, &r) && r.Refused() {
		return logging.OutcomeRefused
	}
	return logging.OutcomeFailed
}
