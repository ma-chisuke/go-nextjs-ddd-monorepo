package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/sdk/resource"
	colmetricpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// receiver is a stand-in for a collector: it keeps every request of OTLP
// over HTTP that it receives.
type receiver struct {
	mu       sync.Mutex
	requests []received
}

// received is one request that the receiver took.
type received struct {
	path, contentType string
	body              []byte
}

func newReceiver(t *testing.T) (*receiver, string) {
	t.Helper()
	rec := &receiver{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("the receiver cannot read a request: %v", err)
		}
		rec.mu.Lock()
		rec.requests = append(rec.requests, received{path: r.URL.Path, contentType: r.Header.Get("Content-Type"), body: body})
		rec.mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	return rec, server.URL
}

func (rec *receiver) taken() []received {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return slices.Clone(rec.requests)
}

func newTestResource(t *testing.T, service string) *resource.Resource {
	t.Helper()
	res, err := newResource(service)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func newLogger(t *testing.T) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	logger, err := logging.New(&log, "info", "reservation")
	if err != nil {
		t.Fatal(err)
	}
	return logger, &log
}

// With an endpoint, the spans of the process go to it with OTLP over HTTP, in
// protobuf, named after the service of the process, and the end of the
// process sends the spans that wait.
func TestTheSpansGoToTheEndpoint(t *testing.T) {
	rec, endpoint := newReceiver(t)
	t.Setenv(EndpointVariable, endpoint)
	t.Setenv(TracesEndpointVariable, "")
	logger, log := newLogger(t)
	provider, err := newProvider(t.Context(), os.Getenv, newTestResource(t, "reservation-relay"), logger)
	if err != nil {
		t.Fatal(err)
	}
	_, span := provider.Tracer("test").Start(t.Context(), "publish reservation.ReservationConfirmed.v1")
	span.End()
	if err := provider.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	requests := rec.taken()
	if len(requests) != 1 {
		t.Fatalf("the receiver took %d requests, want 1", len(requests))
	}
	got := requests[0]
	if got.path != "/v1/traces" || got.contentType != "application/x-protobuf" {
		t.Errorf("the spans went to %s as %q, want /v1/traces as application/x-protobuf", got.path, got.contentType)
	}
	var export coltracepb.ExportTraceServiceRequest
	if err := proto.Unmarshal(got.body, &export); err != nil {
		t.Fatalf("the body is no request of OTLP: %v", err)
	}
	var service string
	var names []string
	for _, resource := range export.GetResourceSpans() {
		for _, attr := range resource.GetResource().GetAttributes() {
			if attr.GetKey() == "service.name" {
				service = attr.GetValue().GetStringValue()
			}
		}
		for _, scope := range resource.GetScopeSpans() {
			for _, s := range scope.GetSpans() {
				names = append(names, s.GetName())
			}
		}
	}
	if service != "reservation-relay" || !slices.Equal(names, []string{"publish reservation.ReservationConfirmed.v1"}) {
		t.Errorf("the receiver took the spans %q of the service %q, want the span of reservation-relay", names, service)
	}
	if !strings.Contains(log.String(), `"msg":"the traces go out with OTLP","service":"reservation","endpoint":"`+endpoint+`"`) {
		t.Errorf("the log does not say where the traces go:\n%s", log)
	}
}

// The endpoint for traces alone wins over the base address of a collector.
func TestTheEndpointOfTracesWins(t *testing.T) {
	rec, endpoint := newReceiver(t)
	t.Setenv(EndpointVariable, "http://127.0.0.1:1")
	t.Setenv(TracesEndpointVariable, endpoint+"/collector/traces")
	logger, _ := newLogger(t)
	provider, err := newProvider(t.Context(), os.Getenv, newTestResource(t, "facility"), logger)
	if err != nil {
		t.Fatal(err)
	}
	_, span := provider.Tracer("test").Start(t.Context(), "GET /rooms")
	span.End()
	if err := provider.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if requests := rec.taken(); len(requests) != 1 || requests[0].path != "/collector/traces" {
		t.Errorf("the receiver took %+v, want one request at /collector/traces", requests)
	}
}

