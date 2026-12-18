package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/semconv/v1.45.0/messagingconv"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// The metrics of a process (TPL-0035). The instrumentation of net/http
// reports those of the requests that an API serves and of its calls to other
// APIs, with the route of the operation and never a path; the platform adds
// the age of the oldest event that waits in an outbox, and the duration of
// the handling of each event by a consumer. No metric carries the id of a
// person, of an aggregate, or of an event: an id would make a series of each
// value. docs/guides/observe.md lists them.
//
// A process sends its metrics with OTLP over HTTP, in protobuf, to the
// address that OTEL_EXPORTER_OTLP_ENDPOINT names, or
// OTEL_EXPORTER_OTLP_METRICS_ENDPOINT for the metrics alone, once a minute,
// or as OTEL_METRIC_EXPORT_INTERVAL says in milliseconds. Without an
// endpoint, the process records no metric and sends nothing.

// MetricsEndpointVariable is the variable of the environment that names the
// whole URL to which the metrics go. It wins over EndpointVariable, to which
// the exporter adds /v1/metrics.
const MetricsEndpointVariable = "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"

// OutboxAgeMetric is the gauge of the age of the oldest event that waits in
// the outbox of a context, in seconds; 0 when none waits. A relay reports it.
const OutboxAgeMetric = "outbox.oldest_event.age"

// newMeterProvider returns the meter provider of the process that Start sets
// up, and the function that sends its last metrics and stops it. With an
// endpoint in the environment, the provider sends what it records with the
// exporter of OTLP; without one, it is the provider of OpenTelemetry that
// records nothing. It logs which of the two.
func newMeterProvider(ctx context.Context, getenv func(string) string, res *resource.Resource, logger *slog.Logger) (metric.MeterProvider, func(context.Context) error, error) {
	destination, err := endpoint(getenv, MetricsEndpointVariable)
	if err != nil {
		return nil, nil, err
	}
	if destination == "" {
		logger.InfoContext(ctx, "the process records no metrics: no OTLP endpoint is set",
			slog.String("variables", EndpointVariable+", "+MetricsEndpointVariable))
		return noop.NewMeterProvider(), func(context.Context) error { return nil }, nil
	}
	// The exporter reads the variables of OTLP from the environment itself,
	// and the reader its interval.
	exporter, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("telemetry: the exporter of metrics: %w", err)
	}
	logger.InfoContext(ctx, "the metrics go out with OTLP", slog.String("endpoint", destination))
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)))
	return provider, provider.Shutdown, nil
}

// meter returns the meter of the metrics that the platform reports, from the
// meter provider of the process at the time of the call.
func meter() metric.Meter {
	return otel.GetMeterProvider().Meter(scope)
}

// ObserveOutboxAge reports the gauge OutboxAgeMetric of a relay: at each
// collection of the metrics, it calls age, which tells how long the oldest
// event of the outbox has waited, 0 when none waits, and false when it
// cannot tell, as when the database is away; the collection then reports no
// value of the gauge. age logs its own errors: an error that a callback
// returned would stop the export of every metric of the collection. The
// relay calls the returned function when it stops.
func ObserveOutboxAge(age func(context.Context) (time.Duration, bool)) (stop func() error, err error) {
	m := meter()
	gauge, err := m.Float64ObservableGauge(OutboxAgeMetric,
		metric.WithUnit("s"),
		metric.WithDescription("The age of the oldest event that waits in the outbox to be published; 0 when none waits."))
	if err != nil {
		return nil, fmt.Errorf("telemetry: the gauge %s: %w", OutboxAgeMetric, err)
	}
	registration, err := m.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		if waited, ok := age(ctx); ok {
			o.ObserveFloat64(gauge, waited.Seconds())
		}
		return nil
	}, gauge)
	if err != nil {
		return nil, fmt.Errorf("telemetry: the gauge %s: %w", OutboxAgeMetric, err)
	}
	return registration.Unregister, nil
}

// Handling records how a consumer handles the events of one queue: the
// histogram messaging.process.duration of the semantic conventions, by the
// type of the event, and by the type of the error when the handler failed.
type Handling struct {
	duration messagingconv.ProcessDuration
	queue    attribute.KeyValue
}

// NewHandling returns the record of the handling of the events of the queue,
// named as the semantic conventions name an SQS queue: the last part of its
// URL. Its histogram comes from the meter provider of the process at the
// time of the call.
func NewHandling(queue string) (*Handling, error) {
	duration, err := messagingconv.NewProcessDuration(meter())
	if err != nil {
		return nil, fmt.Errorf("telemetry: the histogram of the handling of events: %w", err)
	}
	return &Handling{duration: duration, queue: duration.AttrDestinationName(queue)}, nil
}

// Record records that the handling of e took the duration, and failed with
// err, unless err is nil. The attributes are the queue, the type of e, and
// the type of the error: never an id of e, or its data.
func (h *Handling) Record(ctx context.Context, e event.Envelope, took time.Duration, err error) {
	attrs := []attribute.KeyValue{h.queue, semconv.CloudEventsEventType(e.Type)}
	if err != nil {
		attrs = append(attrs, h.duration.AttrErrorType(messagingconv.ErrorTypeAttr(errorType(err))))
	}
	h.duration.Record(ctx, took.Seconds(), processOperation, messagingconv.SystemNameAWSSQS, attrs...)
}

// processOperation is the name of the operation of a consumer that handles a
// message, in messaging.operation.name.
const processOperation = "process"

// errorType is the value of error.type for err, as the semantic conventions
// derive it: the type of the error, after the wrappers of fmt.Errorf.
func errorType(err error) string {
	return semconv.ErrorType(err).Value.AsString()
}
