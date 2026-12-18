package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox/outboxtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// orderTaken is the type of the event of the tests.
var orderTaken = event.Type("orders", "OrderTaken", 1)

func newEvent(t *testing.T) event.Envelope {
	t.Helper()
	e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("orders"), orderTaken,
		"order-1", event.Sequence(1), time.Now(), map[string]string{"item": "lamp"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// traceParentOf returns the traceparent of the span, as W3C Trace Context
// writes it for a span that is sampled.
func traceParentOf(span trace.SpanContext) string {
	return "00-" + span.TraceID().String() + "-" + span.SpanID().String() + "-01"
}

func TestTraceParentIsTheSpanOfTheContext(t *testing.T) {
	t.Parallel()
	ctx, span := telemetrytest.Start(t, "a request")
	defer span.End()
	if got, want := telemetry.TraceParent(ctx), traceParentOf(span.SpanContext()); got != want {
		t.Errorf("TraceParent = %q, want %q", got, want)
	}
	if got := telemetry.TraceParent(context.Background()); got != "" {
		t.Errorf("TraceParent of a context without a span = %q, want none", got)
	}
}

// attribute returns the value of the attribute with the key, or "".
func attributeOf(span tracetest.SpanStub, key attribute.Key) string {
	i := slices.IndexFunc(span.Attributes, func(kv attribute.KeyValue) bool { return kv.Key == key })
	if i < 0 {
		return ""
	}
	return span.Attributes[i].Value.AsString()
}

// A consumer handles an event in a span that continues the trace of its
// envelope, as a child of the span that recorded the event, not of a span of
// the context of the consumer.
func TestHandlingContinuesTheTraceOfTheEnvelope(t *testing.T) {
	t.Parallel()
	_, recording := telemetrytest.Start(t, "a request")
	recording.End()
	e := newEvent(t)
	e.TraceParent = traceParentOf(recording.SpanContext())
	other, span := telemetrytest.Start(t, "the loop of the consumer")
	defer span.End()

	ctx, handling := telemetry.StartHandling(other, e)
	handling.End()
	got := handling.SpanContext()
	if got.TraceID() != recording.SpanContext().TraceID() || !trace.SpanContextFromContext(ctx).Equal(got) {
		t.Fatalf("the event was handled in the trace %s, want %s", got.TraceID(), recording.SpanContext().TraceID())
	}
	spans := telemetrytest.Named(got.TraceID(), "process "+orderTaken)
	if len(spans) != 1 {
		t.Fatalf("the trace has %d spans of the handling, want 1", len(spans))
	}
	s := spans[0]
	if s.Parent.SpanID() != recording.SpanContext().SpanID() || s.SpanKind != trace.SpanKindConsumer {
		t.Errorf("the span of the handling has the parent %s and the kind %s, want %s and consumer",
			s.Parent.SpanID(), s.SpanKind, recording.SpanContext().SpanID())
	}
	for key, want := range map[attribute.Key]string{
		"messaging.operation.type":       "process",
		"messaging.message.id":           e.ID.String(),
		"cloudevents.event_id":           e.ID.String(),
		"cloudevents.event_source":       "/contexts/orders",
		"cloudevents.event_spec_version": "1.0",
		"cloudevents.event_type":         orderTaken,
		"cloudevents.event_subject":      "order-1",
	} {
		if got := attributeOf(s, key); got != want {
			t.Errorf("the span of the handling has %s = %q, want %q", key, got, want)
		}
	}
}

// An envelope without a traceparent, or with one that W3C Trace Context does
// not accept, is handled in a new trace, and fails nothing.
func TestHandlingWithoutATraceStartsANewOne(t *testing.T) {
	t.Parallel()
	ctx, loop := telemetrytest.Start(t, "the loop of the consumer")
	defer loop.End()
	for _, traceParent := range []string{
		"",
		"00-00000000000000000000000000000000-b7ad6b7169203331-01",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",
		"ff-4bf92f3577b34da6a3ce929d0e0e4736-b7ad6b7169203331-01",
	} {
		e := newEvent(t)
		e.TraceParent = traceParent
		_, handling := telemetry.StartHandling(ctx, e)
		handling.End()
		got := handling.SpanContext()
		if !got.IsValid() || got.TraceID() == loop.SpanContext().TraceID() || got.TraceID().String() == "4bf92f3577b34da6a3ce929d0e0e4736" {
			t.Errorf("the traceparent %q: the event was handled in the trace %s, want a new trace", traceParent, got.TraceID())
			continue
		}
		if spans := telemetrytest.Spans(got.TraceID()); len(spans) != 1 || spans[0].Parent.IsValid() {
			t.Errorf("the traceparent %q: the new trace has %d spans, want the handling alone, without a parent", traceParent, len(spans))
		}
	}
}

// A relay publishes an event in a span of its own, a child of the span that
// recorded the event.
func TestPublishingIsAChildOfTheSpanThatRecordedTheEvent(t *testing.T) {
	t.Parallel()
	_, recording := telemetrytest.Start(t, "a request")
	recording.End()
	e := newEvent(t)
	e.TraceParent = traceParentOf(recording.SpanContext())
	_, publishing := telemetry.StartPublishing(context.Background(), e)
	publishing.End()
	spans := telemetrytest.Named(recording.SpanContext().TraceID(), "publish "+orderTaken)
	if len(spans) != 1 {
		t.Fatalf("the trace of the request has %d spans of the publication, want 1", len(spans))
	}
	if s := spans[0]; s.Parent.SpanID() != recording.SpanContext().SpanID() || s.SpanKind != trace.SpanKindProducer ||
		attributeOf(s, "messaging.operation.type") != "send" || attributeOf(s, "cloudevents.event_id") != e.ID.String() {
		t.Errorf("the span of the publication is %+v, want a producer that sends the event, a child of the request", s)
	}
}

// publisher records each event that the relay publishes, with the span of
// its publication.
type publisher struct {
	mu        sync.Mutex
	published []event.Envelope
	spans     []trace.SpanContext
}

func (p *publisher) Publish(ctx context.Context, e event.Envelope) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.published = append(p.published, e)
	p.spans = append(p.spans, trace.SpanContextFromContext(ctx))
	return nil
}

// stock is a stand-in for another API, which the API of the test calls.
func stock(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(telemetry.Server(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), func(r *http.Request) string { return r.Method + " /stock" }))
	t.Cleanup(server.Close)
	return server.URL
}