// Without an endpoint, the process builds no exporter, and nothing leaves:
// not even to the default address of OTLP, or to an address that the
// environment of the process holds and the configuration does not name.
func TestWithoutAnEndpointNothingLeaves(t *testing.T) {
	rec, endpoint := newReceiver(t)
	t.Setenv(EndpointVariable, endpoint)
	logger, log := newLogger(t)
	provider, err := newProvider(t.Context(), func(string) string { return "" }, newTestResource(t, "facility"), logger)
	if err != nil {
		t.Fatal(err)
	}
	_, span := provider.Tracer("test").Start(t.Context(), "GET /rooms")
	if !span.SpanContext().IsValid() {
		t.Error("a span without an endpoint has no ids")
	}
	span.End()
	if err := provider.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if requests := rec.taken(); len(requests) != 0 {
		t.Errorf("the receiver took %d requests, want none", len(requests))
	}
	if !strings.Contains(log.String(), "the traces stay in the process") {
		t.Errorf("the log does not say that the traces stay:\n%s", log)
	}
}

// An endpoint that is not an absolute URL of HTTP stops the process, and the
// error names the variable without repeating its value, which may hold a
// password.
func TestAnEndpointMustBeAURL(t *testing.T) {
	t.Parallel()
	logger, _ := newLogger(t)
	for _, value := range []string{"localhost:4318", "ftp://user:secret@collector:21", "http://", "http://collector:4318/%zz"} {
		for _, name := range []string{EndpointVariable, TracesEndpointVariable} {
			getenv := func(n string) string {
				if n == name {
					return value
				}
				return ""
			}
			_, err := newProvider(t.Context(), getenv, newTestResource(t, "facility"), logger)
			if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "secret") {
				t.Errorf("%s=%q: got %v, want an error that names the variable and not the value", name, value, err)
			}
		}
	}
	withPassword := url.URL{Scheme: "https", User: url.UserPassword("collector", "secret"), Host: "collector:4318"}
	got, err := endpoint(func(n string) string {
		if n == EndpointVariable {
			return withPassword.String()
		}
		return ""
	}, TracesEndpointVariable)
	if err != nil || strings.Contains(got, "secret") || !strings.HasPrefix(got, "https://collector:") || !strings.HasSuffix(got, "@collector:4318") {
		t.Errorf("endpoint = %q, %v, want the address with its password masked", got, err)
	}
}

