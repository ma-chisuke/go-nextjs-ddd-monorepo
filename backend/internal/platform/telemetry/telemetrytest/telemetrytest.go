// Package telemetrytest sets up the traces and the metrics of a test process
// in memory: the code under test starts and ends its spans and records its
// metrics as in a service, a line of its log and a problem carry the ids of
// its spans, and the test reads the spans of a trace and the metrics that
// the process recorded (TPL-0035).
package telemetrytest

import (
	"context"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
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
	// reader collects the metrics of the test process when a test asks.
	reader = sdkmetric.NewManualReader()
	// meters records the metrics of the test process for reader.
	meters = sync.OnceValue(func() *sdkmetric.MeterProvider {
		return sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	})
)

// Install makes the tracer provider of the test process keep every span that
// ends in memory, as telemetry.Start makes the one of a service send them,
// with the same propagator, and its meter provider record every metric. The
// tests of a process share the exporter and the metrics, and each reads the
// spans of its own traces (Spans) and the data points of its own attributes
// (Metric). A test that sets up another provider, such as one of
// telemetry.Start, calls Install when it ends, to give the others theirs
// back. An instrument, such as that of the requests that a handler of
// telemetry.Server serves, takes the meter provider of the moment at which
// it is made: install it before.
func Install() {
	otel.SetTracerProvider(provider())
	otel.SetMeterProvider(meters())
	otel.SetTextMapPropagator(propagation.TraceContext{})
}

// Metric collects the metrics of the test process, and returns the one with
// the name, or false when no instrument with the name has recorded anything
// since Install. Its data points are those of every test of the process;
// a gauge holds those that its callbacks observe now.
func Metric(tb testing.TB, name string) (metricdata.Metrics, bool) {
	tb.Helper()
	var collected metricdata.ResourceMetrics
	if err := reader.Collect(tb.Context(), &collected); err != nil {
		tb.Fatalf("the metrics of the test process cannot be collected: %v", err)
	}
	for _, scope := range collected.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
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
