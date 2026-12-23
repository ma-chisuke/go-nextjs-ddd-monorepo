package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// traceParentField is the field of W3C Trace Context that the envelope of an
// event carries in its attribute traceparent (TPL-0031).
const traceParentField = "traceparent"

// TraceParent returns the traceparent of W3C Trace Context of the span of
// ctx, such as "00-4bf92f3577b34da6a3ce929d0e0e4736-b7ad6b7169203331-01", or
// "" when ctx carries no span. The store that records the events of a change
// for the outbox writes it into each envelope, so that the trace of the
// request goes on in the relay and in each consumer.
func TraceParent(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	propagator.Inject(ctx, carrier)
	return carrier.Get(traceParentField)
}

// StartPublishing starts the span in which a relay publishes e, named
// "publish" and the type of e. The span is a child of the span that recorded
// e, which its traceparent names, so the trace of the request that caused the
// event shows when the event left. Each publication carries one event, so it
// has exactly one such parent, and it follows the decision of the sampler on
// the request.
func StartPublishing(ctx context.Context, e event.Envelope) (context.Context, trace.Span) {
	return tracer().Start(continued(ctx, e.TraceParent), "publish "+e.Type,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(eventAttributes(e, semconv.MessagingOperationTypeSend)...))
}

// StartHandling starts the span in which a consumer handles e, named
// "process" and the type of e. The span continues the trace that the
// traceparent of e names, as a child of the span that recorded e. An envelope
// without a traceparent, or with one that is not valid, starts a new trace,
// and fails nothing.
func StartHandling(ctx context.Context, e event.Envelope) (context.Context, trace.Span) {
	return tracer().Start(continued(ctx, e.TraceParent), "process "+e.Type,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(eventAttributes(e, semconv.MessagingOperationTypeProcess)...))
}

// StartRunning starts the span of one run of a job that runs as a task of its
// own, named "run" and the type of the job, such as
// "run reservation.job.summarize-usage" (TPL-0036). The span begins a new
// trace: the schedule that starts the task gives it no input, so no trace
// comes before the run. The transactions of the run are its children, and
// the lines of the log of the run carry its ids (TPL-0035).
func StartRunning(ctx context.Context, jobType string) (context.Context, trace.Span) {
	return tracer().Start(ctx, "run "+jobType, trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindInternal))
}

// continued returns ctx with the span that traceparent names as the parent of
// the next span, or with no parent when traceparent names none: a span of ctx
// is never the parent, since the envelope says where its trace comes from.
func continued(ctx context.Context, traceparent string) context.Context {
	detached := trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	return propagator.Extract(detached, propagation.MapCarrier{traceParentField: traceparent})
}

// eventAttributes are the attributes of the span of an event: the
// attributes of CloudEvents of its envelope, in the semantic conventions of
// OpenTelemetry, and what the span does with it. The data of the event is
// left out: it may hold personal data.
func eventAttributes(e event.Envelope, operation attribute.KeyValue) []attribute.KeyValue {
	return []attribute.KeyValue{
		operation,
		semconv.MessagingMessageID(e.ID.String()),
		semconv.CloudEventsEventID(e.ID.String()),
		semconv.CloudEventsEventSource(e.Source),
		semconv.CloudEventsEventSpecVersion(e.SpecVersion),
		semconv.CloudEventsEventType(e.Type),
		semconv.CloudEventsEventSubject(e.Subject),
	}
}