// exportMetrics records a value of a histogram named name with provider, and
// stops it, which sends what it recorded.
func exportMetrics(t *testing.T, provider metric.MeterProvider, stop func(context.Context) error, name string) {
	t.Helper()
	histogram, err := provider.Meter("test").Float64Histogram(name, metric.WithUnit("s"))
	if err != nil {
		t.Fatal(err)
	}
	histogram.Record(t.Context(), 0.25)
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// With an endpoint, the metrics of the process go to it with OTLP over HTTP,
// in protobuf, named after the service of the process, and the end of the
// process sends what it recorded.
func TestTheMetricsGoToTheEndpoint(t *testing.T) {
	rec, endpoint := newReceiver(t)
	t.Setenv(EndpointVariable, endpoint)
	t.Setenv(MetricsEndpointVariable, "")
	logger, log := newLogger(t)
	provider, stop, err := newMeterProvider(t.Context(), os.Getenv, newTestResource(t, "reservation-relay"), logger)
	if err != nil {
		t.Fatal(err)
	}
	exportMetrics(t, provider, stop, OutboxAgeMetric)
	requests := rec.taken()
	if len(requests) != 1 {
		t.Fatalf("the receiver took %d requests, want 1", len(requests))
	}
	got := requests[0]
	if got.path != "/v1/metrics" || got.contentType != "application/x-protobuf" {
		t.Errorf("the metrics went to %s as %q, want /v1/metrics as application/x-protobuf", got.path, got.contentType)
	}
	var export colmetricpb.ExportMetricsServiceRequest
	if err := proto.Unmarshal(got.body, &export); err != nil {
		t.Fatalf("the body is no request of OTLP: %v", err)
	}
	var service string
	var names []string
	for _, resource := range export.GetResourceMetrics() {
		for _, attr := range resource.GetResource().GetAttributes() {
			if attr.GetKey() == "service.name" {
				service = attr.GetValue().GetStringValue()
			}
		}
		for _, scope := range resource.GetScopeMetrics() {
			for _, m := range scope.GetMetrics() {
				names = append(names, m.GetName())
			}
		}
	}
	if service != "reservation-relay" || !slices.Equal(names, []string{OutboxAgeMetric}) {
		t.Errorf("the receiver took the metrics %q of the service %q, want the metric of reservation-relay", names, service)
	}
	if !strings.Contains(log.String(), `"msg":"the metrics go out with OTLP","service":"reservation","endpoint":"`+endpoint+`"`) {
		t.Errorf("the log does not say where the metrics go:\n%s", log)
	}
}

// The endpoint for metrics alone wins over the base address of a collector.
func TestTheEndpointOfMetricsWins(t *testing.T) {
	rec, endpoint := newReceiver(t)
	t.Setenv(EndpointVariable, "http://127.0.0.1:1")
	t.Setenv(MetricsEndpointVariable, endpoint+"/collector/metrics")
	logger, _ := newLogger(t)
	provider, stop, err := newMeterProvider(t.Context(), os.Getenv, newTestResource(t, "facility"), logger)
	if err != nil {
		t.Fatal(err)
	}
	exportMetrics(t, provider, stop, "http.server.request.duration")
	if requests := rec.taken(); len(requests) != 1 || requests[0].path != "/collector/metrics" {
		t.Errorf("the receiver took %+v, want one request at /collector/metrics", requests)
	}
}

// Without an endpoint, the process records no metric, and nothing leaves.
func TestWithoutAnEndpointNoMetricLeaves(t *testing.T) {
	rec, endpoint := newReceiver(t)
	t.Setenv(EndpointVariable, endpoint)
	logger, log := newLogger(t)
	provider, stop, err := newMeterProvider(t.Context(), func(string) string { return "" }, newTestResource(t, "facility"), logger)
	if err != nil {
		t.Fatal(err)
	}
	exportMetrics(t, provider, stop, "http.server.request.duration")
	if requests := rec.taken(); len(requests) != 0 {
		t.Errorf("the receiver took %d requests, want none", len(requests))
	}
	if !strings.Contains(log.String(), "the process records no metrics") {
		t.Errorf("the log does not say that no metric is recorded:\n%s", log)
	}
}

// An endpoint of metrics that is not an absolute URL of HTTP stops the
// process, and the error names the variable without repeating its value.
func TestAnEndpointOfMetricsMustBeAURL(t *testing.T) {
	t.Parallel()
	logger, _ := newLogger(t)
	for _, value := range []string{"localhost:4318", "ftp://user:secret@collector:21"} {
		for _, name := range []string{EndpointVariable, MetricsEndpointVariable} {
			getenv := func(n string) string {
				if n == name {
					return value
				}
				return ""
			}
			_, _, err := newMeterProvider(t.Context(), getenv, newTestResource(t, "facility"), logger)
			if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "secret") {
				t.Errorf("%s=%q: got %v, want an error that names the variable and not the value", name, value, err)
			}
		}
	}
}

// Start makes the provider and the propagator of the process global, with
// W3C Trace Context alone and no baggage, and sends the errors of the traces
// to the log.
func TestStartSetsUpTheProcess(t *testing.T) {
	t.Cleanup(telemetrytest.Install)
	logger, log := newLogger(t)
	stop, err := Start(t.Context(), func(string) string { return "" }, "notification", logger)
	if err != nil {
		t.Fatal(err)
	}
	if fields := otel.GetTextMapPropagator().Fields(); !slices.Equal(fields, []string{"traceparent", "tracestate"}) {
		t.Errorf("the propagator carries %q, want traceparent and tracestate alone", fields)
	}
	if meters := otel.GetMeterProvider(); meters != (noop.MeterProvider{}) {
		t.Errorf("the meter provider of a process without an endpoint is a %T, want one that records nothing", meters)
	}
	_, span := otel.Tracer("test").Start(t.Context(), "process reservation.ReservationConfirmed.v1")
	if !span.SpanContext().IsValid() || !span.IsRecording() {
		t.Error("a span of the process has no ids, or is not recorded")
	}
	span.End()
	otel.Handle(errors.New("the collector does not answer"))
	stop()
	if !strings.Contains(log.String(), `"msg":"the telemetry met an error","service":"reservation","error":"the collector does not answer"`) {
		t.Errorf("the log has no line about the error of the traces:\n%s", log)
	}
	if _, err := Start(t.Context(), func(string) string { return "collector" }, "notification", logger); err == nil {
		t.Error("Start accepted an endpoint that is not a URL")
	}
}
