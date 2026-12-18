package httpserver

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// tracesHandler returns the handler of testdata/traces.openapi.yaml, whose
// operations answer through each place that writes a problem, with the
// log of the handler.
func tracesHandler(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	telemetrytest.Install()
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/traces.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	logger, err := logging.New(&log, "info", "traces")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(doc, newTokenKeys(t).verifier(t), logger, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /items/{itemId}", func(w http.ResponseWriter, r *http.Request) {
			logger.InfoContext(r.Context(), "the item was read")
			w.WriteHeader(http.StatusOK)
		})
		mux.HandleFunc("POST /items", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("GET /failures/request", func(w http.ResponseWriter, r *http.Request) {
			RequestError(w, r, errors.New("the parameter cannot be decoded"))
		})
		mux.HandleFunc("GET /failures/operation", func(w http.ResponseWriter, r *http.Request) {
			ResponseError(logger)(w, r, errors.New("the database is away"))
		})
		mux.HandleFunc("GET /failures/problem", func(w http.ResponseWriter, r *http.Request) {
			ResponseError(logger)(w, r, problem.New(problem.TooManyConflicts, ""))
		})
		mux.HandleFunc("GET /failures/panic", func(http.ResponseWriter, *http.Request) {
			panic("the operation fell over")
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler, &log
}

// newTraceParent returns the traceparent of a new trace, as a caller that
// started one sends it, and the id of the trace.
func newTraceParent(t *testing.T) (string, trace.TraceID) {
	t.Helper()
	var ids [24]byte
	if _, err := rand.Read(ids[:]); err != nil {
		t.Fatal(err)
	}
	var id trace.TraceID
	copy(id[:], ids[:16])
	return "00-" + hex.EncodeToString(ids[:16]) + "-" + hex.EncodeToString(ids[16:]) + "-01", id
}

// send sends a request to handler with the traceparent, when it is not
// empty.
func send(t *testing.T, handler http.Handler, method, target, body, traceParent string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if traceParent != "" {
		req.Header.Set("traceparent", traceParent)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// The answer of each place that writes a problem carries the id of the trace
// of the request, which continues the trace of the caller: the router, the
// check of the token, the validation, the handlers of the generated code,
// the operation, and the recovery from a panic (TPL-0035).
func TestEveryProblemCarriesTheTraceOfItsRequest(t *testing.T) {
	t.Parallel()
	handler, _ := tracesHandler(t)
	tests := []struct {
		name, method, target, body string
		status                     int
	}{
		{"no operation at the URL", http.MethodGet, "/nowhere", "", http.StatusNotFound},
		{"a method that the URL does not have", http.MethodDelete, "/items/1", "", http.StatusMethodNotAllowed},
		{"no token", http.MethodGet, "/secret", "", http.StatusUnauthorized},
		{"a parameter that breaks the document", http.MethodGet, "/items/0", "", http.StatusUnprocessableEntity},
		{"a body that breaks the document", http.MethodPost, "/items", `{"name": "far too long a name"}`, http.StatusUnprocessableEntity},
		{"a body that cannot be read", http.MethodPost, "/items", `{"name":`, http.StatusBadRequest},
		{"the generated code cannot read the request", http.MethodGet, "/failures/request", "", http.StatusBadRequest},
		{"the operation fails", http.MethodGet, "/failures/operation", "", http.StatusInternalServerError},
		{"the operation answers with a problem", http.MethodGet, "/failures/problem", "", http.StatusConflict},
		{"the operation panics", http.MethodGet, "/failures/panic", "", http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			traceParent, id := newTraceParent(t)
			rec := send(t, handler, tt.method, tt.target, tt.body, traceParent)
			var got problem.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != tt.status {
				t.Fatalf("got %d %s, want the problem %d", rec.Code, rec.Body, tt.status)
			}
			if got.TraceID != id.String() {
				t.Errorf("the problem has the trace_id %q, want %q, the trace of the request", got.TraceID, id)
			}
		})
	}
}

// A request that names no trace starts one, and its problem carries the id
// of the new trace, which the span of the server has.
func TestAProblemCarriesANewTrace(t *testing.T) {
	t.Parallel()
	handler, _ := tracesHandler(t)
	rec := send(t, handler, http.MethodGet, "/secret", "", "")
	var got problem.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	id, err := trace.TraceIDFromHex(got.TraceID)
	if err != nil {
		t.Fatalf("the problem has the trace_id %q, not the id of a trace: %v", got.TraceID, err)
	}
	spans := telemetrytest.Named(id, "GET /secret")
	if len(spans) != 1 || spans[0].Parent.IsValid() {
		t.Errorf("the trace %s has %d spans GET /secret, want one without a parent", id, len(spans))
	}
}

// The span of a request is named after its method and the route of its
// operation in the API document, never after a path with an id in it; a
// request that addresses no operation is named after its method alone, and
// a made-up method is named HTTP. The health check makes no span.
func TestTheSpanOfARequestIsNamedAfterItsOperation(t *testing.T) {
	t.Parallel()
	handler, _ := tracesHandler(t)
	tests := []struct {
		method, target, name, route string
	}{
		{http.MethodGet, "/items/42", "GET /items/{itemId}", "/items/{itemId}"},
		{http.MethodPost, "/items", "POST /items", "/items"},
		{http.MethodGet, "/secret", "GET /secret", "/secret"},
		{http.MethodGet, "/items/42/parts", "GET", ""},
		{"BREW", "/items/42", "HTTP", ""},
	}
	for _, tt := range tests {
		traceParent, id := newTraceParent(t)
		send(t, handler, tt.method, tt.target, `{"name": "lamp"}`, traceParent)
		spans := telemetrytest.Spans(id)
		if len(spans) != 1 {
			t.Errorf("%s %s made %d spans, want 1", tt.method, tt.target, len(spans))
			continue
		}
		span := spans[0]
		if span.Name != tt.name || span.SpanKind != trace.SpanKindServer {
			t.Errorf("%s %s made the span %q of the kind %s, want %q of the kind server", tt.method, tt.target, span.Name, span.SpanKind, tt.name)
		}
		if route := attributeOf(span.Attributes, "http.route"); route != tt.route {
			t.Errorf("%s %s made a span with the route %q, want %q", tt.method, tt.target, route, tt.route)
		}
	}
	traceParent, id := newTraceParent(t)
	if rec := send(t, handler, http.MethodGet, HealthPath, "", traceParent); rec.Code != http.StatusNoContent {
		t.Fatalf("the health check answered %d", rec.Code)
	}
	if spans := telemetrytest.Spans(id); len(spans) != 0 {
		t.Errorf("the health check made %d spans, want none", len(spans))
	}
}

// attributeOf returns the value of the attribute with the key, or "".
func attributeOf(attrs []attribute.KeyValue, key string) string {
	i := slices.IndexFunc(attrs, func(kv attribute.KeyValue) bool { return string(kv.Key) == key })
	if i < 0 {
		return ""
	}
	return attrs[i].Value.AsString()
}

// The access log and every line that an operation writes about a request
// carry the ids of the trace and of the span of the request.
func TestTheLinesOfARequestCarryItsIds(t *testing.T) {
	t.Parallel()
	handler, log := tracesHandler(t)
	traceParent, id := newTraceParent(t)
	send(t, handler, http.MethodGet, "/items/7", "", traceParent)
	spans := telemetrytest.Spans(id)
	if len(spans) != 1 {
		t.Fatalf("the request made %d spans, want 1", len(spans))
	}
	server := spans[0].SpanContext.SpanID().String()
	var seen []string
	for line := range strings.Lines(log.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["trace_id"] != id.String() {
			continue
		}
		msg, _ := fields["msg"].(string)
		seen = append(seen, msg)
		if fields["span_id"] != server {
			t.Errorf("the line %q has the span %v, want %s, the span of the server", fields["msg"], fields["span_id"], server)
		}
	}
	if !slices.Equal(seen, []string{"the item was read", "request"}) {
		t.Errorf("the lines of the trace are %q, want the line of the operation and the access log", seen)
	}
}
