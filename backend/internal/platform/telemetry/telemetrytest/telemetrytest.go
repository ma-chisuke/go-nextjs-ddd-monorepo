// Package telemetrytest sets up the traces of a test process with an
// exporter in memory: the code under test starts and ends its spans as in a
// service, a line of its log and a problem carry their ids, and the test
// reads the spans of a trace (TPL-0035).
package telemetrytest

import (
	"context"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

var (
	// exporter keeps every span that ends in the test process.
	exporter = tracetest.NewInMemoryExporter()
	// provider records the spans of the test process in exporter, with the
	// default sampler of a service, which keeps every trace unless the
	// request says that its caller dropped it.
	provider = sync.OnceValue(func() *sdktrace.TracerProvider {
		return sdktrace.NewTracerProvider(
			sdktrace.WithSyncer(exporter),
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
		)
	})
)

// Install makes the tracer provider of the test process keep every span that
// ends in memory, as telemetry.Start makes the one of a service send them,
// with the same propagator. The tests of a process share the exporter, and
// each reads the spans of its own traces (Spans). A test that sets up
// another provider, such as one of telemetry.Start, calls Install when it
// ends, to give the others theirs back.
func Install() {
	otel.SetTracerProvider(provider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
}

// Start installs the tracer provider of the test process, and starts a span
// named name that begins a new trace, as a request that comes from outside
// would. The test ends the span.
func Start(tb testing.TB, name string) (context.Context, trace.Span) {
	tb.Helper()
	Install()
	return otel.Tracer("telemetrytest").Start(tb.Context(), name, trace.WithNewRoot())
}

// Spans returns the spans of the trace with the id that have ended, in the
// order in which they ended.
func Spans(id trace.TraceID) tracetest.SpanStubs {
	var spans tracetest.SpanStubs
	for _, span := range exporter.GetSpans() {
		if span.SpanContext.TraceID() == id {
			spans = append(spans, span)
		}
	}
	return spans
}

// Named returns the spans of the trace with the id and the name that have
// ended, in the order in which they ended.
func Named(id trace.TraceID, name string) tracetest.SpanStubs {
	var spans tracetest.SpanStubs
	for _, span := range Spans(id) {
		if span.Name == name {
			spans = append(spans, span)
		}
	}
	return spans
}
