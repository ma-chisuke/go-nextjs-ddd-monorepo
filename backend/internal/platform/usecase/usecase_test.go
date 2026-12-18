package usecase_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// actor is the actor of a context of the tests, as a context declares it.
type actor struct {
	id      string
	process bool
}

func (a actor) ID() string      { return a.id }
func (a actor) IsProcess() bool { return a.process }

// orderInput is the input of the use cases of the tests.
type orderInput struct {
	Actor actor
	Order string
}

// order is the result of a use case of the tests.
type order struct {
	ID string
}

// ruleError is a business error of a context of the tests: a refusal, or,
// with failure, a failure of the system that the context tells apart.
type ruleError struct {
	failure bool
}

func (e *ruleError) Error() string { return "the rules say no" }
func (e *ruleError) Refused() bool { return !e.failure }

var ann = actor{id: "ann"}

// newLogger returns a logger that writes its lines to the buffer.
func newLogger(t *testing.T) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	logger, err := logging.New(&log, "info", "orders")
	if err != nil {
		t.Fatal(err)
	}
	return logger, &log
}

// lines decodes each line of a log.
func lines(t *testing.T, log *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(log.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatalf("a line of the log is no JSON object: %v\n%s", err, line)
		}
		out = append(out, fields)
	}
	return out
}

// placed is what the use cases of the tests changed: the order of the
// result, which a refused or a failed call has none of.
func placed(_ orderInput, o order) usecase.Changed {
	return usecase.Changed{AggregateID: o.ID}
}

// A use case that changes something writes one line at the level info: the
// use case, who acted, what it changed, and its outcome, which follows from
// what it returned, in the trace of the call.
func TestTheLineOfAUseCaseSaysHowItEnded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		err     error
		outcome string
		// aggregate is the id of what the line names.
		aggregate any
	}{
		{"a use case that succeeds", nil, logging.OutcomeSucceeded, "order-1"},
		{"a rule of the domain that says no", &ruleError{}, logging.OutcomeRefused, nil},
		{"a refusal that the use case wrapped", fmt.Errorf("place the order: %w", &ruleError{}), logging.OutcomeRefused, nil},
		{"a business error that tells of a failure", &ruleError{failure: true}, logging.OutcomeFailed, nil},
		{"any other error", errors.New("the database does not answer"), logging.OutcomeFailed, nil},
		{"a canceled call", context.Canceled, logging.OutcomeFailed, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			logger, log := newLogger(t)
			run := func(context.Context, orderInput) (order, error) {
				if tt.err != nil {
					return order{}, tt.err
				}
				return order{ID: "order-1"}, nil
			}
			place := usecase.Change(logger, "PlaceOrder", run, placed)
			ctx, span := telemetrytest.Start(t, "a request")
			defer span.End()
			got, err := place(ctx, orderInput{Actor: ann, Order: "lamp"})
			if !errors.Is(err, tt.err) || (err == nil && got.ID != "order-1") {
				t.Fatalf("the use case returned %v and %v, want what run returned", got, err)
			}
			all := lines(t, log)
			if len(all) != 1 {
				t.Fatalf("the use case wrote %d lines, want 1:\n%s", len(all), log)
			}
			want := map[string]any{
				"level":                "INFO",
				"msg":                  usecase.Message,
				logging.ServiceKey:     "orders",
				logging.TraceIDKey:     span.SpanContext().TraceID().String(),
				logging.SpanIDKey:      span.SpanContext().SpanID().String(),
				logging.UseCaseKey:     "PlaceOrder",
				logging.ActorKindKey:   logging.ActorPerson,
				logging.ActorIDKey:     "ann",
				logging.AggregateIDKey: tt.aggregate,
				logging.OutcomeKey:     tt.outcome,
				logging.EventIDKey:     nil,
				logging.EventTypeKey:   nil,
				logging.FactIDKey:      nil,
				"error":                nil,
				"order":                nil,
			}
			for key, value := range want {
				if all[0][key] != value {
					t.Errorf("the line has %s = %v, want %v:\n%s", key, all[0][key], value, log)
				}
			}
		})
	}
}

