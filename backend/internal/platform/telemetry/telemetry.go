// Package telemetry sets up the traces and the metrics of a process of the
// backend with OpenTelemetry (TPL-0035): the tracer provider and the meter
// provider, their exporters, the propagator, and the shutdown that sends the
// last spans and metrics (metrics.go). It is the one
// package that imports the SDK of OpenTelemetry, an exporter, or an
// instrumentation library (lint-arch rule arch/telemetry-import). The
// platform starts the spans of the requests that an API serves, of its calls
// to other APIs, and of the events that a relay publishes and a consumer
// handles, so a use case writes no line for a trace.
//
// A process sends its spans with OTLP over HTTP, in protobuf, to the address
// that the standard variables of the environment name:
// OTEL_EXPORTER_OTLP_ENDPOINT, or OTEL_EXPORTER_OTLP_TRACES_ENDPOINT for the
// traces alone. The other variables of the exporter, such as its headers and
// its timeout, and those of the sampler, OTEL_TRACES_SAMPLER and
// OTEL_TRACES_SAMPLER_ARG, work as the specification of OpenTelemetry says.
// Without an endpoint, the process builds no exporter and opens no
// connection, as in the local system and the tests; its spans and their ids
// exist all the same, in its log and in its problems. The metrics go to the
// same collector, as metrics.go says.
//
// The trace goes from one process to the next in traceparent of W3C Trace
// Context: the header of a request, and the attribute of the envelope of an
// event (TPL-0031). No baggage goes along, which would carry the values of a
// caller into the processes behind it.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"reflect"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// The variables of the environment that name where the spans go. The first
// is the base URL of a collector, to which the exporter adds /v1/traces; the
// second is the whole URL for traces, and wins over the first.
const (
	EndpointVariable       = "OTEL_EXPORTER_OTLP_ENDPOINT"
	TracesEndpointVariable = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
)

// shutdownTimeout bounds how long the end of a process waits for its last
// spans to leave. It stays well below the time that ECS lets a task stop
// (stop_timeout in infra/modules/context-service, 60 seconds), after the
// requests in flight have had theirs.
const shutdownTimeout = 5 * time.Second

// propagator carries a trace from one process to the next: W3C Trace Context
// alone.
var propagator = propagation.TraceContext{}

// scope names the spans that the platform starts, after this package.
var scope = reflect.TypeFor[marker]().PkgPath()

// marker is a type of this package, whose import path names the scope.
type marker struct{}

// tracer returns the tracer of the spans that the platform starts, from the
// tracer provider of the process at the time of the call.
func tracer() trace.Tracer {
	return otel.Tracer(scope)
}

// Start sets up the traces and the metrics of the process: service names it
// in each span and each metric, and is the service of its log, such as
// "reservation" or "reservation-relay". When the environment names an
// endpoint, the spans and the metrics go there; when it does not, the spans
// stay in the process and no metric is recorded. The errors of the
// exporters go to logger. Start returns the function that sends the spans
// and the metrics that wait, and ends the telemetry of the process; the
// process calls it when it stops.
func Start(ctx context.Context, getenv func(string) string, service string, logger *slog.Logger) (stop func(), err error) {
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		// An exporter reports a failure apart from any request: in the
		// context of the process, which has no span.
		logger.LogAttrs(ctx, slog.LevelWarn, "the telemetry met an error", slog.Any("error", err))
	}))
	res, err := newResource(service)
	if err != nil {
		return nil, err
	}
	provider, err := newProvider(ctx, getenv, res, logger)
	if err != nil {
		return nil, err
	}
	meters, stopMeters, err := newMeterProvider(ctx, getenv, res, logger)
	if err != nil {
		return nil, errors.Join(err, provider.Shutdown(ctx))
	}
	otel.SetTracerProvider(provider)
	otel.SetMeterProvider(meters)
	otel.SetTextMapPropagator(propagator)
	return func() {
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := provider.Shutdown(done); err != nil {
			logger.ErrorContext(done, "the last spans could not be sent", slog.Any("error", err))
		}
		if err := stopMeters(done); err != nil {
			logger.ErrorContext(done, "the last metrics could not be sent", slog.Any("error", err))
		}
	}, nil
}

// newResource returns what the telemetry of the process says about the
// process: the name of its service, such as "reservation-relay", beside what
// OpenTelemetry finds itself.
func newResource(service string) (*resource.Resource, error) {
	res, err := resource.Merge(resource.Default(),
		resource.NewWithAttributes(semconv.SchemaURL, semconv.ServiceName(service)))
	if err != nil {
		return nil, fmt.Errorf("telemetry: the resource of the process: %w", err)
	}
	return res, nil
}

// newProvider returns the tracer provider of the process that Start sets up,
// with the exporter of OTLP when the environment names an endpoint, and
// without one when it does not. It logs which of the two.
func newProvider(ctx context.Context, getenv func(string) string, res *resource.Resource, logger *slog.Logger) (*sdktrace.TracerProvider, error) {
	destination, err := endpoint(getenv, TracesEndpointVariable)
	if err != nil {
		return nil, err
	}
	options := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	if destination == "" {
		logger.InfoContext(ctx, "the traces stay in the process: no OTLP endpoint is set",
			slog.String("variables", EndpointVariable+", "+TracesEndpointVariable))
		return sdktrace.NewTracerProvider(options...), nil
	}
	// The exporter reads the variables of OTLP from the environment itself.
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("telemetry: the exporter of traces: %w", err)
	}
	logger.InfoContext(ctx, "the traces go out with OTLP", slog.String("endpoint", destination))
	return sdktrace.NewTracerProvider(append(options, sdktrace.WithBatcher(exporter))...), nil
}

// endpoint returns the address to which the spans or the metrics of the
// process go, as the environment names it, the variable of the signal alone
// first, with a password in it masked, or "" when it names none. An address
// that is not an absolute URL is an error: the exporter would ignore it, and
// send to its default address instead.
func endpoint(getenv func(string) string, signal string) (string, error) {
	for _, name := range []string{signal, EndpointVariable} {
		value := getenv(name)
		if value == "" {
			continue
		}
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			// The value is not repeated: it may hold a password.
			return "", fmt.Errorf("telemetry: %s is not an absolute URL of HTTP, such as http://localhost:4318", name)
		}
		return u.Redacted(), nil
	}
	return "", nil
}
