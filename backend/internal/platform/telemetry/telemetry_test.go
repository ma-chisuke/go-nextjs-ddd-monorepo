package telemetry

import (
	"bytes"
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
	provider, err := newProvider(t.Context(), os.Getenv, "reservation-relay", logger)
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
	provider, err := newProvider(t.Context(), os.Getenv, "facility", logger)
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
	provider, err := newProvider(t.Context(), func(string) string { return "" }, "facility", logger)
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
			_, err := newProvider(t.Context(), getenv, "facility", logger)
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
	})
	if err != nil || strings.Contains(got, "secret") || !strings.HasPrefix(got, "https://collector:") || !strings.HasSuffix(got, "@collector:4318") {
		t.Errorf("endpoint = %q, %v, want the address with its password masked", got, err)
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
	_, span := otel.Tracer("test").Start(t.Context(), "process reservation.ReservationConfirmed.v1")
	if !span.SpanContext().IsValid() || !span.IsRecording() {
		t.Error("a span of the process has no ids, or is not recorded")
	}
	span.End()
	otel.Handle(errors.New("the collector does not answer"))
	stop()
	if !strings.Contains(log.String(), `"msg":"the traces met an error","service":"reservation","error":"the collector does not answer"`) {
		t.Errorf("the log has no line about the error of the traces:\n%s", log)
	}
	if _, err := Start(t.Context(), func(string) string { return "collector" }, "notification", logger); err == nil {
		t.Error("Start accepted an endpoint that is not a URL")
	}
}