// A use case that a worker runs for an event names the process that acts,
// and the envelope of the event; ChangeWithoutResult serves a use case that
// returns an error alone.
func TestTheLineOfAWorkerNamesTheEnvelope(t *testing.T) {
	t.Parallel()
	logger, log := newLogger(t)
	fact := event.Fact{ID: uuid.Must(uuid.NewV7()), EventID: uuid.Must(uuid.NewV7()), EventType: "orders.OrderPlaced.v1"}
	type notifyInput struct {
		Actor actor
		Fact  event.Fact
	}
	notify := usecase.ChangeWithoutResult(logger, "NotifyCustomer",
		func(context.Context, notifyInput) error { return nil },
		func(in notifyInput) usecase.Changed { return usecase.Changed{Fact: in.Fact} })
	if err := notify(t.Context(), notifyInput{Actor: actor{id: "mails", process: true}, Fact: fact}); err != nil {
		t.Fatal(err)
	}
	refused := usecase.ChangeWithoutResult(logger, "NotifyCustomer",
		func(context.Context, notifyInput) error { return &ruleError{} },
		func(in notifyInput) usecase.Changed { return usecase.Changed{Fact: in.Fact} })
	if err := refused(t.Context(), notifyInput{Actor: actor{id: "mails", process: true}, Fact: fact}); err == nil {
		t.Fatal("the use case lost its error")
	}
	all := lines(t, log)
	if len(all) != 2 {
		t.Fatalf("the use cases wrote %d lines, want 2:\n%s", len(all), log)
	}
	for i, outcome := range []string{logging.OutcomeSucceeded, logging.OutcomeRefused} {
		want := map[string]any{
			logging.UseCaseKey:     "NotifyCustomer",
			logging.ActorKindKey:   logging.ActorProcess,
			logging.ActorIDKey:     "mails",
			logging.EventIDKey:     fact.EventID.String(),
			logging.EventTypeKey:   fact.EventType,
			logging.FactIDKey:      fact.ID.String(),
			logging.AggregateIDKey: nil,
			logging.OutcomeKey:     outcome,
		}
		for key, value := range want {
			if all[i][key] != value {
				t.Errorf("line %d has %s = %v, want %v:\n%s", i+1, key, all[i][key], value, log)
			}
		}
	}
}

// A use case that panics writes its line as a failure, and the panic goes
// on to the server, which recovers from it.
func TestAPanicIsAFailure(t *testing.T) {
	t.Parallel()
	logger, log := newLogger(t)
	inputOf := func(in orderInput) usecase.Changed { return usecase.Changed{AggregateID: in.Order} }
	place := usecase.Change(logger, "PlaceOrder", func(context.Context, orderInput) (order, error) { panic("a bug") },
		func(in orderInput, _ order) usecase.Changed { return inputOf(in) })
	notify := usecase.ChangeWithoutResult(logger, "NotifyCustomer", func(context.Context, orderInput) error { panic("a bug") }, inputOf)
	for name, call := range map[string]func(){
		"Change":              func() { _, _ = place(t.Context(), orderInput{Actor: ann, Order: "order-1"}) },
		"ChangeWithoutResult": func() { _ = notify(t.Context(), orderInput{Actor: ann, Order: "order-1"}) },
	} {
		func() {
			defer func() {
				if v := recover(); v != "a bug" {
					t.Errorf("%s: the panic is %v, want the panic of the use case", name, v)
				}
			}()
			call()
		}()
	}
	all := lines(t, log)
	if len(all) != 2 {
		t.Fatalf("the use cases wrote %d lines, want 2:\n%s", len(all), log)
	}
	for _, line := range all {
		if line[logging.OutcomeKey] != logging.OutcomeFailed || line[logging.AggregateIDKey] != "order-1" {
			t.Errorf("the line of a panic is %v, want a failure about order-1", line)
		}
	}
}