// The confirmation of TPL-0035: a request, the call of its API to another
// API, the event that it records, the publication of the event, and its
// handling share one trace, and each line of the log carries the ids of the
// span in which it was written.
func TestARequestAndTheEventThatItCausesShareOneTrace(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	logger, err := logging.New(&log, "info", "orders")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/orders.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	stockURL := stock(t)
	source := &outboxtest.Source{}
	handler, err := httpserver.NewHandler(doc, apitest.Verifier(t, "orders"), logger, func(mux *http.ServeMux) {
		mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, stockURL+"/stock", nil)
			if err != nil {
				t.Error(err)
			}
			res, err := telemetry.Client(&http.Client{}).Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
			// As the store of a context records an event for the outbox.
			e := newEvent(t)
			e.TraceParent = telemetry.TraceParent(ctx)
			source.Add(e)
			logger.InfoContext(ctx, "an order was taken")
			w.WriteHeader(http.StatusAccepted)
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	// The caller, such as the web server, started the trace.
	_, caller := telemetrytest.Start(t, "the caller")
	caller.End()
	id := caller.SpanContext().TraceID()
	res := apitest.New(t, doc, handler, "orders").Do(http.MethodPost, "/orders", map[string]string{"item": "lamp"},
		apitest.Header("traceparent", traceParentOf(caller.SpanContext())))
	if res.Status != http.StatusAccepted {
		t.Fatalf("the order got %d %s, want 202", res.Status, res.Body)
	}

	published := &publisher{}
	relay := outbox.NewRelay(source, published, logger, time.Now, outbox.Config{})
	if n, err := relay.Flush(t.Context()); n != 1 || err != nil {
		t.Fatalf("the relay published %d events and returned %v, want 1 and nil", n, err)
	}
	// As the consumer of a queue handles the event that the relay published.
	ctx, handling := telemetry.StartHandling(context.Background(), published.published[0])
	logger.InfoContext(ctx, "the order is packed")
	handling.End()

	one := func(name string) tracetest.SpanStub {
		t.Helper()
		spans := telemetrytest.Named(id, name)
		if len(spans) != 1 {
			t.Fatalf("the trace %s has %d spans %q, want 1", id, len(spans), name)
		}
		return spans[0]
	}
	server := one("POST /orders")
	client := one("POST")
	other := one("POST /stock")
	publication := one("publish " + orderTaken)
	handled := one("process " + orderTaken)
	for _, link := range []struct {
		name          string
		child, parent trace.SpanContext
	}{
		{"the request, of the caller", server.Parent, caller.SpanContext()},
		{"the call to the other API, of the request", client.Parent, server.SpanContext},
		{"the other API, of the call", other.Parent, client.SpanContext},
		{"the publication, of the request", publication.Parent, server.SpanContext},
		{"the handling, of the request", handled.Parent, server.SpanContext},
	} {
		if link.child.SpanID() != link.parent.SpanID() {
			t.Errorf("the parent of %s is %s, want %s", link.name, link.child.SpanID(), link.parent.SpanID())
		}
	}
	if got, want := published.published[0].TraceParent, traceParentOf(server.SpanContext); got != want {
		t.Errorf("the envelope carries the traceparent %q, want %q, the span of the request", got, want)
	}
	if !published.spans[0].Equal(publication.SpanContext) {
		t.Errorf("the publisher saw the span %s, want %s, the span of the publication", published.spans[0].SpanID(), publication.SpanContext.SpanID())
	}

	spanOf := map[string]string{
		"an order was taken":     server.SpanContext.SpanID().String(),
		"request":                server.SpanContext.SpanID().String(),
		"an event was published": publication.SpanContext.SpanID().String(),
		"the order is packed":    handled.SpanContext.SpanID().String(),
	}
	for line := range strings.Lines(log.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatal(err)
		}
		msg, _ := fields["msg"].(string)
		want, ok := spanOf[msg]
		if !ok {
			continue
		}
		delete(spanOf, msg)
		if fields["trace_id"] != id.String() || fields["span_id"] != want {
			t.Errorf("the line %q has the trace %v and the span %v, want %s and %s", msg, fields["trace_id"], fields["span_id"], id, want)
		}
	}
	for msg := range spanOf {
		t.Errorf("the log has no line %q", msg)
	}
}