// A use case that changes nothing writes no line: Read hands it over as it
// is.
func TestAReadingUseCaseWritesNoLine(t *testing.T) {
	t.Parallel()
	_, log := newLogger(t)
	get := func(context.Context, orderInput) (order, string, error) { return order{ID: "order-1"}, "next", nil }
	read := usecase.Read(get)
	if reflect.ValueOf(read).Pointer() != reflect.ValueOf(get).Pointer() {
		t.Error("Read changed the use case")
	}
	if got, next, err := read(t.Context(), orderInput{Actor: ann}); got.ID != "order-1" || next != "next" || err != nil {
		t.Errorf("the use case returned %v, %q, %v", got, next, err)
	}
	if log.Len() != 0 {
		t.Errorf("a reading use case wrote:\n%s", log)
	}
}

// A use case whose input does not name its actor cannot be handed over: the
// line would not say who acted.
func TestAnInputWithoutAnActorIsRefused(t *testing.T) {
	t.Parallel()
	logger, _ := newLogger(t)
	type noActor struct{ Order string }
	type otherActor struct{ Actor string }
	for name, wire := range map[string]func(){
		"no field Actor": func() {
			usecase.Change(logger, "PlaceOrder", func(context.Context, noActor) (order, error) { return order{}, nil },
				func(noActor, order) usecase.Changed { return usecase.Changed{} })
		},
		"an Actor without the methods": func() {
			usecase.ChangeWithoutResult(logger, "PlaceOrder", func(context.Context, otherActor) error { return nil },
				func(otherActor) usecase.Changed { return usecase.Changed{} })
		},
		"no struct": func() {
			usecase.ChangeWithoutResult(logger, "PlaceOrder", func(context.Context, string) error { return nil },
				func(string) usecase.Changed { return usecase.Changed{} })
		},
	} {
		func() {
			defer func() {
				if v, _ := recover().(string); !strings.Contains(v, "PlaceOrder") || !strings.Contains(v, "Actor") {
					t.Errorf("%s: the wiring panicked with %q, want a panic that names the use case and its actor", name, v)
				}
			}()
			wire()
		}()
	}
}

// An adapter refuses use cases that module.go left out.
func TestCompleteNamesWhatIsMissing(t *testing.T) {
	t.Parallel()
	type useCases struct {
		PlaceOrder  func(context.Context, orderInput) (order, error)
		CancelOrder func(context.Context, orderInput) error
		limit       int
	}
	place := func(context.Context, orderInput) (order, error) { return order{}, nil }
	cancel := func(context.Context, orderInput) error { return nil }
	if err := usecase.Complete(useCases{PlaceOrder: place, CancelOrder: cancel, limit: 20}); err != nil {
		t.Errorf("Complete refused every use case: %v", err)
	}
	err := usecase.Complete(useCases{CancelOrder: cancel})
	if err == nil || !strings.Contains(err.Error(), "PlaceOrder") || strings.Contains(err.Error(), "CancelOrder") {
		t.Errorf("Complete returned %v, want an error that names PlaceOrder alone", err)
	}
	if err := usecase.Complete(useCases{}); err == nil || !strings.Contains(err.Error(), "PlaceOrder") || !strings.Contains(err.Error(), "CancelOrder") {
		t.Errorf("Complete returned %v, want an error that names both", err)
	}
	if err := usecase.Complete(place); err == nil {
		t.Error("Complete took a function for a struct of use cases")
	}
}

// The id of what a use case changed is the text of the id, and nothing when
// it did not make one.
func TestIDLeavesOutTheZeroID(t *testing.T) {
	t.Parallel()
	id := uuid.Must(uuid.NewV7())
	if got := usecase.ID(id); got != id.String() {
		t.Errorf("ID(%s) = %q", id, got)
	}
	if got := usecase.ID(uuid.Nil); got != "" {
		t.Errorf("ID of the zero id = %q, want nothing", got)
	}
}
